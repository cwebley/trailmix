package transcription

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"sync"
	"time"
)

const (
	deepgramSampleRate = pcmBytesPerSecond / 2
	deepgramDrainWait  = 10 * time.Second
)

type deepgramTrack struct {
	r    *Runner
	name string

	// The queue loop is the only socket writer.
	session       *deepgramSession
	networkErr    error
	batch         []byte
	batchOffset   int64
	batchDeadline time.Time
	keepAliveAt   time.Time
	replaySendAt  time.Time
	nextOffset    int64
	captureEnd    float64

	// Socket callbacks can run while the queue grows or a batch is sent.
	mu      sync.Mutex
	rows    []row // capture mapping for the current epoch only
	epoch   *deepgramEpoch
	pending []Range // sorted by byte offset, never merged across a discontinuity
}

type deepgramEpoch struct {
	id              string
	base, submitted int64 // canonical byte offsets, not wall time
	finals          map[int64]deepgramFinalSpan
	previewOffset   int64 // -1 means no provisional region yet
}

type deepgramFinalSpan struct {
	end  int64
	text string
}

func (r *Runner) trackDeepgram(name string) error {
	t := deepgramTrack{r: r, name: name}
	timeline, audio, err := r.openQueue(name)
	if err == nil {
		defer timeline.Close()
		defer audio.Close()
		err = t.readQueue(timeline, audio)
	}
	// Flush and drain valid audio even if a later queue row was invalid.
	t.finishEpoch()
	if err != nil {
		t.retainCaptureSuffix()
	}
	if err = errors.Join(err, t.networkErr); err != nil {
		return err
	}
	if len(t.pending) != 0 {
		r.store.state(name, "degraded", errors.New("Deepgram left audio without final coverage"))
	} else {
		r.store.state(name, "complete", nil)
	}
	return nil
}

func (t *deepgramTrack) readQueue(timeline, audio *os.File) error {
	r := t.r
	reader := bufio.NewReaderSize(timeline, 64*1024)
	var partial []byte
	var pcm []byte
	for {
		if err := r.ctx.Err(); err != nil {
			return err
		}
		if t.session != nil {
			if err := t.session.health(); err != nil {
				t.failNetwork(err)
			}
		}
		if t.r.replay && t.networkErr != nil {
			return nil // No replacement will be published; stop scanning the queue.
		}
		line, err := reader.ReadSlice('\n')
		partial = append(partial, line...)
		if len(partial) > 64*1024 || errors.Is(err, bufio.ErrBufferFull) {
			return errors.New("PCM timing row exceeds size limit")
		}
		if errors.Is(err, io.EOF) {
			if r.stopped() {
				// A row can be published between EOF and seeing capture completion.
				if more, _ := reader.Peek(1); len(more) != 0 {
					continue
				}
				if len(partial) != 0 {
					return errors.New("incomplete PCM timing row; queue retained")
				}
				return t.checkQueueEnd(audio)
			}
			if len(t.batch) != 0 && !time.Now().Before(t.batchDeadline) {
				t.submitBatch()
			}
			if t.session != nil && !time.Now().Before(t.keepAliveAt) {
				if err := t.session.keepAlive(); err != nil {
					t.failNetwork(err)
				} else {
					t.keepAliveAt = time.Now().Add(deepgramKeepInterval)
				}
			}
			wait := queuePoll
			if len(t.batch) != 0 {
				wait = min(wait, time.Until(t.batchDeadline))
			}
			timer := time.NewTimer(wait)
			select {
			case <-timer.C:
			case <-r.captureDone:
			case <-r.ctx.Done():
			}
			timer.Stop()
			continue
		}
		if err != nil {
			return err
		}
		var m row
		if err := json.Unmarshal(partial, &m); err != nil {
			return err
		}
		partial = partial[:0]
		if m.Offset != t.nextOffset || m.Bytes <= 0 || m.Bytes > 2*pcmBytesPerSecond || m.Bytes%2 != 0 ||
			m.Offset > math.MaxInt64-int64(m.Bytes) || !(m.End > m.Start) || math.IsInf(m.End-m.Start, 0) {
			return errors.New("invalid or noncontiguous PCM queue mapping")
		}
		if m.Discontinuity {
			t.finishEpoch()
		}
		t.addRow(m)
		if cap(pcm) < m.Bytes {
			pcm = make([]byte, m.Bytes)
		}
		pcm = pcm[:m.Bytes]
		if _, err := audio.ReadAt(pcm, m.Offset); err != nil {
			return fmt.Errorf("published PCM is missing: %w", err)
		}
		if t.networkErr != nil {
			continue // Keep reading the local queue without another submission.
		}
		if len(t.batch) != 0 && (len(t.batch)+len(pcm) > appendBatchBytes || !time.Now().Before(t.batchDeadline)) {
			t.submitBatch()
		}
		if t.networkErr == nil {
			if len(t.batch) == 0 {
				t.batchOffset = m.Offset
				t.batchDeadline = time.Now().Add(appendBatchWait)
			}
			t.batch = append(t.batch, pcm...)
			if len(t.batch) >= appendBatchBytes {
				t.submitBatch()
			}
		}
	}
}

func (t *deepgramTrack) checkQueueEnd(audio *os.File) error {
	if data, err := os.ReadFile(filepath.Join(t.r.dir, t.name+".stream.error")); err == nil {
		return fmt.Errorf("native transcription queue failed: %s", data)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	info, err := audio.Stat()
	if err != nil {
		return err
	}
	if info.Size() != t.nextOffset {
		return errors.New("PCM queue has unpublished audio bytes; queue retained")
	}
	return nil
}

func (t *deepgramTrack) failNetwork(err error) {
	if t.networkErr == nil {
		t.networkErr = err
		t.r.store.state(t.name, "degraded", err)
	}
	t.closeEpoch()
}

func (t *deepgramTrack) finishEpoch() {
	t.submitBatch()
	if t.session != nil {
		ctx, cancel := context.WithTimeout(t.r.ctx, deepgramDrainWait)
		err := t.session.drain(ctx)
		cancel()
		if err != nil {
			t.failNetwork(err)
			return
		}
	}
	t.closeEpoch()
}

func (t *deepgramTrack) closeEpoch() {
	if t.session != nil {
		t.session.close()
		t.session = nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.epoch != nil {
		t.r.store.retireProvisional(t.name, func(string) bool { return false })
	}
	t.epoch = nil
	t.rows = nil
}

func (t *deepgramTrack) submitBatch() {
	if len(t.batch) == 0 {
		return
	}
	defer func() { t.batch = t.batch[:0] }()
	if t.networkErr != nil {
		return
	}
	if err := t.r.ctx.Err(); err != nil {
		t.failNetwork(err)
		return
	}
	if t.r.replay {
		// Deepgram documents a 1.25x real-time limit for streaming replay.
		// Do not accumulate credit for bursts while a write or drain stalls.
		if wait := time.Until(t.replaySendAt); wait > 0 {
			timer := time.NewTimer(wait)
			defer timer.Stop()
			select {
			case <-timer.C:
			case <-t.r.ctx.Done():
				t.failNetwork(t.r.ctx.Err())
				return
			}
		}
	}
	if t.session == nil {
		epoch := &deepgramEpoch{
			id:   fmt.Sprintf("%s-deepgram-%012d", t.name, t.batchOffset),
			base: t.batchOffset, submitted: t.batchOffset,
			finals: make(map[int64]deepgramFinalSpan), previewOffset: -1,
		}
		t.mu.Lock()
		t.epoch = epoch
		t.mu.Unlock()
		p, err := openDeepgram(t.r.ctx, t.r.deepgramURL, t.r.deepgramKey, func(result deepgramResult) error {
			return t.result(epoch, result)
		})
		if err != nil {
			t.failNetwork(err)
			return
		}
		t.session = p
		t.r.store.state(t.name, "streaming", nil)
	}
	if err := t.r.store.submitAudio(t.name, len(t.batch), func() error {
		// A result can arrive as the write returns. Validate it against the
		// successful local write, never against bytes only staged in the queue.
		t.mu.Lock()
		defer t.mu.Unlock()
		if t.epoch.submitted != t.batchOffset {
			return errors.New("noncontiguous Deepgram submission")
		}
		if err := t.session.append(t.batch); err != nil {
			return err
		}
		t.epoch.submitted += int64(len(t.batch))
		return nil
	}); err != nil {
		t.failNetwork(err)
		return
	}
	now := time.Now()
	t.keepAliveAt = now.Add(deepgramKeepInterval)
	if t.r.replay {
		t.replaySendAt = now.Add(time.Duration(len(t.batch)) * time.Second / (pcmBytesPerSecond * 5 / 4))
	}
}

func (t *deepgramTrack) addRow(m row) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.nextOffset = m.Offset + int64(m.Bytes)
	t.captureEnd = max(t.captureEnd, m.End)
	if t.networkErr == nil {
		t.rows = append(t.rows, m)
	}
	if n := len(t.pending); n > 0 && !m.Discontinuity && rangeEnd(t.pending[n-1]) == m.Offset {
		t.pending[n-1].Bytes += int64(m.Bytes)
		t.pending[n-1].End = m.End
	} else {
		t.pending = append(t.pending, t.newRange(m.Offset, t.nextOffset, m.Start, m.End))
	}
	t.r.store.setDeepgramPending(t.name, t.pending)
}

func (t *deepgramTrack) newRange(lo, hi int64, start, end float64) Range {
	return Range{ID: fmt.Sprintf("%s-%012d", t.name, lo), Track: t.name, Offset: lo, Bytes: hi - lo, Start: start, End: end}
}

func rangeEnd(r Range) int64 { return r.Offset + r.Bytes }

func (t *deepgramTrack) captureRange(lo, hi int64) Range {
	// Starts at a row boundary use the newer clock observation; ends use
	// the preceding row. Inside a row, interpolate its observed times.
	a := sort.Search(len(t.rows), func(i int) bool { return t.rows[i].Offset+int64(t.rows[i].Bytes) > lo })
	b := sort.Search(len(t.rows), func(i int) bool { return t.rows[i].Offset+int64(t.rows[i].Bytes) >= hi })
	at := func(m row, offset int64) float64 {
		if offset == m.Offset+int64(m.Bytes) {
			return m.End
		}
		return m.Start + (m.End-m.Start)*(float64(offset-m.Offset)/float64(m.Bytes))
	}
	return t.newRange(lo, hi, at(t.rows[a], lo), at(t.rows[b], hi))
}

func (t *deepgramTrack) result(epoch *deepgramEpoch, event deepgramResult) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.epoch != epoch {
		return errors.New("stale Deepgram result epoch")
	}
	if !event.HasText {
		return nil // Missing transcript is not explicit empty coverage.
	}
	end := event.Start + event.Duration
	limit := (epoch.submitted - epoch.base) / 2
	submittedEnd := float64(limit) / deepgramSampleRate
	// Permit one ULP for Start+Duration, then round each endpoint to a
	// sample. Never clip a result to make it fit the submitted watermark.
	if !(event.Start >= 0 && event.Duration >= 0 && end <= math.Nextafter(submittedEnd, math.Inf(1))) {
		if !event.Final {
			return nil // A bad preview cannot claim coverage or end the stream.
		}
		// Keep the fractional overrun: rounding it down to zero would hide
		// the difference between a sub-sample mismatch and no mismatch.
		return fmt.Errorf("Deepgram final is outside locally submitted audio (start_s=%.9f, duration_s=%.9f, end_s=%.9f, submitted_samples=%d, overrun_samples=%.6g, queued_ahead_samples=%d)",
			event.Start, event.Duration, end, limit, (end-submittedEnd)*deepgramSampleRate, (t.nextOffset-epoch.submitted)/2)
	}
	a, b := int64(math.Round(event.Start*deepgramSampleRate)), int64(math.Round(end*deepgramSampleRate))
	if b > limit || (a == b && (event.Duration != 0 || event.Text != "")) {
		if !event.Final {
			return nil
		}
		return errors.New("invalid Deepgram final sample interval")
	}
	if a == b {
		return nil // Zero-duration empty result owns no samples.
	}
	lo, hi := epoch.base+2*a, epoch.base+2*b
	i := sort.Search(len(t.pending), func(i int) bool { return rangeEnd(t.pending[i]) > lo })
	contained := i < len(t.pending) && lo >= t.pending[i].Offset && hi <= rangeEnd(t.pending[i])
	if !event.Final {
		if !contained || lo < epoch.previewOffset {
			return nil // Do not replace the preview with an older region.
		}
		epoch.previewOffset = lo
		t.r.store.retireProvisional(t.name, func(string) bool { return false })
		if event.Text == "" {
			return nil
		}
		return t.r.store.addProvisional(t.name, epoch.id, event.Text)
	}
	if old, ok := epoch.finals[lo]; ok && old.end == hi && old.text == event.Text {
		return nil
	}
	if !contained {
		// Do not trim text to fit a pending range. Keep existing evidence
		// and leave uncovered audio pending for a later final.
		t.r.store.recordOverlappingFinal(t.name)
		return nil
	}
	span := t.captureRange(lo, hi)
	if !(span.End > span.Start) {
		return errors.New("Deepgram final maps to a nonpositive capture interval")
	}
	result := finalResult{itemID: fmt.Sprintf("%s/%d-%d", epoch.id, lo, hi), sessionID: epoch.id, text: event.Text}
	if err := t.r.store.finalize(turn{Range: span}, result); err != nil {
		return err
	}
	epoch.finals[lo] = deepgramFinalSpan{hi, event.Text}
	remaining := t.pending[i]
	var pieces []Range
	if remaining.Offset < lo {
		pieces = append(pieces, t.captureRange(remaining.Offset, lo))
	}
	if hi < rangeEnd(remaining) {
		pieces = append(pieces, t.captureRange(hi, rangeEnd(remaining)))
	}
	t.pending = slices.Replace(t.pending, i, i+1, pieces...)
	t.r.store.setDeepgramPending(t.name, t.pending)
	if epoch.previewOffset >= 0 && epoch.previewOffset < hi {
		t.r.store.retireProvisional(t.name, func(string) bool { return false })
		epoch.previewOffset = hi
	}
	return nil
}

// If the native conversion queue failed, the CAF journal can still describe
// the unconverted suffix. It has no canonical PCM byte count, so don't invent one.
func (t *deepgramTrack) retainCaptureSuffix() {
	file, err := os.Open(filepath.Join(t.r.dir, t.name+".timeline.jsonl"))
	if err != nil {
		return
	}
	defer file.Close()
	end := t.captureEnd
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		var m row
		if json.Unmarshal(scanner.Bytes(), &m) == nil {
			end = max(end, m.End)
		}
	}
	if end > t.captureEnd+0.002 {
		t.pending = append(t.pending, t.newRange(t.nextOffset, t.nextOffset, t.captureEnd, end))
		t.r.store.setDeepgramPending(t.name, t.pending)
	}
}

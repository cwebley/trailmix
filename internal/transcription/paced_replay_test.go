package transcription

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"testing"
	"time"

	"github.com/cwebley/trailmix/internal/meeting"
	"github.com/gorilla/websocket"
)

const (
	replayCadence    = 10 * time.Millisecond
	replayEnd        = 2 * time.Second
	replayFinalDelay = 15 * time.Millisecond
)

type replayRow struct {
	row
	pcm       []byte
	due       time.Duration
	available time.Time
}

type replayTurn struct {
	first, end int // half-open row indices in this track
	rangeWant  Range
	padding    int
}

type replayTrack struct {
	name  string
	rows  []*replayRow
	turns []replayTurn
}

func pacedFixture() []replayTrack {
	tracks := []replayTrack{{name: "microphone"}, {name: "system"}}
	const cadenceMS = int(replayCadence / time.Millisecond)
	const rowBytes = cadenceMS * 48 // 24 kHz mono PCM16
	for _, span := range []struct{ track, startMS, endMS, padding int }{
		{0, 0, int(replayEnd / time.Millisecond), 0}, {1, 30, 80, 2400}, {1, 210, 1930, 0},
	} {
		tr := &tracks[span.track]
		first := len(tr.rows)
		offset := int64(first * rowBytes)
		want := Range{ID: fmt.Sprintf("%s-%012d", tr.name, offset), Track: tr.name, Offset: offset,
			Bytes: int64((span.endMS - span.startMS) * 48), Start: float64(span.startMS) / 1000, End: float64(span.endMS) / 1000}
		for start := span.startMS; start < span.endMS; start += cadenceMS {
			end := start + cadenceMS
			pcm := make([]byte, rowBytes)
			for i := 0; i < len(pcm)/2; i++ {
				// Distinct voiced patterns per track and row. Integer-only, little endian.
				sample := (1 - 2*(i/30%2)) * (2000 + 3000*span.track + len(tr.rows))
				binary.LittleEndian.PutUint16(pcm[2*i:], uint16(int16(sample)))
			}
			r := row{Offset: int64(len(tr.rows) * len(pcm)), Bytes: len(pcm), Start: float64(start) / 1000,
				End: float64(end) / 1000, Discontinuity: start == span.startMS && first != 0}
			tr.rows = append(tr.rows, &replayRow{row: r, pcm: pcm, due: time.Duration(end) * time.Millisecond})
		}
		tr.turns = append(tr.turns, replayTurn{first: first, end: len(tr.rows), rangeWant: want, padding: span.padding})
	}
	return tracks
}

// Only the loopback URL routing and result timestamps differ from the normal
// path. All callbacks, including submitAudio, reach the real store.
type replayBackend struct {
	url, model string
	results    map[string]*replayResults
}

func (b replayBackend) open(ctx context.Context, track string, store turnResults) (turnSession, error) {
	r := b.results[track]
	r.turnResults = store
	return (openAIBackend{url: b.url + "/" + track, key: "test-key", model: b.model}).open(ctx, track, r)
}

type replayAppend struct {
	at   time.Time
	size int
}

type replayResults struct {
	turnResults
	confirmed []replayAppend
	previews  map[string]time.Time
	finals    map[string]time.Time
}

func (r *replayResults) submitAudio(track string, size int, send func() error) error {
	if err := r.turnResults.submitAudio(track, size, send); err != nil {
		return err
	}
	r.confirmed = append(r.confirmed, replayAppend{time.Now(), size})
	return nil
}

func (r *replayResults) addProvisional(track, item, delta string) error {
	if err := r.turnResults.addProvisional(track, item, delta); err != nil {
		return err
	}
	r.previews[item] = time.Now()
	return nil
}

func (r *replayResults) finalize(t turn, result finalResult) error {
	if err := r.turnResults.finalize(t, result); err != nil {
		return err
	}
	r.finals[t.ID] = time.Now()
	return nil
}

type replayPeer struct {
	appends []replayAppend
	err     error
}

func serveReplay(c *websocket.Conn, tr replayTrack) (p replayPeer) {
	// Leave the runner's own drain timeout in charge even on a slow disk.
	if p.err = c.SetReadDeadline(time.Now().Add(replayEnd + 20*time.Second)); p.err != nil {
		return p
	}
	type frame struct {
		Type, Audio string
		EventID     string `json:"event_id"`
	}
	appendFrame := func(want []byte, rowBytes int) (int, error) {
		var f frame
		if err := c.ReadJSON(&f); err != nil {
			return 0, err
		}
		at := time.Now()
		pcm, err := base64.StdEncoding.DecodeString(f.Audio)
		if f.Type != "input_audio_buffer.append" || err != nil || len(pcm) == 0 || len(pcm) > len(want) || len(pcm) > appendBatchBytes ||
			len(pcm)%rowBytes != 0 || !bytes.Equal(pcm, want[:len(pcm)]) {
			return 0, fmt.Errorf("append %d: got %s with %d decoded bytes, want whole rows from %d remaining PCM bytes", len(p.appends), f.Type, len(pcm), len(want))
		}
		p.appends = append(p.appends, replayAppend{at, len(pcm)})
		return len(pcm), nil
	}
	for _, turn := range tr.turns {
		id := turn.rangeWant.ID
		var pcm []byte
		for _, row := range tr.rows[turn.first:turn.end] {
			pcm = append(pcm, row.pcm...)
		}
		for offset := 0; offset < len(pcm); {
			n, err := appendFrame(pcm[offset:], tr.rows[turn.first].Bytes)
			if err != nil {
				p.err = err
				return p
			}
			if offset == 0 {
				p.err = c.WriteJSON(openAIEvent{Type: "conversation.item.input_audio_transcription.delta", ItemID: id, Delta: "synthetic preview"})
				if p.err != nil {
					return p
				}
			}
			offset += n
		}
		if turn.padding > 0 {
			if _, p.err = appendFrame(make([]byte, turn.padding), turn.padding); p.err != nil {
				return p
			}
		}
		var f frame
		if p.err = c.ReadJSON(&f); p.err != nil {
			return p
		}
		if f.Type != "input_audio_buffer.commit" || f.EventID != id {
			p.err = fmt.Errorf("want commit for %s, got %+v", id, f)
			return p
		}
		if p.err = c.WriteJSON(openAIEvent{Type: "input_audio_buffer.committed", ItemID: id}); p.err != nil {
			return p
		}
		time.Sleep(replayFinalDelay)
		p.err = c.WriteJSON(openAIEvent{Type: "conversation.item.input_audio_transcription.completed", ItemID: id, Transcript: "synthetic final"})
		if p.err != nil {
			return p
		}
	}
	// Let the adapter close after drain; closing first can race its health check.
	if _, _, err := c.ReadMessage(); err == nil {
		p.err = fmt.Errorf("unexpected frame after last commit")
	}
	return p
}

type replayRowTiming struct {
	bytes              int
	available, settled time.Duration
}

// A row is pending in [available, settled). No padding or timeline gaps count
// as backlog. Publish and settle edges at the same instant net to one change.
func replayBacklog(rows []replayRowTiming, at time.Duration) (peak, pending int) {
	type edge struct {
		at    time.Duration
		bytes int
	}
	edges := make([]edge, 0, 2*len(rows))
	for _, r := range rows {
		edges = append(edges, edge{r.available, r.bytes}, edge{r.settled, -r.bytes})
	}
	sort.Slice(edges, func(i, j int) bool { return edges[i].at < edges[j].at })
	total := 0
	for i, e := range edges {
		total += e.bytes
		if i+1 == len(edges) || edges[i+1].at != e.at {
			peak = max(peak, total)
			if e.at <= at {
				pending = total
			}
		}
	}
	return peak, pending
}

func replayP95(lags []time.Duration) time.Duration {
	slices.Sort(lags)
	return lags[(95*len(lags)+99)/100-1]
}

func TestReplayBacklog(t *testing.T) {
	rows := []replayRowTiming{{480, 10, 40}, {480, 20, 30}, {960, 40, 50}}
	for _, want := range []struct {
		at      time.Duration
		pending int
	}{{9, 0}, {20, 960}, {30, 480}, {40, 960}, {49, 960}, {50, 0}} {
		if peak, pending := replayBacklog(rows, want.at); peak != 960 || pending != want.pending {
			t.Errorf("at %v: peak=%d pending=%d, want 960/%d", want.at, peak, pending, want.pending)
		}
	}
	if got := replayP95([]time.Duration{23, 5, 17, 8}); got != 23 {
		t.Errorf("p95 = %v, want 23ns", got)
	}
}

type replayPublication struct {
	*replayRow
	q *queueWriter
}

type replayCapture struct {
	tracks   []replayTrack
	timeline []replayPublication
	queues   []*queueWriter
}

func preparePacedReplay(t *testing.T, dir string, pin Intent) replayCapture {
	t.Helper()
	format := recordingFormat{fixtureID, RecordingFormatVersion, true}
	for name, data := range map[string]any{
		"meeting.json": map[string]string{"id": fixtureID}, RecordingMarkerFile: format, IntentFile: pin,
		"session.json": struct {
			recordingFormat
			Directory string    `json:"directory"`
			State     string    `json:"state"`
			StartedAt time.Time `json:"started_at"`
		}{format, dir, "recording", time.Now().UTC()},
	} {
		if err := meeting.WriteJSON(filepath.Join(dir, name), data); err != nil {
			t.Fatal(err)
		}
	}

	capture := replayCapture{tracks: pacedFixture()}
	for _, tr := range capture.tracks {
		q := queue(t, dir, tr.name)
		capture.queues = append(capture.queues, q)
		for _, r := range tr.rows {
			capture.timeline = append(capture.timeline, replayPublication{r, q})
		}
	}
	sort.SliceStable(capture.timeline, func(i, j int) bool { return capture.timeline[i].due < capture.timeline[j].due })
	return capture
}

func (c replayCapture) play(t *testing.T, runner *Runner) (origin, stop, finished time.Time, maxPublishLate time.Duration) {
	t.Helper()
	t.Cleanup(func() { _ = runner.Finish() })
	origin = time.Now()
	runner.CaptureClock(0)
	for _, p := range c.timeline {
		time.Sleep(time.Until(origin.Add(p.due)))
		if _, err := p.q.audio.Write(p.pcm); err != nil {
			t.Fatal(err)
		}
		p.available = time.Now() // just before writing the PCM's complete journal row
		maxPublishLate = max(maxPublishLate, p.available.Sub(origin)-p.due)
		if err := json.NewEncoder(p.q.journal).Encode(p.row); err != nil {
			t.Fatal(err)
		}
	}
	for _, q := range c.queues {
		if err := q.audio.Close(); err != nil {
			t.Fatal(err)
		}
		if err := q.journal.Close(); err != nil {
			t.Fatal(err)
		}
	}
	stop = time.Now()
	if err := runner.Finish(); err != nil {
		t.Fatal(err)
	}
	return origin, stop, time.Now(), maxPublishLate
}

func TestPacedOpenAIReplay(t *testing.T) {
	dir := t.TempDir()
	capture := preparePacedReplay(t, dir, OpenAIIntent(fixtureID))
	tracks := capture.tracks
	results := make(map[string]*replayResults)
	peers := make(map[string]chan replayPeer)
	byPath := make(map[string]replayTrack)
	for _, tr := range tracks {
		results[tr.name] = &replayResults{previews: map[string]time.Time{}, finals: map[string]time.Time{}}
		peers[tr.name] = make(chan replayPeer, 1)
		byPath["/"+tr.name] = tr
	}
	url := testServerRoute(t, 0, func(path string, c *websocket.Conn) {
		tr, ok := byPath[path]
		if !ok {
			t.Errorf("unexpected replay path %q", path)
			return
		}
		peers[tr.name] <- serveReplay(c, tr)
	})

	pin, guard, err := admitIntent(dir, false, meeting.WriteJSON)
	if err != nil {
		t.Fatal(err)
	}
	s, err := openStore(dir, pin, guard)
	if err != nil {
		guard.Close()
		t.Fatal(err)
	}
	// Use the existing test seam to time the real synced write, under the
	// ledger mutex. This excludes lock wait and the initial/closing updates.
	var writes int
	var writeTime, maxWrite time.Duration
	write := s.usage.write
	s.usage.write = func(path string, value any) error {
		start := time.Now()
		err := write(path, value)
		if value.(usageData).Attempts[0].State == "active" {
			elapsed := time.Since(start)
			writes++
			writeTime += elapsed
			maxWrite = max(maxWrite, elapsed)
		}
		return err
	}
	runner := runWithStore(dir, s, replayBackend{url: url, model: pin.Model, results: results}, false)
	origin, stop, finished, maxPublishLate := capture.play(t, runner)
	verifyReplayFixture(t, dir)
	passages, status, err := Read(dir)
	if err != nil || status.State != "complete" || len(passages) != 3 {
		t.Fatalf("replay did not finalize: passages=%+v status=%+v error=%v", passages, status, err)
	}
	ledger, err := readUsage(s.dir)
	if err != nil || len(ledger.Attempts) != 1 || ledger.Attempts[0].State != "closed" || status.AttemptID != ledger.Attempts[0].ID || status.UsageUnavailable || status.LegacyUsageIncomplete {
		t.Fatalf("unexpected replay ledger: %+v, %v", ledger, err)
	}
	totalAppends := 0
	for _, tr := range tracks {
		select {
		case peer := <-peers[tr.name]:
			if peer.err != nil {
				t.Fatalf("%s peer: %v", tr.name, peer.err)
			}
			totalAppends += len(peer.appends)
			reportReplayTrack(t, tr, peer, results[tr.name], passages, status.Tracks[tr.name], *ledger.Attempts[0].track(tr.name), origin, stop, finished)
		case <-time.After(5 * time.Second):
			t.Fatalf("%s peer did not exit", tr.name)
		}
	}
	if writes != 2*totalAppends {
		t.Fatalf("got %d synced append writes for %d frames, want two per frame", writes, totalAppends)
	}
	t.Logf("paced loopback: cadence=%s timeline=%s max_publish_late=%s stop_to_drain=%s stop_to_finish=%s ledger_writes=%d write_total=%s write_mean=%s write_max=%s",
		replayCadence, replayEnd, maxPublishLate, time.Duration(status.FinalizationSeconds*float64(time.Second)), finished.Sub(stop), writes, writeTime, writeTime/time.Duration(writes), maxWrite)
}

func reportReplayTrack(t *testing.T, tr replayTrack, peer replayPeer, local *replayResults, passages []Passage, status TrackStatus, usage usageCounters, origin, stop, finished time.Time) {
	t.Helper()
	if len(local.confirmed) != len(peer.appends) || len(status.Pending) != 0 || len(status.Provisional) != 0 || status.Finals != len(tr.turns) {
		t.Fatalf("%s: incomplete or mismatched results: %+v, peer appends=%d local appends=%d", tr.name, status, len(peer.appends), len(local.confirmed))
	}
	var wireBytes, paddingBytes, index int
	var received, confirmed []replayRowTiming
	var peerLags, confirmLags []time.Duration
	var first, last []time.Duration
	for _, turn := range tr.turns {
		for i := turn.first; i < turn.end; {
			if index >= len(peer.appends) || peer.appends[index].size != local.confirmed[index].size {
				t.Fatalf("%s: missing or wrong-sized append at %d", tr.name, index)
			}
			frame, rowBytes := peer.appends[index].size, tr.rows[i].Bytes
			n := frame / rowBytes
			if n == 0 || frame%rowBytes != 0 || i+n > turn.end {
				t.Fatalf("%s: frame %d doesn't contain whole rows within one turn", tr.name, index)
			}
			arrival, settled := peer.appends[index].at.Sub(origin), local.confirmed[index].at.Sub(origin)
			for _, r := range tr.rows[i : i+n] {
				from := r.available.Sub(origin)
				if arrival < from || settled < from {
					t.Fatalf("%s: append precedes publication at %d", tr.name, index)
				}
				received = append(received, replayRowTiming{r.Bytes, from, arrival})
				confirmed = append(confirmed, replayRowTiming{r.Bytes, from, settled})
				peerLags = append(peerLags, arrival-from)
				confirmLags = append(confirmLags, settled-from)
				if r.due <= time.Second {
					first = append(first, settled-from)
				}
				if r.due > replayEnd-time.Second {
					last = append(last, settled-from)
				}
			}
			wireBytes += frame
			i += n
			index++
		}
		if turn.padding > 0 {
			if index >= len(peer.appends) || peer.appends[index].size != turn.padding || local.confirmed[index].size != turn.padding {
				t.Fatalf("%s: missing padding at %d", tr.name, index)
			}
			wireBytes += turn.padding
			paddingBytes += turn.padding
			index++
		}
		want := turn.rangeWant
		i := slices.IndexFunc(passages, func(p Passage) bool { return p.ID == want.ID })
		if i < 0 || passages[i].Range != want || passages[i].Text != "synthetic final" || passages[i].CaptureToFinalSeconds == nil {
			t.Fatalf("%s: missing or changed passage, want %+v, got %+v", tr.name, want, passages)
		}
		preview, final := local.previews[want.ID], local.finals[want.ID]
		previewLag := preview.Sub(tr.rows[turn.first].available)
		finalLag := final.Sub(tr.rows[turn.end-1].available)
		if previewLag < 0 || finalLag < 0 || final.Before(preview) || final.After(finished) {
			t.Fatalf("%s: missing or out-of-order transcript events", want.ID)
		}
		t.Logf("%s [%.3f, %.3f)s: publish_to_preview=%s last_publish_to_durable_final=%s commit_to_final_event=%s capture_end_to_final_event=%s",
			want.ID, want.Start, want.End, previewLag, finalLag, time.Duration(passages[i].CommitToFinalSeconds*float64(time.Second)),
			time.Duration(*passages[i].CaptureToFinalSeconds*float64(time.Second)))
	}
	if index != len(peer.appends) || usage.Written != int64(wireBytes) || usage.Uncertain != 0 || status.SubmittedSeconds != float64(wireBytes)/48000 || status.UncertainSubmissionSeconds != 0 {
		t.Fatalf("%s: disagreeing wire, disk ledger or status: wire=%d ledger=%+v status=%+v", tr.name, wireBytes, usage, status)
	}
	for _, m := range []struct {
		name string
		rows []replayRowTiming
		lags []time.Duration
	}{{"peer", received, peerLags}, {"confirmed", confirmed, confirmLags}} {
		peak, atStop := replayBacklog(m.rows, stop.Sub(origin))
		_, atEnd := replayBacklog(m.rows, finished.Sub(origin))
		if atEnd != 0 {
			t.Fatalf("%s: nonzero %s backlog after drain", tr.name, m.name)
		}
		t.Logf("%s %s: append_lag_p95=%s max=%s backlog_bytes_peak=%d stop=%d end=%d",
			tr.name, m.name, replayP95(m.lags), slices.Max(m.lags), peak, atStop, atEnd)
	}
	t.Logf("%s: confirmed_lag_p95_first_second=%s last_second=%s submitted_bytes=%d submitted_seconds=%.3f padding_bytes=%d uncertain_bytes=%d",
		tr.name, replayP95(first), replayP95(last), usage.Written, status.SubmittedSeconds, paddingBytes, usage.Uncertain)
}

func verifyReplayFixture(t *testing.T, dir string) {
	t.Helper()
	for _, f := range []struct{ name, sha256 string }{
		{"microphone.stream.pcm", "40ce53346d8e19323678da1f34c50cddd0515add1f6f1afdb7df7ed65e0035a7"},
		{"microphone.stream.jsonl", "70b89595c44d94871c361959df3d27201383f8f2196306e341c6551e80447630"},
		{"system.stream.pcm", "feb4effc6eeb29325f814651dc52bd87765eb48f572743306357643c73c4a3e0"},
		{"system.stream.jsonl", "d2e46a626c0c8f57f6dcf535bff77209ddcd3f6e56be64309a22b2d143833c2d"},
	} {
		data, err := os.ReadFile(filepath.Join(dir, f.name))
		if err != nil {
			t.Fatal(err)
		}
		got := fmt.Sprintf("%x", sha256.Sum256(data))
		if got != f.sha256 {
			t.Errorf("fixture %s sha256=%s, want %s", f.name, got, f.sha256)
		}
		t.Logf("fixture %s sha256=%s", f.name, got)
	}
}

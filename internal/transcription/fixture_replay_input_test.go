package transcription

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

const (
	fixtureReplayLimit = 90 * time.Second
	fixtureSampleSec   = 1.0 / 24000
)

var fixtureTracks = [...]string{"microphone", "system"}

type fixtureReplayRow struct {
	row
	line []byte // exact, including newline
	due  time.Duration
}

type fixtureReplayTrack struct {
	pcm  []byte
	rows []fixtureReplayRow
	info fixtureReplayIdentity
}

type fixtureReplayIdentity struct {
	PCMSHA256    string  `json:"pcm_sha256"`
	TimingSHA256 string  `json:"timing_sha256"`
	PCMBytes     int     `json:"pcm_bytes"`
	Rows         int     `json:"rows"`
	Start        float64 `json:"start_seconds"`
	End          float64 `json:"end_seconds"`
}

func fixtureDigest(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

// Only inspect names, not contents, when checking for recording ancestors.
func outsideRecording(dir string) error {
	for {
		for _, marker := range []string{RecordingMarkerFile, "meeting.json", "session.json", "transcription"} {
			_, err := os.Lstat(filepath.Join(dir, marker))
			if err == nil {
				return errors.New("replay requires a standalone fixture and output outside recording directories")
			}
			if !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return nil
		}
		dir = parent
	}
}

func readFixtureFile(path string, limit int64) ([]byte, error) {
	valid := func(info os.FileInfo) bool {
		return info.Mode().IsRegular() && info.Sys().(*syscall.Stat_t).Nlink == 1 && info.Size() >= 1 && info.Size() <= limit
	}
	before, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !valid(before) {
		return nil, errors.New("expected a nonempty, bounded, standalone regular file")
	}
	// Check the opened file too. Do not follow a replaced leaf symlink or
	// block if a FIFO replaces the file between the two calls.
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !valid(info) || !os.SameFile(before, info) {
		return nil, errors.New("fixture file changed while opening")
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) != info.Size() {
		return nil, errors.New("fixture file changed size while reading")
	}
	return data, nil
}

func decodeFixtureRow(data []byte) (row, error) {
	var r row
	d := json.NewDecoder(bytes.NewReader(data))
	if k, err := d.Token(); err != nil || k != json.Delim('{') {
		return r, errors.New("expected a timing object")
	}
	fields := map[string]any{
		"offset": &r.Offset, "bytes": &r.Bytes, "start_seconds": &r.Start,
		"end_seconds": &r.End, "discontinuity": &r.Discontinuity,
	}
	for d.More() {
		key, err := d.Token()
		name, ok := key.(string)
		dst, known := fields[name]
		if err != nil || !ok || !known {
			return r, errors.New("invalid, duplicate or unknown timing key")
		}
		delete(fields, name)
		var raw json.RawMessage
		if err := d.Decode(&raw); err != nil || bytes.Equal(raw, []byte("null")) || json.Unmarshal(raw, dst) != nil {
			return r, errors.New("invalid timing value")
		}
	}
	if k, err := d.Token(); err != nil || k != json.Delim('}') || len(fields) != 0 {
		return r, errors.New("incomplete timing object")
	}
	if _, err := d.Token(); err != io.EOF {
		return r, errors.New("trailing data after timing object")
	}
	return r, nil
}

func parseFixtureTrack(pcm, timing []byte) (fixtureReplayTrack, error) {
	out := fixtureReplayTrack{pcm: pcm}
	var offset int64
	var prevEnd float64
	for rest := timing; len(rest) != 0; {
		n := bytes.IndexByte(rest, '\n') + 1
		if n == 0 || n > 4096 {
			return out, errors.New("missing newline or oversized timing row")
		}
		line := rest[:n]
		rest = rest[n:]
		r, err := decodeFixtureRow(line)
		if err != nil {
			return out, fmt.Errorf("row %d: %w", len(out.rows)+1, err)
		}
		first := len(out.rows) == 0
		// Floating-point noise up to 1 ns is not a capture gap. Require
		// an explicit forward discontinuity for anything larger.
		gap := r.Start - prevEnd
		if r.Offset != offset || r.Bytes <= 0 || r.Bytes > 2*pcmBytesPerSecond || r.Bytes%2 != 0 ||
			int64(r.Bytes) > int64(len(pcm))-offset || r.Start < 0 || r.End <= r.Start || r.End > fixtureReplayLimit.Seconds() ||
			math.Abs(r.End-r.Start-float64(r.Bytes)/pcmBytesPerSecond) > fixtureSampleSec+1e-9 ||
			(first && r.Discontinuity) || (!first && (gap < -1e-9 || r.Discontinuity != (gap > 1e-9))) {
			return out, fmt.Errorf("row %d: inconsistent canonical PCM or capture clock", len(out.rows)+1)
		}
		offset += int64(r.Bytes)
		prevEnd = r.End
		out.rows = append(out.rows, fixtureReplayRow{row: r, line: line, due: time.Duration(math.Round(r.End * float64(time.Second)))})
	}
	if len(out.rows) == 0 || offset != int64(len(pcm)) {
		return out, errors.New("timing rows must cover the entire PCM file")
	}
	out.info = fixtureReplayIdentity{fixtureDigest(pcm), fixtureDigest(timing), len(pcm), len(out.rows), out.rows[0].Start, prevEnd}
	return out, nil
}

func loadReplayFixture(dir string) (map[string]fixtureReplayTrack, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	dir, err = filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, err
	}
	if err := outsideRecording(dir); err != nil {
		return nil, err
	}
	tracks := make(map[string]fixtureReplayTrack, len(fixtureTracks))
	for _, name := range fixtureTracks {
		pcm, err := readFixtureFile(filepath.Join(dir, name+".stream.pcm"), int64(fixtureReplayLimit.Seconds())*pcmBytesPerSecond)
		if err != nil {
			return nil, fmt.Errorf("%s PCM: %w", name, err)
		}
		timing, err := readFixtureFile(filepath.Join(dir, name+".stream.jsonl"), 4<<20)
		if err != nil {
			return nil, fmt.Errorf("%s timing: %w", name, err)
		}
		track, err := parseFixtureTrack(pcm, timing)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		tracks[name] = track
	}
	return tracks, nil
}

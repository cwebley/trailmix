package transcription

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cwebley/trailmix/internal/meeting"
)

func deepgramTrackFixture(t *testing.T) *Runner {
	t.Helper()
	dir := t.TempDir()
	guard, err := lockWriter(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { guard.Close() })
	s, err := openStore(dir, DeepgramIntent(meeting.NewID()), guard)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	return &Runner{store: s, dir: dir, ctx: ctx, captureDone: make(chan struct{})}
}

func TestDeepgramTrackRequiresSubmittedSamplesAndExplicitFinals(t *testing.T) {
	r := deepgramTrackFixture(t)
	epoch := &deepgramEpoch{id: "test-epoch", submitted: 2400, finals: make(map[int64]deepgramFinalSpan), previewOffset: -1}
	d := deepgramTrack{r: r, name: "microphone", epoch: epoch}
	// Keep native clock drift at the row boundary. It is not a declared gap.
	d.addRow(row{Offset: 0, Bytes: 2400, Start: 3, End: 3.051})
	d.addRow(row{Offset: 2400, Bytes: 2400, Start: 3.052, End: 3.102})
	apply := func(r deepgramResult) {
		t.Helper()
		if err := d.result(epoch, r); err != nil {
			t.Fatal(err)
		}
	}
	status := func() TrackStatus { return r.Snapshot().Tracks["microphone"] }
	future := deepgramResult{Start: .025, Duration: .026, Final: true, Text: "queued, not written", HasText: true}
	err := d.result(epoch, future)
	if err == nil || status().Finals != 0 {
		t.Fatalf("accepted final beyond submitted watermark: %v, %+v", err, status())
	}
	for _, field := range []string{"start_s=0.025000000", "duration_s=0.026000000", "end_s=0.051000000", "submitted_samples=1200", "overrun_samples=24", "queued_ahead_samples=1200"} {
		if !strings.Contains(err.Error(), field) {
			t.Errorf("missing %s in timing diagnostic: %v", field, err)
		}
	}
	if strings.Contains(err.Error(), future.Text) {
		t.Fatalf("timing diagnostic exposed transcript text: %v", err)
	}
	subSample := future
	subSample.Duration = .025001
	if err := d.result(epoch, subSample); err == nil || !strings.Contains(err.Error(), "overrun_samples=0.024,") {
		t.Fatalf("lost sub-sample overrun: %v", err)
	}
	apply(deepgramResult{Start: .025, Duration: .025, Text: "first preview", HasText: true})
	apply(deepgramResult{Start: .025, Duration: .025, Text: "replacement", HasText: true})
	apply(deepgramResult{Start: .01, Duration: .01, Text: "stale interim", HasText: true})
	future.Final = false
	apply(future) // Bad previews leave the current preview and coverage alone.
	if got := status(); got.Finals != 0 || len(got.Provisional) != 1 || got.Provisional[epoch.id] != "replacement" {
		t.Fatalf("interim did not replace preview: %+v", got)
	}
	first := deepgramResult{Start: .025, Duration: .025, Final: true, Text: "final", HasText: true}
	apply(first)
	apply(first) // Exact repeats do not change coverage or replace a passage.
	conflict := first
	conflict.Start = .03
	conflict.Duration = .02
	apply(conflict) // Unlike the exact repeat, this counts as a conflict.
	if got := status(); got.OverlappingFinals != 1 || got.Finals != 1 {
		t.Fatalf("wrong counts after duplicate and conflict: %+v", got)
	}
	epoch.submitted = 4800
	apply(deepgramResult{Start: .05, Duration: .05, Final: true})
	apply(deepgramResult{Start: .05, Duration: 0, Final: true, HasText: true})
	if got := status(); got.Finals != 1 || got.EmptyFinals != 0 || len(got.Provisional) != 0 || len(got.Pending) != 2 || got.Pending[1].Offset != 2400 || got.Pending[1].Bytes != 2400 {
		t.Fatalf("missing transcript or zero-length final changed coverage: %+v", got)
	}
	apply(deepgramResult{Start: .05, Duration: .025, Final: true, HasText: true})
	got := status()
	if got.Finals != 2 || got.EmptyFinals != 1 || len(got.Pending) != 2 || got.Pending[0].Bytes != 1200 || got.Pending[1].Offset != 3600 || got.Pending[1].Bytes != 1200 {
		t.Fatalf("explicit empty final did not subtract just its span: %+v", got)
	}
	p := r.store.finals[d.newRange(1200, 2400, 0, 0).ID]
	if math.Abs(p.Start-3.0255) > 1e-10 || p.End != 3.051 || p.Offset != 1200 || p.Bytes != 1200 || p.CommitToFinalSeconds != 0 || p.Text != "final" {
		t.Fatalf("final did not preserve capture mapping: %+v", p)
	}
	empty := r.store.finals[d.newRange(2400, 3600, 0, 0).ID]
	if empty.Start != 3.052 || math.Abs(empty.End-3.077) > 1e-10 || empty.Text != "" {
		t.Fatalf("row boundary or explicit empty not preserved: %+v", empty)
	}
}

func TestDeepgramTrackRetainsLaterCaptureAfterNetworkFailure(t *testing.T) {
	r := deepgramTrackFixture(t)
	q := queue(t, r.dir, "microphone")
	q.chunk(t, 1, .1, true, false)
	var requests atomic.Int32
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		requests.Add(1)
		http.Error(w, "synthetic handshake rejection", http.StatusUnauthorized)
	}))
	t.Cleanup(peer.Close)
	r.deepgramURL, r.deepgramKey = "ws"+strings.TrimPrefix(peer.URL, "http"), "synthetic-key"
	result := make(chan error, 1)
	go func() { result <- r.trackDeepgram("microphone") }()
	await(t, func() bool { return r.Snapshot().Tracks["microphone"].State == "degraded" })
	q.chunk(t, 3, .1, true, true)
	q.chunk(t, 3.1, .1, true, false)
	if err := os.WriteFile(filepath.Join(r.dir, "microphone.timeline.jsonl"), []byte("{\"end_seconds\":3.3}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.dir, "microphone.stream.error"), []byte("synthetic conversion failure"), 0600); err != nil {
		t.Fatal(err)
	}
	close(r.captureDone)
	select {
	case err := <-result:
		if err == nil || !strings.Contains(err.Error(), "HTTP 401") || !strings.Contains(err.Error(), "synthetic conversion failure") {
			t.Fatalf("missing track errors: %v", err)
		}
	case <-r.ctx.Done():
		t.Fatal("track did not stop")
	}
	got := r.Snapshot().Tracks["microphone"]
	if requests.Load() != 1 || got.SubmittedSeconds != 0 || got.UncertainSubmissionSeconds != 0 || len(got.Pending) != 3 ||
		got.Pending[0].Offset != 0 || got.Pending[0].Bytes != 4800 || got.Pending[1].Offset != 4800 || got.Pending[1].Bytes != 9600 || got.Pending[1].Start != 3 ||
		got.Pending[2].Offset != 14400 || got.Pending[2].Bytes != 0 || got.Pending[2].End != 3.3 {
		t.Fatalf("retention or reconnect error, with %d handshake(s): %+v", requests.Load(), got)
	}
}

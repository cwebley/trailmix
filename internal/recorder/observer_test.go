package recorder

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/cwebley/trailmix/internal/transcription"
)

func TestBriefIdleEvidence(t *testing.T) {
	p := testPaths(t)
	putCatalog(t, p.home+"/last.json", `{"state":"failed","error":"PRIVATE"}`)
	check := func(phase string) {
		t.Helper()
		before := catalogTree(t, p.home)
		b := readBrief(p, pollDeadline)
		if b.Phase != phase || b.Sample != nil || b.writerIdentity != (writerIdentity{}) || before != catalogTree(t, p.home) {
			t.Fatalf("%s: %+v", phase, b)
		}
	}
	check("unknown")
	guard, err := lock(p)
	catalogOK(t, err)
	check("unreachable")
	catalogOK(t, guard.Close())
	check("idle")
	catalogOK(t, os.Remove(p.home+"/recorder.lock"))
	catalogOK(t, os.Symlink("last.json", p.home+"/recorder.lock"))
	check("unknown")
}

func TestBriefGuardContention(t *testing.T) {
	p := testPaths(t)
	guard, err := lock(p)
	catalogOK(t, err)
	catalogOK(t, guard.Close())
	done, stopped := make(chan struct{}), make(chan struct{})
	ready := make(chan struct{})
	go func() {
		defer close(stopped)
		_ = readBrief(p, pollDeadline)
		close(ready)
		for {
			select {
			case <-done:
				return
			default:
				_ = readBrief(p, pollDeadline)
			}
		}
	}()
	defer func() { close(done); <-stopped }()
	<-ready
	for range 200 {
		guard, err := lock(p)
		catalogOK(t, err)
		b := readBrief(p, pollDeadline)
		catalogOK(t, guard.Close())
		if b.Phase != "unreachable" {
			t.Fatalf("writer guard held: %+v", b)
		}
	}
}

func TestBriefLifecycle(t *testing.T) {
	p := testPaths(t)
	s := testWriter()
	s.status.State = "pending"
	s.status.Directory = "PRIVATE"
	s.indicator = newIndicator()
	defer s.indicator.close()
	shutdown, err := s.listen(p)
	catalogOK(t, err)
	defer shutdown()
	before := catalogTree(t, p.home)
	check := func(phase string) briefStatus {
		t.Helper()
		b := readBrief(p, pollDeadline)
		data, _ := json.Marshal(b)
		if !b.validLive() || b.Phase != phase || b.writerIdentity != s.identity || strings.Contains(string(data), "PRIVATE") {
			t.Fatalf("%s: %s", phase, data)
		}
		return b
	}
	check("starting")
	s.mu.Lock()
	s.status.State = "recording"
	s.status.ElapsedSeconds = 17
	s.status.Tracks = map[string]track{"microphone": {Frames: 3, EndSeconds: 17, PeakMax: 1}, "PRIVATE": {}}
	s.status.Transcription = &transcription.Status{State: "degraded", Model: "PRIVATE"}
	s.clockUpdated = time.Now()
	s.mu.Unlock()
	b := check("recording")
	if b.Sample.Elapsed != 17 || b.Sample.Microphone != "buffers" || b.Sample.System != "unknown" || b.Sample.Transcription != "degraded" {
		t.Fatal(b.Sample)
	}
	s.mu.Lock()
	s.clockUpdated = time.Now().Add(-staleAfter)
	s.mu.Unlock()
	check("stale")
	s.stopRecording()
	check("stopping")
	saves := 0
	err = s.finalize(p, nil, func() { check("finalizing") }, func(paths, status) error {
		saves++
		if saves == 2 {
			return errors.New("PRIVATE")
		}
		return nil
	}, nil)
	if err == nil || check("failed").Reason != "persistence_failed" || before != catalogTree(t, p.home) {
		t.Fatal("lost save failure or changed disk")
	}
}

func TestBriefScriptedPeer(t *testing.T) {
	p := testPaths(t)
	s := testWriter()
	s.clockUpdated = time.Now()
	data, _ := json.Marshal(s.brief())
	for _, reply := range []string{legacyRejection, `{}`, `{"phase":"recording",` + string(data[1:]), strings.Replace(string(data), `"elapsed_seconds":0`, `"elapsed_seconds":null`, 1), strings.Replace(string(data), stopVerb, "unsupported", 1), string(data) + strings.Repeat(" ", controlLimit)} {
		closePeer := controlPeer(t, p, func(c net.Conn) {
			request, _ := io.ReadAll(c)
			if string(request) != "{\"command\":\"brief.v1\"}\n" {
				t.Errorf("unexpected command %q", request)
			}
			_, _ = io.WriteString(c, reply)
		})
		b := readBrief(p, pollDeadline)
		closePeer()
		if b.Phase != "unknown" || b.valid() || (reply == legacyRejection) != (b.Reason == "unsupported_recorder") {
			t.Fatal(b)
		}
	}
	release := make(chan struct{})
	controlPeer(t, p, func(net.Conn) { <-release })
	defer close(release)
	if got := readBrief(p, 50*time.Millisecond); got.Phase != "unreachable" {
		t.Fatal(got)
	}
}

func TestBriefConcurrentStop(t *testing.T) {
	p := testPaths(t)
	s := testWriter()
	s.clockUpdated = time.Now()
	blocked := make(chan struct{})
	release := make(chan struct{})
	controlPeer(t, p, s.handleControl)
	// An unbuffered pipe forces Encode to block until we permit the read.
	server, client := net.Pipe()
	defer client.Close()
	defer server.Close()
	go func() {
		defer close(blocked)
		s.handleControl(&slowBriefConn{Conn: server, Reader: strings.NewReader("{\"command\":\"brief.v1\"}\n"), writing: release})
	}()
	<-release
	results := make(chan briefStatus, 8)
	for range cap(results) {
		go func() { results <- readBrief(p, pollDeadline) }()
	}
	if result := exchangeControl(p.socket, &s.identity, time.Second); result.Result != "accepted" {
		t.Fatal(result)
	}
	for range cap(results) {
		if b := <-results; !b.validLive() {
			t.Fatal(b)
		}
	}
	select {
	case <-blocked:
		t.Fatal("slow reader already released")
	default:
	}
	client.Close()
	<-blocked
}

type slowBriefConn struct {
	net.Conn
	io.Reader
	writing chan struct{}
}

func (c *slowBriefConn) Read(p []byte) (int, error)  { return c.Reader.Read(p) }
func (c *slowBriefConn) Write(p []byte) (int, error) { close(c.writing); return c.Conn.Write(p) }

func TestObserverFreshness(t *testing.T) {
	now := time.Now()
	o := observer{now: func() time.Time { return now }}
	s := testWriter()
	s.clockUpdated = time.Now()
	b := s.brief()
	b.Sample.Elapsed, b.Sample.Age = 11, 3.5
	first, ok := o.poll()
	if !ok {
		t.Fatal("no poll")
	}
	now = now.Add(time.Second)
	if _, ok := o.poll(); ok {
		t.Fatal("overlap")
	}
	o.receive(first, b)
	_, click := o.view()
	if !click.valid() {
		t.Fatal("missing control")
	}
	now = now.Add(500 * time.Millisecond)
	for range 2 {
		if v, c := o.view(); v.Phase != "stale" || c.valid() || v.Sample.Elapsed != 11 {
			t.Fatal(v, c)
		}
		now = now.Add(10 * time.Second)
	}
	if _, ok := o.beginStop(click); ok {
		t.Fatal("stale stop")
	}
	late, _ := o.poll()
	now = now.Add(2 * time.Second)
	o.receive(late, b)
	if v, c := o.view(); v.Phase != "unreachable" || c.valid() {
		t.Fatal(v)
	}
	current, _ := o.poll()
	o.receive(current, b)
	o.receive(late, briefStatus{})
	if _, c := o.view(); !c.valid() {
		t.Fatal("late poll replaced fresh sample")
	}
	if _, ok := o.poll(); ok {
		t.Fatal("unbounded polling")
	}
	for _, event := range []string{"sleep", "wake", "restart"} {
		now = now.Add(time.Second)
		old, _ := o.poll()
		o.reset()
		req, _ := o.poll()
		o.receive(old, b)
		if _, c := o.view(); c.valid() {
			t.Fatal(event)
		}
		o.receive(req, b)
		if _, ok := o.beginStop(click); ok {
			t.Fatal("old click", event)
		}
	}
	now = now.Add(time.Second)
	req, _ := o.poll()
	b.Version++
	o.receive(req, b)
	if v, c := o.view(); v.Phase != "unknown" || c.valid() {
		t.Fatal(v)
	}
}

func TestObserverStopReconciliation(t *testing.T) {
	now := time.Now()
	o := observer{now: func() time.Time { return now }}
	feed := func(b briefStatus) stopSelection {
		t.Helper()
		now = now.Add(time.Second)
		r, ok := o.poll()
		if !ok {
			t.Fatal("no poll")
		}
		o.receive(r, b)
		_, c := o.view()
		return c
	}
	a, b := testWriter(), testWriter()
	b.identity.MeetingID = a.identity.MeetingID
	b.status.MeetingID = a.identity.MeetingID
	a.status.State = "starting"
	click := feed(a.brief())
	target, ok := o.beginStop(click)
	if !ok || target != a.identity {
		t.Fatal(target)
	}
	o.stopResult(click, controlResult{Result: "indeterminate_delivery"})
	a.stopRecording()
	if feed(a.brief()).valid() || o.reconciliation != "stopping" || o.delivery != "indeterminate" {
		t.Fatal(o)
	}
	a.status.State = "failed"
	feed(a.brief())
	if o.reconciliation != "failed" {
		t.Fatal(o)
	}
	feed(observation("idle", "guard_free"))
	b.clockUpdated = time.Now()
	next := feed(b.brief())
	if o.lastFailure.writerIdentity != a.identity || o.pending != a.identity || o.reconciliation != "writer_gone_unconfirmed" || next.writerIdentity != b.identity {
		t.Fatal(o)
	}
	if _, ok := o.beginStop(click); ok {
		t.Fatal("retargeted click")
	}
	if id, ok := o.beginStop(next); !ok || id != b.identity {
		t.Fatal(id)
	}
	o.stopResult(next, controlResult{"accepted", b.identity})
	feed(observation("idle", "guard_free"))
	if o.delivery != "accepted" || o.reconciliation != "writer_gone_unconfirmed" {
		t.Fatal(o)
	}
}

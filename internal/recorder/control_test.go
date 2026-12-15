package recorder

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cwebley/trailmix/internal/meeting"
)

func testWriter() *session {
	id := writerIdentity{meeting.NewID(), "w-" + meeting.NewID()}
	return &session{identity: id, status: status{State: "recording", MeetingID: id.MeetingID}, stop: make(chan struct{}), finished: make(chan struct{})}
}

func controlPeer(t *testing.T, p paths, handle func(net.Conn)) func() {
	t.Helper()
	ln, err := net.Listen("unix", p.socket)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			wg.Add(1)
			go func() { defer wg.Done(); defer c.Close(); handle(c) }()
		}
	}()
	closePeer := sync.OnceFunc(func() { ln.Close(); wg.Wait() })
	t.Cleanup(closePeer)
	return closePeer
}

func TestTargetedNoteFree(t *testing.T) {
	p := testPaths(t)
	t.Setenv("TRAILMIX_TEST_HELPER", "normal")
	done := make(chan error, 1)
	go func() { done <- serve(p, "", "test-mic") }()
	t.Cleanup(func() { _, _ = request(p.socket, "stop") })
	active := awaitStatus(t, p, func(s status) bool { return s.State == "recording" })
	got := exchangeControl(p.socket, nil, controlTimeout)
	if active.Note != nil || got.Result != "identity" || got.MeetingID != active.MeetingID || !got.valid() {
		t.Fatal(got)
	}
	id := got.writerIdentity
	pair := "--meeting " + id.MeetingID + " --instance " + id.Instance
	for _, args := range []string{
		"--json", "--meeting " + id.MeetingID, "--instance " + id.Instance,
		"--meeting bad --instance " + id.Instance, "--meeting " + id.MeetingID + " --instance bad",
		pair + " --instance " + id.Instance, pair + " --meeting " + id.MeetingID,
		pair + " --json --json", pair + " --force",
	} {
		if err := controlCommand(p.socket, strings.Fields(args)); err == nil || !strings.Contains(err.Error(), "usage:") {
			t.Fatal(args, err)
		}
	}
	wrong := writerIdentity{meeting.NewID(), id.Instance}
	if reply := exchangeControl(p.socket, &wrong, controlTimeout); reply.Result != "target_mismatch" {
		t.Fatal(reply)
	}
	if s, err := request(p.socket, "status"); err != nil || s.State != "recording" {
		t.Fatal(s, err)
	}
	if err := controlCommand(p.socket, []string{"--instance", id.Instance, "--meeting", id.MeetingID}); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(6 * time.Second):
		t.Fatal("helper did not finalize")
	}
	data, err := os.ReadFile(p.home + "/last.json")
	if err != nil || strings.Contains(string(data), id.Instance) {
		t.Fatal("instance must not persist", err)
	}
	if reply := exchangeControl(p.socket, &id, controlTimeout); reply.Result != "no_verified_writer" {
		t.Fatal(reply)
	}
}

func TestTargetedReplacement(t *testing.T) {
	p := testPaths(t)
	a := testWriter()
	stopA := controlPeer(t, p, a.handleControl)
	observed := exchangeControl(p.socket, nil, controlTimeout)
	if observed.writerIdentity != a.identity {
		t.Fatal(observed)
	}
	stopA()
	for _, reuse := range []bool{false, true} {
		b := testWriter()
		if reuse {
			b.identity.MeetingID = a.identity.MeetingID
			b.status.MeetingID = a.identity.MeetingID
		}
		stopB := controlPeer(t, p, b.handleControl)
		if got := exchangeControl(p.socket, &observed.writerIdentity, controlTimeout); got.Result != "target_mismatch" {
			t.Fatal(got)
		}
		stopB()
		select {
		case <-b.stop:
			t.Fatal("replacement stopped")
		default:
		}
	}
}

func TestTargetedLegacyAndLostReply(t *testing.T) {
	p := testPaths(t)
	s := testWriter()
	verbs := make(chan string, 4)
	legacy := controlPeer(t, p, func(c net.Conn) {
		var req struct {
			Command string `json:"command"`
		}
		if json.NewDecoder(c).Decode(&req) != nil {
			return
		}
		verbs <- req.Command
		if req.Command == "stop" {
			s.stopRecording()
			<-s.finished
		} else if req.Command != "status" {
			// Frozen Release 1 bytes, independent of future status fields.
			_, _ = fmt.Fprintln(c, `{"live":false,"state":"error","started_at":"0001-01-01T00:00:00Z","elapsed_seconds":0,"error":"unknown recorder command"}`)
			return
		}
		_ = json.NewEncoder(c).Encode(s.snapshot())
	})
	close(s.finished)
	for _, target := range []*writerIdentity{nil, &s.identity} {
		if got := exchangeControl(p.socket, target, controlTimeout); got.Result != "unsupported_recorder" {
			t.Fatal(got)
		}
	}
	legacy()
	if len(verbs) != 2 || <-verbs != probeVerb || <-verbs != stopVerb {
		t.Fatal("unexpected verbs")
	}
	select {
	case <-s.stop:
		t.Fatal("old peer stopped")
	default:
	}
	for _, reply := range []string{"", "hang", strings.Repeat("x", controlLimit+1),
		`{"result":"accepted.v1"}`,
		`{"result":"accepted.v1","meeting_id":"` + meeting.NewID() + `","instance":"` + s.identity.Instance + `"}`,
	} {
		release := make(chan struct{})
		received := make(chan bool, 1)
		stopPeer := controlPeer(t, p, func(c net.Conn) {
			var req map[string]string
			received <- json.NewDecoder(c).Decode(&req) == nil && req["command"] == stopVerb
			if reply == "hang" {
				<-release
				return
			}
			_, _ = io.WriteString(c, reply)
		})
		start := time.Now()
		got := exchangeControl(p.socket, &s.identity, 200*time.Millisecond)
		close(release)
		stopPeer()
		if got.Result != "indeterminate_delivery" || time.Since(start) > 2*time.Second || len(received) != 1 || !<-received {
			t.Fatal(got)
		}
	}
}

func sendFrame(t *testing.T, p paths, line string, disconnect bool) {
	t.Helper()
	c, err := net.DialTimeout("unix", p.socket, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(3 * time.Second))
	_, _ = fmt.Fprintln(c, line)
	if !disconnect {
		_ = c.(*net.UnixConn).CloseWrite()
		_, _ = io.Copy(io.Discard, c)
	}
}

func TestTargetedStrictFrames(t *testing.T) {
	p := testPaths(t)
	s := testWriter()
	stopPeer := controlPeer(t, p, s.handleControl)
	pair := `"meeting_id":"` + s.identity.MeetingID + `","instance":"` + s.identity.Instance + `"`
	prefix := `{"command":"stop-targeted.v1",`
	for _, frame := range []string{
		prefix + pair + `,"other":true}`,
		prefix + pair + `,"version":"2"}`,
		prefix + pair + `,"instance":null}`,
		prefix + pair + `,"command":"stop"}`,
		prefix + pair + `,"\u0063ommand":"stop-targeted.v1"}`,
		prefix + pair + `,"Command":"stop"}`,
		prefix + pair + `} {}`,
		prefix + pair + "}\n{}",
		prefix + pair + strings.Repeat(" ", controlLimit) + `}`,
		prefix + `"meeting_id":"` + s.identity.MeetingID + `"}`,
		`{"command":"stop",` + pair + `}`,
		`{"command":"stop","command":"stop"}`,
	} {
		sendFrame(t, p, frame, false)
	}
	stopPeer()
	select {
	case <-s.stop:
		t.Fatal("malformed command latched")
	default:
	}
}

func TestTargetedDisconnect(t *testing.T) {
	p := testPaths(t)
	s := testWriter()
	stopPeer := controlPeer(t, p, s.handleControl)
	frame := `{"command":"stop-targeted.v1","meeting_id":"` + s.identity.MeetingID + `","instance":"` + s.identity.Instance + `"}`
	sendFrame(t, p, frame, true)
	select {
	case <-s.stop:
	case <-time.After(time.Second):
		t.Fatal("disconnect lost stop")
	}
	stopPeer()
}

func TestTargetedConcurrentLimit(t *testing.T) {
	p := testPaths(t)
	s := testWriter()
	s.status.Directory = p.home
	s.status.State = "starting"
	p.helper = p.home + "/helper"
	const helper = `#!/bin/sh
echo '{"type":"started"}'
/bin/cat >/dev/null
echo EOF >> "$3/shutdowns"
echo '{"type":"stopped"}'
`
	if err := os.WriteFile(p.helper, []byte(helper), 0700); err != nil {
		t.Fatal(err)
	}
	ready := make(chan struct{})
	var started sync.Once
	s.indicator = newIndicator(func(_ context.Context, state status) error {
		if state.State == "recording" {
			started.Do(func() { close(ready) })
		}
		return nil
	})
	done := make(chan error, 1)
	go func() { done <- capture(p, s) }()
	defer func() {
		s.stopRecording()
		if err := <-done; err != nil {
			t.Error(err)
		}
		s.indicator.close()
		if data, err := os.ReadFile(p.home + "/shutdowns"); err != nil || string(data) != "EOF\n" {
			t.Errorf("helper shutdowns: %q %v", data, err)
		}
	}()
	select {
	case <-ready:
	case <-time.After(3 * time.Second):
		t.Fatal("helper not ready")
	}
	controlPeer(t, p, s.handleControl)
	start := make(chan struct{})
	replies := make(chan controlResult, 8)
	for range cap(replies) {
		go func() { <-start; replies <- exchangeControl(p.socket, &s.identity, controlTimeout) }()
	}
	limitDone := make(chan struct{})
	go func() { <-start; s.durationLimit(time.Hour); close(limitDone) }()
	close(start)
	<-limitDone
	for range cap(replies) {
		if got := <-replies; got.Result != "accepted" || got.writerIdentity != s.identity {
			t.Fatal(got)
		}
	}
	select {
	case <-s.stop:
	default:
		t.Fatal("stop not latched")
	}
	select {
	case <-s.finished:
		t.Fatal("false completion")
	default:
	}
}

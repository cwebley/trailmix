package recorder

import (
	"encoding/json"
	"net"
	"os"
	"strings"
	"testing"
	"time"
)

func TestRelease2Replacement(t *testing.T) {
	for _, peer := range []string{"current", "unsupported"} {
		t.Run(peer, func(t *testing.T) {
			p, run := startFixture(t)
			// The final clock sample is emitted only after control closes helper stdin.
			catalogOK(t, os.WriteFile(p.home+"/bin/capture", []byte(`#!/bin/sh
: > "$HOME/recording"
echo '{"type":"started"}'
/bin/cat >/dev/null
echo '{"type":"stopped","elapsed_seconds":17}'
`), 0700))
			persisted := func(id writerIdentity, dir string) {
				t.Helper()
				deadline := time.Now().Add(5 * time.Second)
				for readBrief(p, pollDeadline).Phase != "idle" {
					if time.Now().After(deadline) {
						t.Fatal("writer did not release guard")
					}
					time.Sleep(10 * time.Millisecond)
				}
				for _, path := range []string{p.home + "/last.json", dir + "/session.json"} {
					data, err := os.ReadFile(path)
					catalogOK(t, err)
					var saved status
					catalogOK(t, json.Unmarshal(data, &saved))
					if saved.MeetingID != id.MeetingID || saved.State != "stopped" || saved.Capture.State != "stopped" || saved.ElapsedSeconds != 17 {
						t.Fatal(saved)
					}
				}
			}
			done := make(chan error, 1)
			go func() { _, err := run("start"); done <- err }()
			barrierFile(t, p.home+"/opening")
			now := time.Now()
			m := Menu{live: observer{now: func() time.Time { return now }}}
			poll := func() pollRequest {
				t.Helper()
				now = now.Add(pollInterval)
				r, ok := m.live.poll()
				if !ok {
					t.Fatal("poll refused")
				}
				return r
			}
			first := poll()
			sampleA := readBrief(p, pollDeadline)
			m.live.receive(first, sampleA)
			_, click := m.live.view()
			late := poll()
			stale := readBrief(p, pollDeadline)
			a, ok := m.live.beginStop(click)
			if !ok || a != sampleA.writerIdentity || stale.Phase != "recording" {
				t.Fatal(sampleA, stale)
			}
			dir := awaitStatus(t, p, func(s status) bool { return s.MeetingID == a.MeetingID && s.State == "recording" }).Directory
			// Another client stops A while this observer's request is in transit.
			if got := exchangeControl(p.socket, &a, controlTimeout); got.Result != "accepted" {
				t.Fatal(got)
			}
			persisted(a, dir)
			select {
			case err := <-done:
				t.Fatal("navigation escaped barrier", err)
			default:
			}
			putCatalog(t, p.home+"/release", "")
			if <-done == nil {
				t.Fatal("stale navigation succeeded")
			}
			if out, err := run("record"); err != nil {
				t.Fatal(out, err)
			}
			next := awaitStatus(t, p, func(s status) bool { return s.State == "recording" })
			b := readBrief(p, pollDeadline)
			if b.Phase != "recording" || b.MeetingID == a.MeetingID || b.Instance == a.Instance {
				t.Fatal(b)
			}
			m.Reset()
			current := poll()
			endpoint := p
			want := "target_mismatch"
			if peer == "unsupported" {
				// Route the delayed request and refresh to a legacy peer, never the
				// fixture's cleanup client. Reject any probe-to-plain-stop downgrade.
				endpoint.socket = p.home + "/old.sock"
				want = "unsupported_recorder"
				controlPeer(t, endpoint, func(c net.Conn) {
					var req map[string]string
					if json.NewDecoder(c).Decode(&req) != nil || (req["command"] != stopVerb && req["command"] != "brief.v1") {
						t.Errorf("unexpected command: %v", req)
					}
					_, _ = c.Write([]byte(legacyRejection))
				})
			}
			result := exchangeControl(endpoint.socket, &a, controlTimeout)
			if result.Result != want {
				t.Fatal(result)
			}
			m.live.stopResult(click, result)
			m.live.receive(late, stale)
			m.live.receive(first, sampleA) // same sequence number as the restart poll
			uncertain := func() {
				t.Helper()
				v := m.Tick(false)
				if v.Stop != 0 || v.Label != "unknown" || !strings.Contains(v.Delivery, "indeterminate") {
					t.Fatal(v)
				}
			}
			uncertain()
			if peer == "unsupported" {
				m.live.receive(current, readBrief(endpoint, pollDeadline))
				uncertain()
				current = poll()
			}
			m.live.receive(current, readBrief(p, pollDeadline))
			if _, ok := m.live.beginStop(click); ok {
				t.Fatal("old click accepted")
			}
			v := m.Tick(false)
			target, ok := m.live.beginStop(m.selected)
			if !ok || v.Stop == 0 || target != b.writerIdentity || !strings.HasPrefix(v.Label, "recording ") {
				t.Fatal(target, v)
			}
			if got := exchangeControl(p.socket, &target, controlTimeout); got.Result != "accepted" {
				t.Fatal(got)
			}
			persisted(target, next.Directory)
		})
	}
}

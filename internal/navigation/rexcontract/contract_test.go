package rexcontract

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// All examples target Rex CLI 1.0.1, API revision 31.
// IDs, layouts, clients, process and action payloads are synthetic.
const (
	sid        = "session:01a10cf3-2655-7e48-9b9c-43dd6612bef5"
	wid        = "window:01a10cf3-2655-7e48-9b9c-43dd6612bef6"
	bid        = "block:01a10cf3-2655-7e48-9b9c-43dd6612bef7"
	mac        = "client:01a10cf3-2655-7e48-9b9c-43dd6612bef8"
	phone      = "client:01a10cf3-2655-7e48-9b9c-43dd6612bef9"
	other      = "client:01a10cf3-2655-7e48-9b9c-43dd6612bef0"
	version    = `{"rex_version":"1.0.1","api_revision":31}`
	window     = `{"window_id":"` + wid + `","block_ids":["` + bid + `"]}`
	nextWid    = "window:01a10cf3-2655-7e48-9b9c-43dd6612bef1"
	nextWindow = `{"window_id":"` + nextWid + `","block_ids":["block:01a10cf3-2655-7e48-9b9c-43dd6612bef2"]}`
	created    = `{"session_id":"` + sid + `","initial_windows":[` + window + `]}`
	layout     = `{"session_id":"` + sid + `","active_window_id":"` + wid + `","windows":[` + window + `]}`
	block      = `{"block":{"block_id":"` + bid + `","window_id":"` + wid + `"}}`
	process    = `{"running":true,"pid":42,"program":"nvim"}`
	actions    = `[{"name":"session.select","args":{"properties":{"session_id":{"type":"string"},"window_id":{"type":"string"}}}}]`
	macApp     = `{"id":"` + mac + `","label":"desk","kind":"app","connection_state":"connected"}`
	phoneApp   = `{"id":"` + phone + `","label":"desk","kind":"app","connection_state":"connected"}`
	cli        = `{"id":"` + other + `","kind":"cli"}`
)

// These are facts supplied by the test, NOT Rex fields or available probes.
// A real adapter cannot assume any of them. Mac evidence expires on reconnect.
type proofs struct {
	localRevision31    bool
	ownedSession       bool
	backgroundIsolated bool
	rpcSocketPID       int
	sameLiveInstance   bool
	verifiedLocalMacs  []string
}

func (r *rig) ready(p proofs) bool {
	return p.localRevision31 && r.matches(version, "version", "--json")
}

func (r *rig) editor(p proofs) bool {
	return p.ownedSession && r.matches(layout, "session", "inspect", sid, "--json") &&
		r.matches(block, "block", "inspect", "-s", sid, bid, "--json") &&
		r.matches(process, "block", "call", "-s", sid, "-b", bid, "process") && p.rpcSocketPID == 42 && p.sameLiveInstance
}

func (r *rig) request(p proofs) bool {
	if !r.ready(p) {
		return false
	}
	body, ok := r.call("client", "ls", "--json")
	var clients []json.RawMessage
	if !ok || json.Unmarshal([]byte(body), &clients) != nil || len(p.verifiedLocalMacs) != 1 || p.verifiedLocalMacs[0] != mac {
		return false
	}
	seen := map[string]bool{}
	for _, c := range clients {
		row := string(c)
		if seen[row] || (row != macApp && row != phoneApp && row != cli) {
			return false
		}
		seen[row] = true
	}
	if !seen[macApp] || !r.matches(actions, "-C", mac, "actions", "--json") || !r.editor(p) {
		return false
	}
	// Only a request. No simulated acknowledgement or OS focus.
	return r.matches("null", "-C", mac, "do", "session.select", "session_id="+sid, "window_id="+wid, "--json")
}

func baseline() proofs {
	return proofs{localRevision31: true, ownedSession: true, rpcSocketPID: 42, sameLiveInstance: true, verifiedLocalMacs: []string{mac}}
}
func probe() step { return expect(version, "version", "--json") }
func list(rows ...string) step {
	return expect("["+strings.Join(rows, ",")+"]", "client", "ls", "--json")
}
func selection() []step {
	return []step{probe(), list(cli, macApp, phoneApp), expect(actions, "-C", mac, "actions", "--json"),
		expect(layout, "session", "inspect", sid, "--json"), expect(block, "block", "inspect", "-s", sid, bid, "--json"),
		expect(process, "block", "call", "-s", sid, "-b", bid, "process"),
		expect("null", "-C", mac, "do", "session.select", "session_id="+sid, "window_id="+wid, "--json")}
}

func TestPhoneLastAndDuplicateLabels(t *testing.T) {
	if !script(t, selection()...).request(baseline()) {
		t.Fatal("expected Mac request")
	}
}

func TestNoEligibleTarget(t *testing.T) {
	second := strings.Replace(macApp, mac, other, 1)
	for _, tc := range []struct {
		name     string
		clients  step
		verified []string
	}{
		{"absent", list(), nil}, {"CLI only", list(cli), nil}, {"phone only", list(phoneApp), nil},
		{"two Macs", list(macApp, second), []string{mac, other}},
		{"unverified app", list(macApp), nil}, {"stale ID", list(second), []string{mac}},
		{"lost", list(strings.Replace(macApp, "connected", "lost", 1)), []string{mac}},
		{"duplicate ID", list(macApp, macApp), []string{mac}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := baseline()
			p.verifiedLocalMacs = tc.verified
			if script(t, probe(), tc.clients).request(p) {
				t.Fatal("requested selection")
			}
		})
	}
}

func TestStopAtFailedProof(t *testing.T) {
	for _, tc := range []struct {
		name   string
		at     int
		result reply
	}{
		{"unknown version", 0, reply{Body: strings.Replace(version, "1.0.1", "2.0.0", 1)}},
		{"unknown API", 0, reply{Body: strings.Replace(version, "31", "32", 1)}},
		{"malformed", 1, reply{Body: "["}}, {"oversize", 1, reply{Body: strings.Repeat(" ", limit) + "[" + macApp + "]"}},
		{"lost connection", 1, reply{Exit: 4}}, {"silent success", 2, reply{}},
		{"no window argument", 2, reply{Body: strings.Replace(actions, "window_id", "index", 1)}},
		{"wrong session", 3, reply{Body: strings.Replace(layout, sid, "daily", 1)}},
		{"moved block", 4, reply{Body: strings.Replace(block, wid, nextWid, 1)}},
		{"restored shell", 5, reply{Body: strings.Replace(process, "nvim", "zsh", 1)}},
		{"expired", 5, reply{Body: process, Elapsed: time.Second}},
		{"control denied", 6, reply{Exit: 1}}, {"silent action", 6, reply{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			steps := selection()[:tc.at+1]
			steps[tc.at].reply = tc.result
			if script(t, steps...).request(baseline()) {
				t.Fatal("accepted failed proof")
			}
		})
	}
}

func TestTotalDeadline(t *testing.T) {
	for _, tc := range []struct {
		name             string
		calls            int
		cost, last, want time.Duration
	}{
		{"exact deadline", 5, 750 * time.Millisecond, time.Second, 4 * time.Second},
		{"insufficient time to dispatch", 6, 600 * time.Millisecond, 900 * time.Millisecond, 3900 * time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			steps := selection()[:tc.calls]
			for i := range steps {
				steps[i].reply.Elapsed = tc.cost
			}
			steps[len(steps)-1].reply.Elapsed = tc.last
			r := script(t, steps...)
			want := tc.want
			if r.request(baseline()) || r.elapsed != want {
				t.Fatalf("deadline: elapsed %s, want %s", r.elapsed, want)
			}
		})
	}
}

func TestPrivateProofRequired(t *testing.T) {
	if script(t).request(proofs{}) {
		t.Fatal("unknown server")
	}
	p := baseline()
	p.ownedSession = false
	if script(t, selection()[:3]...).request(p) {
		t.Fatal("unowned session")
	}
	p = baseline()
	p.sameLiveInstance = false
	if script(t, selection()[:6]...).request(p) {
		t.Fatal("recycled PID")
	}
	p = baseline()
	p.rpcSocketPID = 43
	if script(t, selection()[:6]...).request(p) {
		t.Fatal("different socket owner")
	}
}

const note = "/notes/a b;$(false).md"

func (r *rig) create(p proofs, first bool) bool {
	if !r.ready(p) {
		return false
	}
	args := []string{"new", "daily"}
	want := created
	if !first {
		if !p.ownedSession || !r.matches(layout, "session", "inspect", sid, "--json") || !p.backgroundIsolated {
			return false
		}
		args = []string{"window", "new", "-s", sid, "--focus=false"}
		want = nextWindow
	}
	return r.matches(want, append(args, "--shell=none", "-c", "/notes", "--json", "--", "/bin/nvim", "--listen", "/private/test.sock", "--", note)...)
}

func TestDirectCreation(t *testing.T) {
	first := expect(created, "new", "daily", "--shell=none", "-c", "/notes", "--json", "--", "/bin/nvim", "--listen", "/private/test.sock", "--", note)
	if !script(t, probe(), first).create(baseline(), true) {
		t.Fatal("initial IDs")
	}
	inspect := expect(layout, "session", "inspect", sid, "--json")
	later := expect(nextWindow, "window", "new", "-s", sid, "--focus=false", "--shell=none", "-c", "/notes", "--json", "--", "/bin/nvim", "--listen", "/private/test.sock", "--", note)
	if script(t, probe(), inspect).create(baseline(), false) {
		t.Fatal("active window alone does not prevent a focus race")
	}
	isolated := baseline()
	isolated.backgroundIsolated = true
	if !script(t, probe(), inspect, later).create(isolated, false) {
		t.Fatal("window IDs")
	}
	later.reply.Body = window
	if script(t, probe(), inspect, later).create(isolated, false) {
		t.Fatal("reused IDs")
	}
	inspect.reply.Body = strings.Replace(layout, wid, "", 1)
	if script(t, probe(), inspect).create(isolated, false) {
		t.Fatal("no active window")
	}
	p := isolated
	p.ownedSession = false
	if script(t, probe()).create(p, false) {
		t.Fatal("unowned daily session")
	}
	first.reply.LoseAfterCreate = true
	r := script(t, probe(), first)
	if r.create(baseline(), true) || r.elapsed != time.Second {
		t.Fatal("lost reply should leave intent pending")
	}
	data, err := os.ReadFile(r.dir + "/created")
	if err != nil || string(data) != created {
		t.Fatal("expected committed effect before timeout")
	}
}

func TestRenameSyntaxOnly(t *testing.T) {
	// A transport sample, never a conditional restore. No compare-and-set.
	r := script(t, expect("", "window", "rename", "-s", sid, wid, "REC"))
	if body, ok := r.call("window", "rename", "-s", sid, wid, "REC"); !ok || body != "" {
		t.Fatal("silent rename")
	}
}

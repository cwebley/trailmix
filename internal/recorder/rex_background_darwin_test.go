package recorder

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestNativeRexForeground(t *testing.T) {
	f := newRexLab(t)
	f.x.firstBackground, f.x.laterBackground = true, true
	f.connect()
	other := f.note("2022-01-01")
	catalogOK(t, f.open(other, true))
	r := f.record(other)
	f.view = r.Owner.Window
	f.lua(r, `_G.buf=a.nvim_get_current_buf();a.nvim_buf_set_lines(buf,1,2,false,{"typing"})`)
	browser := rexForeground{Local: true, OtherInstance: "browser-1"}
	rex := rexForeground{Local: true, Rex: true, OtherInstance: "rex"}
	for _, tc := range []struct {
		name           string
		initial, final rexForeground
		want           int
	}{
		{"Rex", rex, rex, 0}, {"picker preactivation Rex", rex, browser, 0}, {"unavailable", rexForeground{}, browser, 0},
		{"remote", rexForeground{OtherInstance: "browser-1"}, browser, 0},
		{"launcher", rexForeground{Local: true, Transient: true, OtherInstance: "launcher"}, browser, 0},
		{"ambiguous", rexForeground{Local: true, Ambiguous: true, OtherInstance: "browser-1"}, browser, 0},
		{"changed", browser, rex, 0}, {"new instance", browser, rexForeground{Local: true, OtherInstance: "browser-2"}, 0},
		{"background", browser, browser, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n := f.note(other.Date)
			calls := 0
			s := simulatedSelection(nil, rexOwner{})
			s.invocation = tc.initial
			s.foreground = func(context.Context) func() rexForeground { return func() rexForeground { return tc.final } }
			s.send = func(ctx context.Context, c, s, w string) error {
				calls++
				o := f.record(n).Owner
				if c != simulatedMac || s != o.Session || w != o.Window || w == r.Owner.Window {
					t.Fatal("wrong destination")
				}
				// Client selection need not match server focus. A switch back to
				// Rex after dispatch is too late to recall or repeat the request.
				f.view = w
				tc.final = rex
				return nil
			}
			f.x.run = func(cmd *exec.Cmd) error {
				if cmd.Args[5] == "window" {
					f.lua(r, `assert(a.nvim_get_current_buf()==buf and vim.bo.modified);a.nvim_buf_set_text(buf,1,0,1,0,{"x"})`)
				}
				return f.call(cmd)
			}
			f.connect()
			f.p.workspaceAdapter.selection = s
			catalogOK(t, f.open(n, false))
			o := f.record(n).Owner
			if calls != tc.want || f.active[o.Session] != r.Owner.Window || tc.want == 0 && f.view != r.Owner.Window || tc.want == 1 && f.view != o.Window {
				t.Fatal("unexpected focus", calls)
			}
			f.lua(r, `assert(a.nvim_get_current_buf()==buf and vim.bo.modified and a.nvim_buf_get_lines(buf,1,2,false)[1]:match("^x+typing$"))`)
			f.view = r.Owner.Window
		})
	}
}

func TestNativeRexChangedListener(t *testing.T) {
	f := newRexLab(t)
	n := f.note("2024-01-01")
	adapter := f.p.workspaceAdapter
	prepare := adapter.prepare
	adapter.prepare = func(a rexAttempt, explicit bool, current, writer func() bool) (func(rexAttempt) error, error) {
		checks := 0
		return prepare(a, explicit, func() bool {
			checks++
			if checks == 3 {
				catalogOK(t, os.Rename(f.x.endpoint, f.x.endpoint+".old"))
				l, err := net.Listen("unix", f.x.endpoint)
				catalogOK(t, err)
				t.Cleanup(func() { l.Close() })
			}
			return current()
		}, writer)
	}
	if err := f.open(n, true); !errors.Is(err, errRexNotSent) || f.created != 0 || f.record(n).State != "closed" {
		t.Fatal(err)
	}
}

func TestNativeRexSlowAuthorization(t *testing.T) {
	f := newRexLab(t)
	n := f.note("2024-01-01")
	f.p.workspaceAdapter.writer = func() bool {
		time.Sleep(1900 * time.Millisecond)
		return true
	}
	f.x.run = func(cmd *exec.Cmd) error {
		if cmd.Args[5] == "new" {
			time.Sleep(200 * time.Millisecond)
		}
		return f.call(cmd)
	}
	f.p.workspaceAdapter.prepare = f.x.prepare
	// Exercise the native adapter directly so the route cannot replace the
	// simulated writer check with a historical no-op.
	b := binding(f.p.home, n)
	b.Endpoint = f.x.endpoint
	err := f.p.workspaceAdapter.run(context.Background(), f.p, b, true)
	r := f.record(n)
	if err == nil && r.State == "verified" && f.created == 1 {
		return
	}
	if !errors.Is(err, errRexNotSent) || r.State != "closed" || f.created != 0 {
		t.Fatal(err, r.State, f.created)
	}
}

func TestNativeRexFinalPin(t *testing.T) {
	for _, stop := range []bool{false, true} {
		t.Run(map[bool]string{false: "pin failed", true: "writer stopped"}[stop], func(t *testing.T) {
			f := newRexLab(t)
			f.x.firstBackground = true
			n := f.note("2024-01-01")
			s := testWriter()
			s.identity.MeetingID, s.status.MeetingID, s.status.Note = n.ID, n.ID, &n
			controlPeer(t, f.p, s.handleControl)
			statuses, pins := 0, 0
			f.x.run = func(cmd *exec.Cmd) error {
				if cmd.Args[5] == "server" {
					statuses++
				}
				return f.call(cmd)
			}
			f.x.localRevision31 = func() bool {
				if statuses == 2 {
					pins++ // post-status, pre-setup, pre-run
					if pins == 3 {
						if !stop {
							return false
						}
						if got := exchangeControl(f.p.socket, &s.identity, controlTimeout); got.Result != "accepted" {
							t.Fatal(got)
						}
					}
				}
				return true
			}
			f.connect()
			err := recordWorkspace(f.p, s)
			if err == nil || pins != 3 || f.created != 0 || f.record(n).State != "closed" {
				t.Fatal(err, pins, f.created)
			}
			catalogOK(t, f.open(n, true))
			if f.created != 1 {
				t.Fatal("manual recovery failed")
			}
		})
	}
}

func TestNativeRexDivergentTransport(t *testing.T) {
	f := newRexLab(t)
	s := simulatedSelection(nil, rexOwner{})
	s.instance = "different"
	list := s.clients
	s.clients = func(ctx context.Context) rexClients { v := list(ctx); v.Instance = s.instance; return v }
	s.send = func(context.Context, string, string, string) error { t.Fatal("wrong server"); return nil }
	f.p.workspaceAdapter.selection = s
	catalogOK(t, f.open(f.note("2024-01-01"), true))
}

func TestNativeRexLateConflict(t *testing.T) {
	for _, fault := range []string{"peer", "active"} {
		t.Run(fault, func(t *testing.T) {
			f := newRexLab(t)
			a, b := f.note("2024-01-01"), f.note("2024-01-01")
			catalogOK(t, f.open(a, true))
			r := f.record(a)
			f.x.laterBackground = true
			calls := 0
			f.x.run = func(cmd *exec.Cmd) error {
				if cmd.Args[len(cmd.Args)-1] == "process" {
					calls++
					if calls == 3 && fault == "peer" {
						f.lua(r, `_G.target=vim.fn.bufadd("`+b.Path+`");vim.fn.bufload(target);a.nvim_buf_set_lines(target,1,2,false,{"dirty"})`)
					}
				}
				return f.call(cmd)
			}
			f.connect()
			prepare := f.p.workspaceAdapter.prepare
			f.p.workspaceAdapter.prepare = func(a rexAttempt, explicit bool, current, writer func() bool) (func(rexAttempt) error, error) {
				checks := 0
				return prepare(a, explicit, func() bool {
					checks++
					if checks == 3 && fault == "active" {
						f.active[r.Owner.Session] = ""
					}
					return current()
				}, writer)
			}
			if err := f.open(b, false); !errors.Is(err, errRexNotSent) || f.created != 1 || f.record(b).State != "closed" || calls != 3 {
				t.Fatal(err, calls)
			}
			if fault == "peer" {
				f.lua(r, `assert(vim.bo[target].modified and a.nvim_buf_get_lines(target,1,2,false)[1]=="dirty")`)
			}
		})
	}
}

func TestNativeRexActiveLostBeforeLaunch(t *testing.T) {
	for _, survivor := range []string{"", labID("window", 99), "block", "process"} {
		t.Run("survivor-"+survivor, func(t *testing.T) {
			f := newRexLab(t)
			a, b := f.note("2024-01-01"), f.note("2024-01-01")
			catalogOK(t, f.open(a, true))
			session := f.record(a).Owner.Session
			f.x.laterBackground = true
			checks := 0
			f.x.run = func(cmd *exec.Cmd) error {
				if cmd.Args[5] == "session" {
					checks++
					if checks == 3 && survivor != "process" {
						if survivor == "block" {
							f.fault = "recycled block"
							return f.call(cmd)
						}
						f.active[session] = survivor
						if survivor != "" {
							return json.NewEncoder(cmd.Stdout).Encode(map[string]any{"session_id": session, "active_window_id": survivor, "windows": []rexWindow{{Window: survivor}}})
						}
					}
				}
				if checks == 3 && survivor == "process" && cmd.Args[len(cmd.Args)-1] == "process" {
					f.active[session] = ""
				}
				return f.call(cmd)
			}
			f.connect()
			if err := f.open(b, false); !errors.Is(err, errRexNotSent) || f.created != 1 || f.record(b).State != "closed" {
				t.Fatal(err, checks)
			}
		})
	}
}

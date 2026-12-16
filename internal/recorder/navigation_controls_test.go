package recorder

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/cwebley/trailmix/internal/navigation"
)

func TestNavigationControlsValidation(t *testing.T) {
	p, run := startFixture(t)
	before := catalogTree(t, p.home)
	for _, args := range [][]string{
		{"start", "--open"}, {"start", "--no-open", "--meeting", catalogID},
		{"start", "--open", "--no-open"}, {"start", "--open", "--open"},
		{"start", "--no-open=false"},
	} {
		out, err := run(args...)
		if err == nil || before != catalogTree(t, p.home) || args[1] == "--open" && len(args) == 2 && !strings.Contains(out, "requires Rex") {
			t.Fatal(args, out, err)
		}
	}
}

func TestStartOverrideCLI(t *testing.T) {
	for _, flag := range []string{"--open", "--no-open"} {
		for _, prepared := range []bool{false, true} {
			t.Run(flag+map[bool]string{true: "-prepared"}[prepared], func(t *testing.T) {
				p, run := startFixture(t)
				catalogOK(t, os.Remove(p.home+"/bin/tmux"))
				for _, pair := range [][2]string{{"workspace.rex_socket", p.home + "/absent.sock"}, {"workspace.backend", "rex"}} {
					if out, err := run("config", "set", pair[0], pair[1]); err != nil {
						t.Fatal(out, err)
					}
				}
				args := []string{"start", flag}
				if prepared {
					_, q := preparationFixture(t)
					q.cfg.NotesRoot = p.home + "/notes"
					prep, err := q.apply(p.home)
					catalogOK(t, err)
					args = append(args, "--meeting", prep.ID)
				}
				out, err := run(args...)
				id := exchangeControl(p.socket, nil, controlTimeout).writerIdentity
				if err == nil || !strings.Contains(out, "capture remains recording") || !id.valid() || !strings.Contains(out, id.MeetingID) || prepared && id.MeetingID != catalogID {
					t.Fatal(out, err)
				}
				if out, err := run(args...); err == nil || !strings.Contains(out, "recording is active") {
					t.Fatal(out, err)
				}
				if got := exchangeControl(p.socket, &id, controlTimeout); got.Result != "accepted" {
					t.Fatal(got)
				}
			})
		}
	}
}

func TestStartOverrideForeignOwner(t *testing.T) {
	p, f, s := routedFixture(t)
	controlPeer(t, p, s.handleControl)
	p.tab = tabOpen
	p.workspaceAdapter.tmuxOwner = func(navigation.Target) (func() error, error) {
		return func() error { t.Fatal("activated tmux"); return nil }, nil
	}
	if err := recordWorkspace(p, s); err == nil || !strings.Contains(err.Error(), "existing tmux editor") || f.launches != 0 || f.selections != 0 {
		t.Fatal(err)
	}
}

func TestOverrideBusyAndManual(t *testing.T) {
	for _, tc := range []struct {
		intent tabIntent
		notice string
	}{{tabOpen, "tab selection unavailable"}, {tabPreserve, "tab selection skipped"}} {
		p, f, s := routedFixture(t)
		p.tab = tc.intent
		controlPeer(t, p, s.handleControl)
		p.workspaceAdapter.selection = nil
		guard, err := navigationLock(p, false)
		catalogOK(t, err)
		defer guard.Close()
		for _, reservation := range []string{"", digestText([]byte("prepared"))} {
			p.reservation = reservation
			err := recordWorkspace(p, s)
			if err == nil || !strings.Contains(err.Error(), "capture remains recording; navigation failed: meeting navigation busy") || strings.Contains(err.Error(), "trailmix start") || f.launches != 0 || f.selections != 0 {
				t.Fatal(err)
			}
		}
		guard.Close()
		file, err := os.CreateTemp(t.TempDir(), "directions")
		catalogOK(t, err)
		func() {
			old := os.Stderr
			os.Stderr = file
			defer func() { os.Stderr = old; file.Close() }()
			catalogOK(t, recordWorkspace(p, s))
		}()
		if got := string(rexBytes(t, file.Name())); !strings.Contains(got, tc.notice) || !strings.Contains(got, f.owner.Window) || f.launches != 1 || f.selections != 0 {
			t.Fatal(got)
		}
	}
}

func TestOverrideReplacementBeforeLaunch(t *testing.T) {
	for _, intent := range []tabIntent{tabOpen, tabPreserve} {
		p, f, s := routedFixture(t)
		p.tab = intent
		closePeer := controlPeer(t, p, s.handleControl)
		p.workspaceAdapter.inspect = func(r rexRecord) (rexEvidence, error) {
			if got := exchangeControl(p.socket, &s.identity, controlTimeout); got.Result != "accepted" {
				t.Fatal(got)
			}
			closePeer()
			next := testWriter()
			next.status = s.status
			next.identity.MeetingID = f.ID
			controlPeer(t, p, next.handleControl)
			return f.inspect(r)
		}
		if err := recordWorkspace(p, s); !errors.Is(err, stateChanged) || f.launches != 0 || f.selections != 0 || strings.Contains(err.Error(), "capture remains") {
			t.Fatal(err)
		}
	}
}

func TestOverrideStopAndReplacement(t *testing.T) {
	p, f, s := routedFixture(t)
	closePeer := controlPeer(t, p, s.handleControl)
	p.tab = tabOpen
	selector := p.workspaceAdapter.selection
	schema := selector.schema
	selector.schema = func(ctx context.Context, id string) map[string]string {
		// Replace the writer while capability discovery is in progress.
		if got := exchangeControl(p.socket, &s.identity, controlTimeout); got.Result != "accepted" {
			t.Fatal(got)
		}
		closePeer()
		next := testWriter()
		next.status = s.status
		next.identity.MeetingID = f.ID
		controlPeer(t, p, next.handleControl)
		return schema(ctx, id)
	}
	if err := recordWorkspace(p, s); !errors.Is(err, stateChanged) || f.selections != 0 || f.launches != 1 || strings.Contains(err.Error(), "capture remains") {
		t.Fatal(err)
	}
}

func TestStartTabIntent(t *testing.T) {
	p, f, s := routedFixture(t)
	controlPeer(t, p, s.handleControl)
	a := p.workspaceAdapter
	a.showNote = func(rexRecord, func() bool) error { t.Fatal("switched dirty buffer"); return nil }
	p.tab = tabOpen
	catalogOK(t, recordWorkspace(p, s))
	a.selection.invocation = rexForeground{OtherInstance: "browser", Local: true}
	a.selection.foreground = func(context.Context) func() rexForeground { t.Fatal("checked foreground"); return nil }
	a.selection.clients = func(context.Context) rexClients { t.Fatal("discovered clients"); return rexClients{} }
	p.tab = tabPreserve
	catalogOK(t, recordWorkspace(p, s))
	if f.launches != 1 || f.selections != 1 {
		t.Fatal(f.launches, f.selections)
	}
}

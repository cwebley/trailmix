package recorder

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cwebley/trailmix/internal/navigation"
)

func routedFixture(t *testing.T) (paths, *rexFixture, *session) {
	t.Helper()
	p := testPaths(t)
	f := newRexFixture(t)
	p.home, p.meetingID = f.Home, f.ID
	a := &rexAdapter{preferred: true, endpoint: f.Endpoint, rexOpen: f.rexOpen, tmuxOwner: func(navigation.Target) (func() error, error) { return nil, nil }}
	a.showNote = func(r rexRecord, _ func() bool) error {
		if r.Owner != f.owner || r.Path != f.Path {
			t.Error("wrong buffer")
		}
		return nil
	}
	p.workspaceAdapter = a
	n, err := readMeeting(p, f.ID)
	catalogOK(t, err)
	n.Session = "trailmix-" + n.Date
	catalogOK(t, saveMeeting(p, n))
	s := testWriter()
	s.identity.MeetingID, s.status.MeetingID, s.status.Note = f.ID, f.ID, &n
	return p, f, s
}

// Exercise the post-launch route with a synthetic active writer. Calling
// workspace(start) here instead exercises only the repeated-start path.
func recordWorkspace(p paths, s *session) error {
	n := *s.status.Note
	plan, err := planWorkspace(p)
	if err == nil {
		err = plan.navigate(p, n, false, false, &s.identity)
	}
	if err != nil {
		return navigationError(p, n, &s.identity, err)
	}
	return nil
}

func TestRexStopDuringFinalValidation(t *testing.T) {
	p, f, s := routedFixture(t)
	controlPeer(t, p, s.handleControl)
	guard, err := navigationLock(p, false)
	catalogOK(t, err)
	defer guard.Close()
	op := p.workspaceAdapter.rexOpen
	op.prepare = func(a rexAttempt, _ bool, current, _ func() bool) (func(rexAttempt) error, error) {
		return func(a rexAttempt) error {
			if !current() {
				return errRexNotSent
			}
			return f.dispatch(a)
		}, nil
	}
	checks := 0
	current := rexCurrent(p, &s.identity, func() bool {
		checks++
		if checks == 3 {
			if got := exchangeControl(p.socket, &s.identity, controlTimeout); got.Result != "accepted" {
				t.Fatal(got)
			}
		}
		return validateNote(*s.status.Note) == nil
	})
	err = op.locked(context.Background(), p, f.rexBinding, false, guard, current)
	if !errors.Is(err, stateChanged) || f.launches != 0 || f.selections != 0 || f.record(t).State != "closed" {
		t.Fatal(err)
	}
}

func TestRepeatRexSkipsBusyGuard(t *testing.T) {
	p, f, s := routedFixture(t)
	controlPeer(t, p, s.handleControl)
	guard, err := navigationLock(p, false)
	catalogOK(t, err)
	defer guard.Close()
	catalogOK(t, os.WriteFile(f.file, []byte("broken"), 0600))
	p.workspaceAdapter.inspect = func(rexRecord) (rexEvidence, error) { t.Fatal("inspected"); return rexEvidence{}, nil }
	start := time.Now()
	catalogOK(t, workspace(p, "start"))
	if time.Since(start) > time.Second || f.launches != 0 || f.selections != 0 {
		t.Fatal("repeated start waited for navigation")
	}
}

func TestRouteActiveAndExplicit(t *testing.T) {
	p, f, s := routedFixture(t)
	controlPeer(t, p, s.handleControl)
	shown := 0
	a := p.workspaceAdapter
	a.showNote = func(rexRecord, func() bool) error { shown++; return nil }
	catalogOK(t, workspace(p, "start"))
	if f.launches != 0 {
		t.Fatal("repeat start created a tab")
	}
	catalogOK(t, recordWorkspace(p, s))
	catalogOK(t, workspace(p, "start"))
	a.inspect = func(rexRecord) (rexEvidence, error) {
		t.Fatal("status-only start inspected workspace")
		return rexEvidence{}, nil
	}
	catalogOK(t, startPrepared(p, startConsent{}))
	if err := quick(p, startConsent{}); err == nil {
		t.Fatal("quick ignored active writer")
	}
	if f.launches != 1 || f.selections != 0 || shown != 0 {
		t.Fatal("background changed the active view")
	}
	a.inspect = f.inspect
	a.preferred = false
	a.tmuxOwner = func(navigation.Target) (func() error, error) {
		t.Fatal("selected preference over owner")
		return nil, nil
	}
	catalogOK(t, openHistorical(p, f.ID))
	if f.launches != 1 || f.selections != 1 || shown != 1 {
		t.Fatal("explicit Open did not reuse")
	}
	a.selection.send = func(context.Context, string, string, string) error { return errors.New("app closed") }
	if err := workspace(p, "open"); err == nil || !strings.Contains(err.Error(), "editor ready; tab selection failed") || strings.Contains(err.Error(), "restore access to the original Rex server") || strings.Contains(err.Error(), "tmux attach") {
		t.Fatal(err)
	}
	a.endpoint = ""
	if err := workspace(p, "open"); err == nil || !strings.Contains(err.Error(), "original Rex") || f.launches != 1 {
		t.Fatal(err)
	}
	p.workspaceAdapter = nil
	if err := openHistorical(p, f.ID); err == nil || !strings.Contains(err.Error(), "original Rex") {
		t.Fatal(err)
	}
}

func TestRexOpenDirections(t *testing.T) {
	p, f, s := routedFixture(t)
	controlPeer(t, p, s.handleControl)
	a := p.workspaceAdapter
	selection := a.selection
	a.selection = nil

	diagnostic := func(run func() error) string {
		t.Helper()
		file, err := os.CreateTemp(t.TempDir(), "diagnostic")
		catalogOK(t, err)
		old := os.Stderr
		os.Stderr = file
		defer func() { os.Stderr = old; file.Close() }()
		catalogOK(t, run())
		data, err := os.ReadFile(file.Name())
		catalogOK(t, err)
		return string(data)
	}
	if got := diagnostic(func() error { return recordWorkspace(p, s) }); !strings.Contains(got, "tab selection unavailable") || !strings.Contains(got, f.owner.Window) {
		t.Fatal(got)
	}
	if got := diagnostic(func() error { return workspace(p, "start") }); strings.Contains(got, "editor ready") {
		t.Fatal(got)
	}
	active := func() error { return workspace(p, "open") }
	saved := func() error { return openHistorical(p, f.ID) }
	check := func(got, action string) {
		t.Helper()
		for _, want := range []string{"editor ready", action, f.owner.Session, f.owner.Window, f.Path, "manually"} {
			if !strings.Contains(got, want) {
				t.Fatalf("missing %q in %q", want, got)
			}
		}
		if strings.Contains(got, "retry") || strings.Contains(got, "PRIVATE") {
			t.Fatal(got)
		}
	}
	check(diagnostic(saved), "selection unavailable")
	if f.selections != 0 {
		t.Fatal("unexpected selection")
	}
	a.selection = selection
	check(diagnostic(active), "requested, visibility unconfirmed")
	send := selection.send
	a.selection.send = func(ctx context.Context, c, s, w string) error {
		catalogOK(t, send(ctx, c, s, w))
		return errors.Join(context.DeadlineExceeded, errors.New("PRIVATE"))
	}
	for _, open := range []func() error{saved, active} {
		err := open()
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
		check(err.Error(), "may arrive late")
	}
	if f.launches != 1 || f.selections != 3 || f.record(t).State != "verified" {
		t.Fatal("unexpected dispatch or lost owner")
	}
}

func TestRoutePreferredUnavailableAndSwitch(t *testing.T) {
	p, f, s := routedFixture(t)
	controlPeer(t, p, s.handleControl)
	a := p.workspaceAdapter
	a.endpoint = ""
	if _, err := workspacePreflight(p, nil); err != nil {
		t.Fatal(err)
	}
	selected := 0
	a.tmuxOwner = func(navigation.Target) (func() error, error) { return func() error { selected++; return nil }, nil }
	catalogOK(t, workspace(p, "start"))
	if selected != 0 {
		t.Fatal("client action during Record")
	}
	catalogOK(t, workspace(p, "open"))
	if selected != 1 {
		t.Fatal("missing preferred tools blocked bound owner")
	}
	a.endpoint = f.Endpoint
	a.tmuxOwner = func(navigation.Target) (func() error, error) { return nil, errors.New("dirty peer") }
	if err := workspace(p, "open"); err == nil || f.launches != 0 {
		t.Fatal(err)
	}
	a.tmuxOwner = func(navigation.Target) (func() error, error) { return nil, nil }
	a.inspect = func(rexRecord) (rexEvidence, error) { return rexEvidence{}, errors.New("server absent") }
	if err := recordWorkspace(p, s); err == nil || !strings.Contains(err.Error(), "capture remains recording") || !strings.Contains(err.Error(), f.Path) || !strings.Contains(err.Error(), "open --meeting "+f.ID) || f.launches != 0 {
		t.Fatal(err)
	}
	a.inspect = f.inspect
	catalogOK(t, workspace(p, "open"))
	if f.launches != 1 || f.selections != 1 {
		t.Fatal("did not open after closure")
	}
}

func TestRouteChangedAfterSelection(t *testing.T) {
	p, f, s := routedFixture(t)
	controlPeer(t, p, s.handleControl)
	catalogOK(t, workspace(p, "open"))
	err := navigationError(p, *s.status.Note, nil, rexChanged(&f.owner))
	if f.selections != 1 || !errors.Is(err, stateChanged) || !strings.Contains(err.Error(), "may arrive late") || strings.Contains(err.Error(), "retry") {
		t.Fatal(err)
	}
}

func TestRouteClosedEndpoint(t *testing.T) {
	p, f, _ := routedFixture(t)
	catalogOK(t, f.open(false))
	a := p.workspaceAdapter
	a.inspect = func(r rexRecord) (rexEvidence, error) {
		return rexEvidence{Attempt: r.rexAttempt, PeersChecked: true, Closed: true, NoDelayedLaunch: true}, nil
	}
	if err := openHistorical(p, f.ID); err == nil || !strings.Contains(err.Error(), "confirmed closed") || strings.Contains(err.Error(), "restore access") {
		t.Fatal(err)
	}
	a.endpoint = f.Endpoint + ".new"
	a.inspect = f.inspect
	a.dispatch = func(x rexAttempt) error {
		if x.Endpoint != a.endpoint || f.record(t).rexAttempt != x {
			t.Error("wrong endpoint or unreserved attempt")
		}
		f.launches++
		f.launched = x
		return nil
	}
	catalogOK(t, openHistorical(p, f.ID))
	if f.launches != 2 || f.selections != 1 || f.record(t).Endpoint != a.endpoint {
		t.Fatal("failed to replace closed endpoint once")
	}
}

func TestRouteTargetedStop(t *testing.T) {
	for _, stage := range []string{"lookup", "inspect", "reserved", "launched", "shown", "dispatch", "show", "select", "replacement", "discovery", "reconnect", "foreground"} {
		t.Run(stage, func(t *testing.T) {
			p, f, s := routedFixture(t)
			closePeer := controlPeer(t, p, s.handleControl)
			a := p.workspaceAdapter
			entered, release := make(chan struct{}), make(chan struct{})
			hold := func() { close(entered); <-release }
			switch stage {
			case "lookup":
				a.tmuxOwner = func(navigation.Target) (func() error, error) { hold(); return nil, nil }
			case "inspect", "replacement":
				a.inspect = func(r rexRecord) (rexEvidence, error) { hold(); return f.inspect(r) }
			case "reserved", "launched", "shown":
				calls := 0
				a.inspect = func(r rexRecord) (rexEvidence, error) {
					calls++
					if calls == map[string]int{"reserved": 2, "launched": 3, "shown": 5}[stage] {
						hold()
					}
					return f.inspect(r)
				}
			case "dispatch":
				a.dispatch = func(x rexAttempt) error { hold(); return f.dispatch(x) }
			case "show":
				a.showNote = func(rexRecord, func() bool) error { hold(); return nil }
			case "select":
				a.selection.send = func(context.Context, string, string, string) error { hold(); return context.DeadlineExceeded }
			case "foreground":
				a.selection.invocation = rexForeground{OtherInstance: "browser", Local: true}
				a.selection.foreground = func(ctx context.Context) func() rexForeground {
					if _, ok := ctx.Deadline(); !ok {
						t.Error("unbounded observation")
					}
					hold()
					return func() rexForeground { return a.selection.invocation }
				}
			case "discovery", "reconnect":
				schema := a.selection.schema
				a.selection.schema = func(ctx context.Context, id string) map[string]string { hold(); return schema(ctx, id) }
			}
			done := make(chan error, 1)
			go func() {
				if stage == "foreground" {
					done <- recordWorkspace(p, s)
					return
				}
				done <- workspace(p, "open")
			}()
			select {
			case <-entered:
			case err := <-done:
				t.Fatal(err)
			case <-time.After(5 * time.Second):
				t.Fatal("stage not reached")
			}
			got := exchangeControl(p.socket, &s.identity, controlTimeout)
			if got.Result != "accepted" {
				close(release)
				t.Fatal(got)
			}
			if stage == "replacement" || stage == "reconnect" {
				closePeer()
				next := testWriter()
				next.status = s.status
				next.identity.MeetingID = f.ID
				controlPeer(t, p, next.handleControl)
			}
			close(release)
			err := <-done
			if !errors.Is(err, stateChanged) || strings.Contains(err.Error(), "restore access to the original Rex server") || strings.Contains(err.Error(), "capture remains") || f.selections != 0 || f.launches > 1 {
				t.Fatal(err)
			}
			if stage == "dispatch" && (f.launches != 1 || f.record(t).State != "pending" || !strings.Contains(err.Error(), "may arrive late") || strings.Contains(err.Error(), "retry")) {
				t.Fatal(err)
			}
			if stage == "select" && (!errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "may arrive late") || strings.Contains(err.Error(), "retry")) {
				t.Fatal(err)
			}
			if stage == "reserved" && f.record(t).State != "closed" {
				t.Fatal("undispatched reservation left pending")
			}
			if (stage == "lookup" || stage == "inspect" || stage == "reserved" || stage == "replacement") && f.launches != 0 {
				t.Fatal("late dispatch")
			}
		})
	}
}

func TestRoutePreparedWithUnavailableOwner(t *testing.T) {
	p, run := startFixture(t)
	_, q := preparationFixture(t)
	q.cfg.NotesRoot = p.home + "/notes"
	prep, err := q.apply(p.home)
	catalogOK(t, err)
	b := rexBinding{Home: p.home, ID: prep.ID, Path: prep.Path, Day: prep.Date, Endpoint: p.home + "/absent.sock"}
	r := rexRecord{Version: 1, State: "pending", rexAttempt: rexAttempt{b, prep.ID, b.socket(prep.ID)}}
	data, err := r.encode()
	catalogOK(t, err)
	catalogOK(t, os.WriteFile(filepath.Join(p.home, b.file()), data, 0600))
	original := rexBytes(t, prep.Path)
	out, err := run("start", "--meeting", prep.ID)
	if err == nil || !strings.Contains(out, "capture remains recording") || !strings.Contains(out, "original Rex editor") || strings.Contains(out, "tmux attach") {
		t.Fatal(out, err)
	}
	id := exchangeControl(p.socket, nil, controlTimeout).writerIdentity
	if id.MeetingID != prep.ID {
		t.Fatal(id)
	}
	if out, err := run("start", "--meeting", prep.ID); err != nil || !strings.Contains(out, prep.ID) {
		t.Fatal(out, err)
	}
	if got := exchangeControl(p.socket, &id, controlTimeout); got.Result != "accepted" {
		t.Fatal(got)
	}
	if _, err := os.Stat(p.home + "/navigation"); !os.IsNotExist(err) || string(rexBytes(t, prep.Path)) != string(original) {
		t.Fatal("replaced owner or changed note")
	}
}

func TestRouteTitleRollbackAndRestore(t *testing.T) {
	p, n := titleFixture(t)
	b := binding(p.home, n)
	b.Endpoint = filepath.Join(p.home, "server.sock")
	r := rexRecord{Version: 1, State: "pending", rexAttempt: rexAttempt{b, n.ID, b.socket(n.ID)}}
	path := filepath.Join(p.home, b.file())
	write := func() []byte {
		data, err := r.encode()
		catalogOK(t, err)
		catalogOK(t, os.WriteFile(path, data, 0600))
		return data
	}
	write()
	if _, err := retitleForTest(p, n, "New name"); err == nil {
		t.Fatal("renamed pending editor")
	}
	guard, err := navigationLock(p, false)
	catalogOK(t, err)
	_, err = restoreOwner(p, guard, n)
	guard.Close()
	if !errors.Is(err, errRexUncertain) || !strings.Contains(err.Error(), "restore access to the original Rex server") ||
		!strings.Contains(err.Error(), "trailmix recap apply "+n.ID) || !strings.Contains(err.Error(), "Save and close") {
		t.Fatal(err)
	}
	r.State = "closed"
	before := write()
	calls := 0
	_, err = titleMeetingWithNavigation(p, n.ID, "New name", noTitleEditors, func(string, navigation.Target, navigation.Target) error {
		calls++
		if calls == 1 {
			return errors.New("failed update")
		}
		return nil
	})
	if err == nil || calls != 2 || string(rexBytes(t, path)) != string(before) {
		t.Fatal("rollback lost closed record", err, calls)
	}
	after, err := retitleForTest(p, n, "New name")
	catalogOK(t, err)
	r.Path = after.Path
	expected, err := r.encode()
	catalogOK(t, err)
	if string(rexBytes(t, path)) != string(expected) {
		t.Fatal("closed record did not follow rename")
	}
}

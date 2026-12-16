package recorder

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/cwebley/trailmix/internal/meeting"
	"github.com/cwebley/trailmix/internal/navigation"
)

type rexFixture struct {
	rexBinding
	rexOpen
	file                 string
	launched             rexAttempt
	owner                rexOwner
	launches, selections int
}

func rexBytes(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func (f *rexFixture) record(t *testing.T) rexRecord {
	t.Helper()
	var wire struct{ Record rexRecord }
	data := rexBytes(t, f.file)
	if err := json.Unmarshal(data, &wire); err != nil {
		t.Fatal(err)
	}
	expected, err := wire.Record.encode()
	if err != nil || !bytes.Equal(data, expected) || bytes.Contains(data, []byte("private text")) {
		t.Fatal("unexpected record")
	}
	return wire.Record
}

func (f *rexFixture) open(explicit bool) error {
	return f.run(context.Background(), paths{home: f.Home}, f.rexBinding, explicit)
}

func newRexFixture(t *testing.T) *rexFixture {
	t.Helper()
	home := t.TempDir()
	catalogOK(t, os.Chmod(home, 0700))
	b := rexBinding{home, meeting.NewID(), filepath.Join(home, "note.md"), "2024-07-04", filepath.Join(home, "server.sock")}
	note := "<!-- trailmix: meeting " + b.ID + " -->\nprivate text\n"
	catalogOK(t, os.WriteFile(b.Path, []byte(note), 0600))
	catalogOK(t, saveMeeting(paths{home: home}, meetingNote{Target: navigation.Target{ID: b.ID, Path: b.Path, Date: b.Day}, Title: "private text"}))
	t.Cleanup(func() {
		if string(rexBytes(t, b.Path)) != note {
			t.Error("note changed")
		}
	})
	f := &rexFixture{rexBinding: b, file: filepath.Join(home, b.file()), owner: rexOwner{
		Session: "session:01a10cf3-2655-7e48-9b9c-43dd6612bef5", Window: "window:01a10cf3-2655-7e48-9b9c-43dd6612bef6", Block: "block:01a10cf3-2655-7e48-9b9c-43dd6612bef7", Terminal: rexProcess{22, 10}, Editor: rexProcess{23, 11},
	}}
	f.inspect = func(r rexRecord) (rexEvidence, error) {
		e := rexEvidence{Attempt: r.rexAttempt, PeersChecked: true}
		if f.launched == r.rexAttempt {
			e.Loaded, e.Socket, e.Process = 1, r.RPC, f.owner.Editor
			e.Owner, e.Member, e.Ancestry = f.owner, true, true
		}
		return e, nil
	}
	f.dispatch = func(a rexAttempt) error {
		f.launches++
		f.launched = a
		if r := f.record(t); r.State != "pending" || r.rexAttempt != a || a.rexBinding != b {
			t.Error("dispatch before intent or foreign launch")
		}
		return nil
	}
	f.instance = "original"
	f.selection = simulatedSelection(func(owner rexOwner) error {
		f.selections++
		if r := f.record(t); r.State != "verified" || r.Owner != owner || owner != f.owner || r.rexAttempt != f.launched {
			t.Error("foreign or unverified selection")
		}
		return nil
	}, f.owner)
	return f
}

func TestRexRaceAndSelection(t *testing.T) {
	f := newRexFixture(t)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for range 2 {
		wg.Go(func() {
			<-start
			if err := f.open(false); err != nil {
				t.Error(err)
			}
		})
	}
	close(start)
	wg.Wait()
	if f.launches != 1 || f.selections != 0 {
		t.Fatal("duplicate dispatch or background selection")
	}
	info, err := os.Stat(f.file)
	catalogOK(t, err)
	if info.Mode() != 0600 {
		t.Fatal(info.Mode())
	}
	before := rexBytes(t, f.file)
	send := f.selection.send
	f.selection.send = func(ctx context.Context, c, s, w string) error {
		_ = send(ctx, c, s, w)
		return context.DeadlineExceeded
	}
	if !errors.Is(f.open(true), context.DeadlineExceeded) {
		t.Fatal("lost selection reply")
	}
	f.selection.send = send
	catalogOK(t, f.open(true))
	if f.launches != 1 || f.selections != 2 || !bytes.Equal(before, rexBytes(t, f.file)) {
		t.Fatal("selection changed ownership")
	}
}

func TestRexLostDispatchAndLateSuccess(t *testing.T) {
	f := newRexFixture(t)
	launch, inspect := f.dispatch, f.inspect
	f.dispatch = func(a rexAttempt) error { _ = launch(a); return context.DeadlineExceeded }
	if err := f.open(true); err == nil || !strings.Contains(err.Error(), f.Path) || !strings.Contains(err.Error(), f.ID) {
		t.Fatal(err)
	}
	pending := rexBytes(t, f.file)
	for _, change := range []func(*rexEvidence){
		func(e *rexEvidence) { e.Loaded = 2 }, func(e *rexEvidence) { e.Unsafe = true }, func(e *rexEvidence) { e.Conflict = true }, func(e *rexEvidence) { e.PeersChecked = false }, func(e *rexEvidence) { e.Member = false }, func(e *rexEvidence) { e.Ancestry = false }, func(e *rexEvidence) { e.Process.Start++ }, func(e *rexEvidence) { e.Owner.Block = "bef7" }, func(e *rexEvidence) { e.Attempt.Nonce = meeting.NewID() }, func(e *rexEvidence) { e.Socket += ".other" }, func(e *rexEvidence) { *e = rexEvidence{Attempt: e.Attempt, Closed: true, PeersChecked: true} },
	} {
		f.inspect = func(r rexRecord) (rexEvidence, error) { e, _ := inspect(r); change(&e); return e, nil }
		if f.open(true) == nil || !bytes.Equal(pending, rexBytes(t, f.file)) {
			t.Fatal("uncertain evidence accepted")
		}
	}
	f.inspect = func(rexRecord) (rexEvidence, error) { return rexEvidence{}, os.ErrNotExist }
	if f.open(true) == nil || !bytes.Equal(pending, rexBytes(t, f.file)) {
		t.Fatal("missing tool retired attempt")
	}
	f.inspect = inspect
	catalogOK(t, f.open(false))
	before := rexBytes(t, f.file)
	f.owner.Editor.Start++
	if f.open(true) == nil || !bytes.Equal(before, rexBytes(t, f.file)) || f.selections != 0 || f.launches != 1 {
		t.Fatal("recycled owner accepted")
	}
}

func TestRexCancellationClosureAndDirtyPeer(t *testing.T) {
	f := newRexFixture(t)
	inspect := f.inspect
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f.inspect = func(r rexRecord) (rexEvidence, error) {
		if _, err := os.Stat(f.file); err == nil {
			cancel()
		}
		return inspect(r)
	}
	if !errors.Is(f.run(ctx, paths{home: f.Home}, f.rexBinding, true), context.Canceled) || f.record(t).State != "closed" || f.launches != 0 {
		t.Fatal("pre-dispatch cancellation")
	}
	f.inspect = inspect
	catalogOK(t, f.open(false))
	f.inspect = func(r rexRecord) (rexEvidence, error) {
		return rexEvidence{Attempt: r.rexAttempt, PeersChecked: true, Closed: true, NoDelayedLaunch: true}, nil
	}
	if f.open(true) == nil || f.record(t).State != "closed" {
		t.Fatal("closure should not redispatch")
	}
	f.inspect = func(r rexRecord) (rexEvidence, error) {
		return rexEvidence{Attempt: r.rexAttempt, PeersChecked: true, Unsafe: true}, nil
	}
	if f.open(true) == nil || f.launches != 1 || f.selections != 0 {
		t.Fatal("ignored dirty peer")
	}
	old := f.launched
	f.inspect = inspect
	catalogOK(t, f.open(true))
	if f.launches != 2 || f.launched.Nonce == old.Nonce || f.selections != 1 {
		t.Fatal("expected a fresh attempt")
	}
}

func TestRexInterruptedPublication(t *testing.T) {
	f := newRexFixture(t)
	// Simulate process loss after intent sync but before calling the transport.
	inspect := f.inspect
	f.inspect = func(r rexRecord) (rexEvidence, error) {
		if _, err := os.Stat(f.file); err == nil {
			panic("interrupted")
		}
		return inspect(r)
	}
	func() {
		defer func() {
			if recover() != "interrupted" {
				t.Fatal("missed interruption")
			}
		}()
		_ = f.open(true)
	}()
	f.inspect = inspect
	if f.open(true) == nil || f.launches != 0 || f.record(t).State != "pending" {
		t.Fatal("retried ambiguous launch")
	}
	// A changed predecessor must survive even if the replacement has been written.
	guard, err := navigationLock(paths{home: f.Home}, false)
	catalogOK(t, err)
	defer guard.Close()
	s := rexStore{catalogDir{guard}, f.rexBinding}
	old := f.record(t)
	next := old
	next.State = "closed"
	if s.publish(rexRecord{}, next) == nil || f.record(t) != old {
		t.Fatal("nonexclusive creation")
	}
	catalogOK(t, os.WriteFile(f.file, []byte("damaged"), 0600))
	if s.publish(old, next) == nil || string(rexBytes(t, f.file)) != "damaged" {
		t.Fatal("replaced changed record")
	}
}

// Reconstruct the two visible crash states without unwinding publish's
// deferred cleanup. A verified sibling must never promote pending intent.
func TestRexInterruptedReplacement(t *testing.T) {
	for _, stage := range []string{"sibling-synced", "renamed-before-directory-sync"} {
		t.Run(stage, func(t *testing.T) {
			f := newRexFixture(t)
			dispatch, inspect := f.dispatch, f.inspect
			f.dispatch = func(a rexAttempt) error {
				catalogOK(t, dispatch(a))
				return context.DeadlineExceeded
			}
			if !errors.Is(f.open(true), errRexUncertain) || f.record(t).State != "pending" {
				t.Fatal("expected one pending launch")
			}
			want := rexBytes(t, f.file)
			next := f.record(t)
			next.State, next.Owner = "verified", f.owner
			data, err := next.encode()
			catalogOK(t, err)
			sibling := filepath.Join(f.Home, ".rex-"+meeting.NewID())
			tmp, err := os.OpenFile(sibling, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
			catalogOK(t, err)
			_, err = tmp.Write(data)
			catalogOK(t, errors.Join(err, tmp.Sync(), tmp.Close()))
			if stage == "renamed-before-directory-sync" {
				catalogOK(t, os.Rename(sibling, f.file))
				want = data
			}

			f.inspect = func(r rexRecord) (rexEvidence, error) {
				observed, err := r.encode()
				catalogOK(t, err)
				if !bytes.Equal(want, observed) {
					t.Fatal("restart used the wrong ownership record")
				}
				return rexEvidence{}, context.DeadlineExceeded
			}
			if f.open(true) == nil || !bytes.Equal(want, rexBytes(t, f.file)) || f.launches != 1 || f.selections != 0 {
				t.Fatal("uncertain restart changed ownership or acted on stale evidence")
			}
			f.inspect = inspect
			catalogOK(t, f.open(true))
			if !bytes.Equal(data, rexBytes(t, f.file)) || f.launches != 1 || f.selections != 1 {
				t.Fatal("failed to verify original attempt")
			}
			if stage == "sibling-synced" && !bytes.Equal(data, rexBytes(t, sibling)) {
				t.Fatal("touched abandoned sibling")
			}
		})
	}
}

func TestRexRejectDamagedOrForeign(t *testing.T) {
	for _, kind := range []string{"torn", "checksum", "version", "home", "endpoint", "mode", "symlink", "hardlink", "association", "directory"} {
		t.Run(kind, func(t *testing.T) {
			f := newRexFixture(t)
			catalogOK(t, f.open(false))
			r := f.record(t)
			switch kind {
			case "torn":
				catalogOK(t, os.Truncate(f.file, 5))
			case "checksum":
				catalogOK(t, os.WriteFile(f.file, bytes.Replace(rexBytes(t, f.file), []byte("verified"), []byte("closed"), 1), 0600))
			case "version", "home", "endpoint":
				switch kind {
				case "version":
					r.Version++
				case "home":
					r.Home = t.TempDir()
					r.RPC = r.socket(r.Nonce)
				case "endpoint":
					r.Endpoint += ".other"
				}
				data, err := r.encode()
				catalogOK(t, err)
				catalogOK(t, os.WriteFile(f.file, data, 0600))
			case "mode":
				catalogOK(t, os.Chmod(f.file, 0644))
			case "directory":
				catalogOK(t, os.Chmod(f.Home, 0755))
			case "symlink":
				catalogOK(t, os.Rename(f.file, f.file+".other"))
				catalogOK(t, os.Symlink(f.file+".other", f.file))
			case "hardlink":
				catalogOK(t, os.Link(f.file, f.file+".other"))
			case "association":
				putCatalog(t, f.Home+"/meetings/"+meeting.NewID()+".json", `{"id":"`+f.ID+`"}`)
			}
			f.inspect = func(rexRecord) (rexEvidence, error) { t.Fatal("inspected foreign editor"); return rexEvidence{}, nil }
			before := rexBytes(t, f.file)
			if f.open(true) == nil || !bytes.Equal(before, rexBytes(t, f.file)) || f.launches != 1 || f.selections != 0 {
				t.Fatal("accepted damaged or foreign record")
			}
		})
	}
}

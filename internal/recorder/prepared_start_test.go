package recorder

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cwebley/trailmix/internal/meeting"
	"github.com/cwebley/trailmix/internal/transcription"
)

func TestPreparedReservation(t *testing.T) {
	home, q := preparationFixture(t)
	r, err := q.apply(home)
	catalogOK(t, err)
	p := paths{home: home, meetingID: q.id}
	expected, err := p.startCandidate()
	catalogOK(t, err)
	original, err := os.ReadFile(r.Path)
	catalogOK(t, err)
	for _, body := range []string{"missing", string(original) + string(original), strings.Replace(string(original), r.ID, meeting.NewID(), 1)} {
		putCatalog(t, r.Path, body)
		if _, err := p.reservePrepared(expected); err == nil {
			t.Fatal("accepted invalid identity")
		}
	}
	catalogOK(t, os.Remove(r.Path))
	putCatalog(t, r.Path+".other", string(original))
	catalogOK(t, os.Symlink(r.Path+".other", r.Path))
	if _, err := p.reservePrepared(expected); err == nil {
		t.Fatal("followed symlink")
	}
	catalogOK(t, os.Remove(r.Path))
	putCatalog(t, r.Path, string(original)+"Saved edits\n")
	creation := q
	q.reschedule = true
	q.schedule.Date = "2030-03-04"
	_, err = q.apply(home)
	catalogOK(t, err)
	if _, err := p.reservePrepared(expected); !errors.Is(err, stateChanged) {
		t.Fatal(err)
	}
	expected, err = p.startCandidate()
	catalogOK(t, err)
	reserved, err := p.reservePrepared(expected)
	catalogOK(t, err)
	if _, err := q.apply(home); !errors.Is(err, errReserved) {
		t.Fatal(err)
	}
	if _, err := p.reservePrepared(expected); !errors.Is(err, errReserved) {
		t.Fatal(err)
	}
	before := catalogTree(t, home)
	replay, err := creation.apply(home)
	catalogOK(t, err)
	if replay != reserved || replay.Schedule != q.schedule || catalogTree(t, home) != before {
		t.Fatal("creation retry changed the reservation")
	}
	creation.title = "Different"
	if _, err := creation.apply(home); err == nil || err.Error() != "request_conflict" {
		t.Fatal(err)
	}
	query := catalogQuery{home: home, id: q.id}
	result, err := query.discover()
	catalogOK(t, err)
	if !result.Partial || result.Meeting.Recording != "unresolved" {
		t.Fatal(result)
	}
	stale := p
	stale.reservation = digestText(original)
	if _, err := stale.claimPrepared(); !errors.Is(err, stateChanged) {
		t.Fatal(err)
	}
	putCatalog(t, r.Path, "changed")
	if _, err := p.claimPrepared(); err == nil {
		t.Fatal("writer skipped marker check")
	}
	putCatalog(t, r.Path, string(original))
	dir := reserved.recordingDir(home)
	catalogOK(t, os.Mkdir(dir, 0700))
	putCatalog(t, filepath.Join(dir, "evidence"), "preserve")
	p.transcribe = true
	if err := serve(p, "", ""); err == nil || !errors.Is(err, os.ErrExist) {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "meeting.json")); !os.IsNotExist(err) {
		t.Fatal("attached existing directory")
	}
}

func startFixture(t *testing.T) (paths, func(...string) (string, error)) {
	t.Helper()
	p := testPaths(t)
	bin := p.home + "/bin"
	catalogOK(t, os.Mkdir(bin, 0700))
	cli := bin + "/trailmix"
	build := exec.Command("go", "build", "-o", cli, "./cmd/trailmix")
	build.Dir = "../.."
	if b, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v %s", err, b)
	}
	script := func(name, body string) {
		t.Helper()
		catalogOK(t, os.WriteFile(bin+"/"+name, []byte("#!/bin/sh\n"+body+"\n"), 0700))
	}
	for _, tool := range []string{"nvim", "open", "aerospace", "osascript", "alacritty", "opencode"} {
		script(tool, "exit 1")
	}
	// Preflight succeeds. Hold the editor call until stop has completed.
	script("tmux", `if [ "$1" = -N ]; then
 : > "$HOME/navigation"
 if [ ! -f "$HOME/recording" ]; then printf 'fixture\t1\t1\t0\t0\tfixture\n'; exit 0; fi
 : > "$HOME/opening"
 while [ -d "$HOME" ] && [ ! -f "$HOME/release" ]; do /bin/sleep 0.02; done
 exit 1
fi
exit 0`)
	script("capture", `if [ -f "$HOME/delay" ]; then
 : > "$HOME/permission"
else
 : > "$HOME/recording"
 echo '{"type":"started"}'
fi
/bin/cat >/dev/null
echo '{"type":"stopped"}'`)
	// No credentials, assistant jobs or inherited endpoints. The fake helper
	// emits no audio. Only fixture tools are available for navigation.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	run := func(args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, cli, args...)
		cmd.Dir = p.home
		cmd.Env = []string{"HOME=" + p.home, "TRAILMIX_HOME=" + p.home, "XDG_CONFIG_HOME=" + p.home + "/config", "PATH=" + bin, "TRAILMIX_CAPTURE_HELPER=" + bin + "/capture"}
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	t.Cleanup(func() { putCatalog(t, p.home+"/release", ""); _, _ = request(p.socket, "stop") })
	return p, run
}

func TestPreparedStartCLI(t *testing.T) {
	p, run := startFixture(t)
	must := func(args ...string) {
		t.Helper()
		if out, err := run(args...); err != nil {
			t.Fatalf("%v: %v %s", args, err, out)
		}
	}
	reject := func(reason string, args ...string) {
		t.Helper()
		if out, err := run(args...); err == nil || !strings.Contains(out, reason) {
			t.Fatalf("%v: %v %s", args, err, out)
		}
	}
	wait := func(name string) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
			if _, err := os.Stat(p.home + "/" + name); err == nil {
				return
			}
		}
		t.Fatal("timeout: " + name)
	}
	_, q := preparationFixture(t)
	q.cfg.NotesRoot = p.home + "/notes"
	// Catalog rechecks must compare saved bytes, not time.Location
	// pointers reconstructed for a non-local fractional offset.
	offset := 5*3600 + 30*60
	if _, local := q.now.In(time.Local).Zone(); local == offset {
		offset += 15 * 60
	}
	q.now = q.now.In(time.FixedZone("", offset))
	q.schedule.Date = "2099-01-02"
	first, err := q.apply(p.home)
	catalogOK(t, err)
	q.id = meeting.NewID()
	second, err := q.apply(p.home)
	catalogOK(t, err)
	original, err := os.ReadFile(first.Path)
	catalogOK(t, err)
	reject("invalid_id", "start", "--meeting=")
	reject("invalid_id", "start", "--meeting", first.ID, "--meeting", second.ID)
	must("record")
	reject("recording_conflict", "start", "--meeting", first.ID)
	must("stop")
	catalogOK(t, os.Remove(p.home+"/recording"))
	putCatalog(t, p.home+"/delay", "")
	type result struct {
		out string
		err error
	}
	done := make(chan result, 2)
	start := func(id string) { out, err := run("start", "--meeting", id); done <- result{out, err} }
	before := time.Now()
	go start(first.ID)
	go start(first.ID)
	wait("permission")
	s := awaitStatus(t, p, func(s status) bool { return s.State == "starting" })
	if s.MeetingID != first.ID || s.Note == nil || s.Note.Path != first.Path || s.Note.Date != first.Date || s.StartedAt.Before(before) || !s.Note.StartedAt.Equal(s.StartedAt) {
		t.Fatal(s)
	}
	reject("recording_conflict", "quick")
	if _, err := os.Stat(p.home + "/Documents/TrailMix"); !os.IsNotExist(err) {
		t.Fatal("redundant quick allocated a note")
	}
	reject("recording_conflict", "start", "--meeting", second.ID)
	select {
	case same := <-done:
		if same.err != nil || !strings.Contains(same.out, first.ID) {
			t.Fatal(same)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("same start blocked")
	}
	must("stop")
	if stopped := <-done; stopped.err == nil {
		t.Fatal(stopped)
	}
	reject("recording_reserved", "start", "--meeting", first.ID)
	catalogOK(t, os.Remove(p.home+"/delay"))
	go func() {
		out, err := run("start", "--meeting", second.ID, "--backend", "deepgram")
		done <- result{out, err}
	}()
	wait("opening")
	active := awaitStatus(t, p, func(s status) bool { return s.State == "recording" })
	var pin transcription.Intent
	data, err := os.ReadFile(filepath.Join(active.Directory, transcription.IntentFile))
	catalogOK(t, err)
	catalogOK(t, json.Unmarshal(data, &pin))
	if pin != transcription.DeepgramIntent(second.ID) {
		t.Fatal(pin)
	}
	must("stop")
	putCatalog(t, p.home+"/release", "")
	if failed := <-done; failed.err == nil || !strings.Contains(failed.out, "navigation failed") {
		t.Fatal(failed)
	}
	// An editor error on its own must not stop the live writer.
	catalogOK(t, os.Remove(p.home+"/recording"))
	q.id = meeting.NewID()
	third, err := q.apply(p.home)
	catalogOK(t, err)
	reject("navigation failed", "start", "--meeting", third.ID)
	active = awaitStatus(t, p, func(s status) bool { return s.State == "recording" })
	if active.MeetingID != third.ID {
		t.Fatal(active)
	}
	must("stop")
	after, err := os.ReadFile(first.Path)
	catalogOK(t, err)
	dirs, err := os.ReadDir(p.home + "/recordings")
	catalogOK(t, err)
	if len(dirs) != 4 || !bytes.Equal(original, after) {
		t.Fatal("extra recording or rewritten note")
	}
	upcoming, err := (catalogQuery{home: p.home, upcoming: before}).discover()
	catalogOK(t, err)
	if upcoming.Partial || len(*upcoming.Meetings) != 0 {
		t.Fatal(upcoming)
	}
	for _, r := range []preparation{first, second, third} {
		q.id = r.ID
		replay, err := q.apply(p.home)
		catalogOK(t, err)
		if replay.Intent != "reserved" || replay.Path != r.Path || replay.Schedule != r.Schedule {
			t.Fatal(replay)
		}
		report, err := (catalogQuery{home: p.home, id: r.ID}).discover()
		catalogOK(t, err)
		if report.Meeting.Recording != "present" || report.Meeting.Schedule == nil || *report.Meeting.Schedule != r.Schedule {
			t.Fatal(report.Meeting)
		}
		reject("recording_reserved", "start", "--meeting", r.ID)
	}
}

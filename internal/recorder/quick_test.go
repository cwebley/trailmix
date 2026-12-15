package recorder

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cwebley/trailmix/internal/transcription"
)

func TestQuickCLI(t *testing.T) {
	p, run := startFixture(t)
	putCatalog(t, p.home+"/config/trailmix/settings.json", `{"transcription":{"backend":"deepgram"},"recap":{"enabled":false,"auto_name":false}}`)
	_, q := preparationFixture(t)
	q.cfg.NotesRoot = p.home + "/scheduled"
	q.schedule.Date = "2099-01-02"
	r, err := q.apply(p.home)
	catalogOK(t, err)
	must := func(args ...string) {
		t.Helper()
		if out, err := run(args...); err != nil {
			t.Fatalf("%v: %v %s", args, err, out)
		}
	}
	count := func(want int) {
		t.Helper()
		files, err := filepath.Glob(p.home + "/Documents/TrailMix/*/*.md")
		catalogOK(t, err)
		associations, err := filepath.Glob(p.home + "/meetings/*.json")
		catalogOK(t, err)
		if len(files) != want || len(associations) != want {
			t.Fatalf("unexpected notes: %v %v", files, associations)
		}
	}
	if out, err := run("quick", "--meeting", r.ID); err == nil || !strings.Contains(out, "usage: trailmix quick") {
		t.Fatal(out, err)
	}
	must("record")
	if out, err := run("quick"); err == nil || !strings.Contains(out, "recording_conflict") {
		t.Fatal(out, err)
	}
	low := awaitStatus(t, p, func(s status) bool { return s.State == "recording" })
	if low.Note != nil {
		t.Fatal(low)
	}
	count(0)
	must("stop")

	// Keep permission pending. The losing request and stop must both return
	// while the original quick client is waiting for confirmation.
	putCatalog(t, p.home+"/delay", "")
	done := make(chan string, 2)
	start := func() { out, _ := run("quick"); done <- out }
	go start()
	go start()
	s := awaitStatus(t, p, func(s status) bool { return s.State == "starting" })
	if s.Note == nil || s.Note.Title != "" || s.Note.ID != s.MeetingID || s.MeetingID == r.ID {
		t.Fatal(s)
	}
	select {
	case out := <-done:
		if !strings.Contains(out, "recording_conflict") {
			t.Fatal(out)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("redundant quick blocked")
	}
	if out, err := run("start", "--meeting", r.ID); err == nil || !strings.Contains(out, "recording_conflict") {
		t.Fatal(out, err)
	}
	count(1)
	must("stop")
	if out := <-done; !strings.Contains(out, s.Note.Path) {
		t.Fatal(out)
	}
	catalogOK(t, os.Remove(p.home+"/delay"))
	out, err := run("quick")
	catalogOK(t, err)
	active := awaitStatus(t, p, func(s status) bool { return s.State == "recording" })
	if active.Note == nil || active.MeetingID == s.MeetingID || active.MeetingID == r.ID {
		t.Fatal(active)
	}
	if !strings.Contains(out, active.MeetingID) || !strings.Contains(out, "schema_version") {
		t.Fatal(out)
	}
	catalogOK(t, validateNote(*active.Note))
	data, err := os.ReadFile(filepath.Join(active.Directory, transcription.IntentFile))
	catalogOK(t, err)
	var pin transcription.Intent
	catalogOK(t, json.Unmarshal(data, &pin))
	if pin != transcription.DeepgramIntent(active.MeetingID) {
		t.Fatal(pin)
	}
	must("stop")
	if _, err := os.Stat(recapJobPath(*active.Note)); !os.IsNotExist(err) {
		t.Fatal("queued a disabled automatic recap")
	}
	count(2)
	if _, err := os.Stat(p.home + "/navigation"); !os.IsNotExist(err) {
		t.Fatal("quick attempted navigation")
	}
	upcoming, err := (catalogQuery{home: p.home, upcoming: time.Now()}).discover()
	catalogOK(t, err)
	if len(*upcoming.Meetings) != 1 || (*upcoming.Meetings)[0].ID != r.ID {
		t.Fatal(upcoming)
	}
}

func TestQuickLaunchFailure(t *testing.T) {
	p, run := startFixture(t)
	putCatalog(t, p.home+"/recordings", "not a directory")
	out, err := run("quick")
	if err == nil || !strings.Contains(out, "check trailmix status") {
		t.Fatal(out, err)
	}
	files, err := os.ReadDir(p.home + "/meetings")
	catalogOK(t, err)
	if len(files) != 1 {
		t.Fatal(files)
	}
	id := strings.TrimSuffix(files[0].Name(), ".json")
	note, err := readMeeting(p, id)
	catalogOK(t, err)
	catalogOK(t, validateNote(note))
	report, err := (catalogQuery{home: p.home, id: id}).discover()
	catalogOK(t, err)
	if !strings.Contains(out, id) || !strings.Contains(out, note.Path) || report.Meeting.Note != "present" || report.Meeting.Recording != "unknown" {
		t.Fatal(out, report.Meeting)
	}
}

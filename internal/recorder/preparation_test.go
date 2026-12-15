package recorder

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/cwebley/trailmix/internal/settings"
)

func TestSchedule(t *testing.T) {
	now := time.Date(2026, 3, 8, 2, 0, 0, 0, time.UTC)
	const zone = "America/New_York"
	for _, args := range [][4]string{{"2026-11-01", "01:30", zone, ""}, {"2026-03-08", "02:30", zone, ""}, {"2026-04-05", "01:45", "Australia/Lord_Howe", ""}, {"today", "12:00", "", ""}, {"today", "", "UTC", "1h"}, {"today", "09:00", zone, "-1s"}, {"today", "09:00", "Invalid/Zone", ""}, {"2026-02-29", "", "", ""}} {
		if _, err := normalizeSchedule(now, args[0], args[1], args[2], args[3]); err == nil {
			t.Fatal(args)
		}
	}
	s, err := normalizeSchedule(now, "tomorrow", "01:30", zone, "1h")
	catalogOK(t, err)
	upcoming := func(at time.Time) bool {
		ok, problem := s.upcoming(at)
		if problem != "" {
			t.Fatal(problem)
		}
		return ok
	}
	if !s.valid() || s.Start != "2026-03-08T01:30:00-05:00" || s.End != "2026-03-08T03:30:00-04:00" || !upcoming(now) || upcoming(now.Add(5*time.Hour)) {
		t.Fatal(s)
	}
	s, err = normalizeSchedule(now, "today", "", zone, "")
	catalogOK(t, err)
	if s.Date != "2026-03-07" || s.Start != "" || !upcoming(now) || upcoming(now.Add(4*time.Hour)) {
		t.Fatal(s)
	}
}

func preparationFixture(t *testing.T) (string, prepareRequest) {
	t.Helper()
	root := t.TempDir()
	return root + "/history", prepareRequest{id: catalogID, title: "Planning", agenda: "PRIVATE", now: time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC), cfg: settings.Settings{NotesRoot: root + "/notes"}, schedule: schedule{Date: "2026-01-02"}}
}

func TestPreparationRecovery(t *testing.T) {
	home, q := preparationFixture(t)
	q.cfg.Template = home + "/template.md"
	template := "# Custom {{date}} / {{time}}\n"
	putCatalog(t, q.cfg.Template, template)
	interrupted := errors.New("interrupted")
	q.afterNote = func() error {
		if _, err := q.apply(home); fmt.Sprint(err) != "preparation_busy" {
			t.Fatal(err)
		}
		return interrupted
	}
	p, err := q.apply(home)
	if !errors.Is(err, interrupted) {
		t.Fatal(err)
	}
	query := catalogQuery{home: home, id: q.id}
	if _, err := query.discover(); fmt.Sprint(err) != "preparation_pending" {
		t.Fatal(err)
	}
	body, err := os.ReadFile(p.Path)
	catalogOK(t, err)
	if !bytes.HasPrefix(body, []byte("<!-- trailmix: meeting "+q.id+" -->\n# Custom 2026-01-02 / \n")) || !bytes.Contains(body, []byte(q.agenda)) {
		t.Fatal(string(body))
	}
	q.afterNote = nil
	q.now = q.now.Add(24 * time.Hour)
	putCatalog(t, p.Path, "edited")
	if _, err := q.apply(home); !errors.Is(err, pendingNote) {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p.Path); string(b) != "edited" {
		t.Fatal("overwrote edit")
	}
	putCatalog(t, p.Path, string(body))
	p, err = q.apply(home)
	catalogOK(t, err)
	if p.Intent != "prepared" || p.CreatedAt.Day() != 1 {
		t.Fatal(p)
	}
	if b, _ := os.ReadFile(q.cfg.Template); string(b) != template {
		t.Fatal("changed template")
	}
	if _, err := readMeeting(paths{home: home}, p.ID); !os.IsNotExist(err) {
		t.Fatal("legacy writer can resolve preparation")
	}
	open, err := os.OpenFile(p.Path, os.O_APPEND|os.O_WRONLY, 0)
	catalogOK(t, err)
	defer open.Close()
	_, err = open.WriteString("saved edits")
	catalogOK(t, err)
	before := catalogTree(t, q.cfg.NotesRoot)
	move := prepareRequest{id: p.ID, reschedule: true, schedule: schedule{Date: "2026-01-05"}}
	moved, err := move.apply(home)
	catalogOK(t, err)
	replay, err := q.apply(home)
	catalogOK(t, err)
	if replay != moved || moved.Path != p.Path || moved.Schedule != move.schedule || catalogTree(t, q.cfg.NotesRoot) != before {
		t.Fatal(replay, moved)
	}
	q.agenda = "changed"
	if _, err := q.apply(home); fmt.Sprint(err) != "request_conflict" {
		t.Fatal(err)
	}
	report, err := (catalogQuery{home: home, upcoming: q.now.Add(time.Hour * 24)}).discover()
	catalogOK(t, err)
	if report.Partial || len(*report.Meetings) != 1 {
		t.Fatal(report)
	}
	row := (*report.Meetings)[0]
	if row.Date != p.Date || *row.Schedule != move.schedule || row.Recording != "not_recorded" {
		t.Fatal(row)
	}
	meta := home + "/prepared/" + q.id + ".json"
	b, err := os.ReadFile(meta)
	catalogOK(t, err)
	if bytes.Contains(b, []byte("PRIVATE")) || bytes.Contains(b, []byte("directory")) {
		t.Fatal("unexpected prepared metadata")
	}
	putCatalog(t, meta, strings.Replace(string(b), `"version":1`, `"version":2`, 1))
	before = catalogTree(t, home)
	if _, err := move.apply(home); err == nil || before != catalogTree(t, home) {
		t.Fatal("rewrote future version")
	}
}

func TestPreparationSavedOffsets(t *testing.T) {
	home, q := preparationFixture(t)
	q.schedule = schedule{Date: "2026-01-02", Zone: "America/New_York", Start: "2026-01-02T10:00:00-04:00", End: "2026-01-02T10:45:00-04:00"}
	// Simulate a previous timezone database that kept summer time in January.
	p, _, err := q.render(q.now)
	catalogOK(t, err)
	p.Intent = "prepared"
	data, err := json.Marshal(p)
	catalogOK(t, err)
	putCatalog(t, home+"/prepared/"+p.ID+".json", string(data))
	putCatalog(t, p.Path, "edited")
	r, err := (catalogQuery{home: home, upcoming: q.now}).discover()
	catalogOK(t, err)
	if r.Partial || len(*r.Meetings) != 1 || *(*r.Meetings)[0].Schedule != q.schedule {
		t.Fatal(r)
	}
	q.reschedule = true
	q.schedule = schedule{Date: "2026-01-03"}
	moved, err := q.apply(home)
	catalogOK(t, err)
	if moved.Schedule != q.schedule {
		t.Fatal(moved)
	}
	for _, bad := range []schedule{
		{Date: p.Date, Zone: "UTC", Start: "2026-01-01T10:00:00Z"},
		{Date: p.Date, Zone: "UTC", Start: "2026-01-02T10:00:00Z", End: "2026-01-02T11:00:00+02:00"},
		{Date: p.Date, Zone: "UTC", Start: "2026-01-02T10:00:00+24:00"},
		{Date: p.Date, Start: p.Schedule.Start},
		{Date: p.Date, End: p.Schedule.End},
	} {
		if bad.valid() {
			t.Fatal(bad)
		}
	}
}

func TestPreparationUnavailableZone(t *testing.T) {
	home, q := preparationFixture(t)
	// An empty ZONEINFO alone still falls back to the OS database.
	t.Setenv("ZONEINFO", t.TempDir())
	q.schedule.Zone = "Retired/City"
	q.schedule.Start = q.schedule.Date + "T10:00:00+01:00"
	p, _, err := q.render(q.now)
	catalogOK(t, err)
	p.Intent = "prepared"
	save := func() {
		data, err := json.Marshal(p)
		catalogOK(t, err)
		putCatalog(t, home+"/prepared/"+q.id+".json", string(data))
	}
	save()
	putCatalog(t, p.Path, "edited")
	query := catalogQuery{home: home, upcoming: q.now}
	r, err := query.discover()
	catalogOK(t, err)
	if r.Partial || len(*r.Meetings) != 1 {
		t.Fatal(r)
	}
	p.Schedule.Start = ""
	save()
	r, err = query.discover()
	catalogOK(t, err)
	if !r.Partial || len(r.Issues) != 1 || r.Issues[0].Code != "timezone_unavailable" {
		t.Fatal(r)
	}
	q.reschedule = true
	q.schedule = schedule{Date: "2026-01-03"}
	_, err = q.apply(home)
	catalogOK(t, err)
}

func TestPreparationRetryAfterPermissionFailure(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("requires permission enforcement")
	}
	home, q := preparationFixture(t)
	daily := filepath.Join(q.cfg.NotesRoot, q.schedule.Date)
	catalogOK(t, os.MkdirAll(daily, 0700))
	catalogOK(t, os.Chmod(daily, 0500))
	defer os.Chmod(daily, 0700)
	if _, err := q.apply(home); !errors.Is(err, os.ErrPermission) {
		t.Fatal(err)
	}
	catalogOK(t, os.Chmod(daily, 0700))
	p, err := q.apply(home)
	catalogOK(t, err)
	if p.Intent != "prepared" {
		t.Fatal(p)
	}
}

func TestPreparationUnsafeRecord(t *testing.T) {
	home, q := preparationFixture(t)
	catalogOK(t, os.MkdirAll(home+"/prepared", 0700))
	catalogOK(t, os.Symlink("missing", home+"/prepared/"+q.id+".json"))
	if _, err := q.apply(home); fmt.Sprint(err) != "invalid_preparation" {
		t.Fatal(err)
	}
	if _, err := (catalogQuery{home: home, id: q.id}).discover(); fmt.Sprint(err) != "invalid_preparation" {
		t.Fatal(err)
	}
}

func TestPreparationCollisions(t *testing.T) {
	home, q := preparationFixture(t)
	p, _, err := q.render(q.now)
	catalogOK(t, err)
	putCatalog(t, p.Path, "existing")
	if _, err = q.apply(home); fmt.Sprint(err) != "note_collision" {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p.Path); string(b) != "existing" {
		t.Fatal("overwrote existing path")
	}
	catalogOK(t, os.Remove(p.Path))
	putCatalog(t, home+"/meetings/"+q.id+".json", `{"id":"`+q.id+`"}`)
	if _, err = q.apply(home); fmt.Sprint(err) != "identity_conflict" {
		t.Fatal(err)
	}
	q.id = otherID
	q.afterNote = func() error { putCatalog(t, home+"/prepared/"+otherID+".json", "replacement"); return nil }
	if _, err = q.apply(home); !errors.Is(err, stateChanged) {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(home + "/prepared/" + otherID + ".json"); string(b) != "replacement" {
		t.Fatal("lost replacement")
	}
}

// Operation examples: new and reschedule mutate local files only. Upcoming
// reads metadata only. Neither a provider nor a workspace may be launched.
func TestPreparationCLI(t *testing.T) {
	root := t.TempDir()
	cli := filepath.Join(root, "trailmix")
	build := exec.Command("go", "build", "-o", cli, "./cmd/trailmix")
	build.Dir = "../.."
	if b, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, b)
	}
	home := root + "/history"
	run := func(ok bool, args ...string) string {
		t.Helper()
		argv := append([]string{cli}, args...)
		if runtime.GOOS == "darwin" {
			argv = append([]string{"/usr/bin/sandbox-exec", "-p", "(version 1)(allow default)(deny network* process-fork (with send-signal SIGKILL))"}, argv...)
		}
		cmd := exec.Command(argv[0], argv[1:]...)
		cmd.Dir = root
		cmd.Env = []string{"HOME=" + root, "XDG_CONFIG_HOME=" + root + "/cfg", "TRAILMIX_HOME=" + home, "PATH=" + root, "TZ=UTC"}
		cmd.Stdin = strings.NewReader("PRIVATE")
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if (err == nil) != ok || strings.Contains(stderr.String()+string(out), "PRIVATE") || ok && !bytes.HasPrefix(out, []byte(`{"schema_version":1,`)) || !ok && len(out) != 0 {
			t.Fatalf("%v %s %s", err, out, stderr.String())
		}
		return string(out)
	}
	run(false, "new", "Planning", "--date", "today", "--time", "01:00")
	out := run(true, "new", "Planning", "--date", "2099-01-01", "--time", "10:00", "--timezone", "UTC", "--duration", "45m", "--request-id", catalogID, "--agenda-stdin", "--json")
	var m struct {
		ID, Path string
		Schedule schedule
	}
	catalogOK(t, json.Unmarshal([]byte(out), &m))
	if m.ID != catalogID || m.Schedule.End != "2099-01-01T10:45:00Z" {
		t.Fatal(out)
	}
	if b, _ := os.ReadFile(m.Path); !bytes.Contains(b, []byte("PRIVATE")) {
		t.Fatal("missing agenda")
	}
	run(true, "new", "Unscheduled", "--json")
	run(true, "meetings", "reschedule", catalogID, "--date", "2099-02-02", "--json")
	before := catalogTree(t, root)
	out = run(true, "meetings", "upcoming", "--json")
	if before != catalogTree(t, root) || !strings.Contains(out, "2099-02-02") || strings.Contains(out, "Unscheduled") {
		t.Fatal(out)
	}
	if files, err := os.ReadDir(home); err != nil || len(files) != 1 || files[0].Name() != "prepared" {
		t.Fatal(files, err)
	}
}

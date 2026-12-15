package recorder

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

const catalogID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
const otherID = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

func TestCatalogProjection(t *testing.T) {
	for _, tt := range []struct {
		prepared           bool
		recording, capture string
	}{{true, "not_recorded", "not_applicable"}, {false, "unknown", "unknown"}} {
		n := meetingNote{Title: "Demo\n\x1b[31m\u202e"}
		i := projectAssociation(n, tt.prepared)
		if i.Recording != tt.recording || i.Capture.State != tt.capture || i.Title != "Demo  [31m" {
			t.Fatal(i)
		}
	}
}

func catalogOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func putCatalog(t *testing.T, path, data string) {
	t.Helper()
	catalogOK(t, os.MkdirAll(filepath.Dir(path), 0700))
	catalogOK(t, os.WriteFile(path, []byte(data), 0600))
}
func catalogFixture(t *testing.T, home string) meetingNote {
	n := meetingNote{Directory: filepath.Join(home, "recordings", "one"), Title: "Planning"}
	n.ID, n.Date, n.Path = catalogID, "2026-03-08", filepath.Join(home, "note.md")
	putCatalog(t, n.Path, "PRIVATE NOTE")
	putCatalog(t, n.Directory+"/meeting.json", `{"id":"`+n.ID+`"}`)
	putCatalog(t, n.Directory+"/session.json", `{"state":"stopped","capture":{"state":"stopped"},"transcription":{"state":"degraded"}}`)
	putCatalog(t, n.Directory+"/transcription/status.json", `{"meeting_id":"`+n.ID+`","state":"complete","tracks":{"system":{"provisional":{"1":"PRIVATE"}}}}`)
	putCatalog(t, n.Directory+"/recaps/latest.json", "PRIVATE RECAP")
	catalogOK(t, saveMeeting(paths{home: home}, n))
	return n
}

const recoveredFixture = `{"version":1,"status":{"meeting_id":"` + catalogID + `","model":"nova-3","backend":"deepgram","state":"complete"},"passages":[{"text":"PRIVATE"}]}`

func TestCatalogSavedHistory(t *testing.T) {
	for _, tt := range []struct {
		name, file, data, field, want string
		partial                       bool
	}{
		{"normal", "", "", "recap", "candidate", false},
		{"capture failure", "session.json", `{"state":"stopped","capture":{"state":"failed"}}`, "capture", "failed", false},
		{"interrupted", "session.json", `{"state":"interrupted"}`, "capture", "interrupted", false},
		{"last seen", "session.json", `{"state":"recording"}`, "capture_source", "session.snapshot", false},
		{"retry", "transcription/recovered.json", recoveredFixture, "source", "recovered", false},
		{"broken retry", "transcription/recovered.json", "{", "tx", "invalid", true},
		{"wrong retry", "transcription/recovered.json", strings.ReplaceAll(recoveredFixture, catalogID, otherID), "tx", "invalid", true},
		{"bad envelope", "transcription/recovered.json", strings.Replace(recoveredFixture, "passages", "other", 1), "tx", "invalid", true},
		{"duplicate backend", "transcription/recovered.json", strings.Replace(recoveredFixture, `"backend":`, `"backend":"other","bac\u212Aend":`, 1), "tx", "invalid", true},
		{"bad version", "transcription/recovered.json", strings.Replace(recoveredFixture, ":1", ":2", 1), "tx", "invalid", true},
		{"no recap", "recaps/latest.json", "", "recap", "missing", false},
		{"no note", "note", "", "note", "missing", true},
		{"no recording", "recording", "", "recording", "missing", true},
		{"unbound", "unbound", "", "recording", "unknown", true},
		{"legacy", "legacy", "", "recording", "present", false},
		{"no proof", "meeting.json", "", "recording", "unknown", true},
		{"contradiction", "transcription/meeting.json", `{"id":"` + otherID + `"}`, "recording", "invalid", true},
		{"foreign session", "session.json", `{"meeting_id":"` + otherID + `","state":"stopped"}`, "capture", "invalid", true},
		{"foreign status", "transcription/status.json", `{"meeting_id":"` + otherID + `","state":"complete"}`, "tx", "invalid", true},
		{"private state", "transcription/status.json", `{"meeting_id":"` + catalogID + `","state":"PRIVATE"}`, "tx", "invalid", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			home := t.TempDir()
			n := catalogFixture(t, home)
			switch tt.file {
			case "":
			case "note":
				catalogOK(t, os.Remove(n.Path))
			case "recording":
				catalogOK(t, os.RemoveAll(n.Directory))
			case "unbound":
				n.Directory = ""
				catalogOK(t, saveMeeting(paths{home: home}, n))
			case "legacy":
				catalogOK(t, os.Rename(n.Directory+"/meeting.json", n.Directory+"/transcription/meeting.json"))
			default:
				path := filepath.Join(n.Directory, tt.file)
				if tt.data == "" {
					catalogOK(t, os.Remove(path))
				} else {
					putCatalog(t, path, tt.data)
				}
			}
			r, err := (catalogQuery{home: home, id: n.ID}).discover()
			catalogOK(t, err)
			i := r.Meeting
			got := map[string]string{"note": i.Note, "recording": i.Recording, "capture": i.Capture.State, "capture_source": i.Capture.Source, "tx": i.Transcription.State, "source": i.Transcription.Source, "recap": i.Recap}
			if got[tt.field] != tt.want || r.Partial != tt.partial || (i.Recording == "present" && tt.field != "tx" && i.Transcription.State != "complete") {
				t.Fatalf("%+v issues=%v", i, r.Issues)
			}
			if i.Recording != "present" && (i.Recap != "unknown" || i.Capture.State != "unknown" || i.Transcription.State != "unknown") {
				t.Fatal(i)
			}
		})
	}
}

func TestCatalogCalendarAndLegacy(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	catalogOK(t, err)
	now := time.Date(2026, 3, 9, 0, 0, 0, 0, loc)
	home := t.TempDir()
	n := catalogFixture(t, home)
	for j, date := range []string{"2026-03-09", "2026-03-03", "2026-03-02", "2026-03-10", "2026-03-08", ""} {
		n.ID = fmt.Sprintf("%032x", j)
		n.Date = date
		n.Directory = ""
		n.Path = ""
		catalogOK(t, saveMeeting(paths{home: home}, n))
	}
	q, _, err := parseCatalog(home, []string{"list", "--since", "7d"}, now)
	catalogOK(t, err)
	if q.first != "2026-03-03" || q.last != "2026-03-09" {
		t.Fatal(q.first, q.last)
	}
	r, err := q.discover()
	catalogOK(t, err)
	rows := *r.Meetings
	if len(rows) != 5 || rows[0].Date != q.last || rows[1].ID >= rows[2].ID || rows[2].ID != catalogID || rows[3].Date != q.first || rows[4].Date != "" || !r.Partial {
		t.Fatal(rows)
	}
	for _, bad := range []string{"0d", "1", "+2d", "-1d", "0.5d", "1h", "1d2d", "999999999999999999999d"} {
		if _, _, err := parseCatalog(home, []string{"list", "--since", bad}, now); err == nil {
			t.Fatal(bad)
		}
	}
	for _, bad := range []string{"Planning", "../" + n.ID, "", n.ID[:8]} {
		if _, _, err := parseCatalog(home, []string{"show", bad}, now); err == nil {
			t.Fatal(bad)
		}
	}
}

func TestCatalogConflictsAndUnsafeFiles(t *testing.T) {
	home := t.TempDir()
	n := catalogFixture(t, home)
	q := catalogQuery{home: home, id: n.ID}
	other := home + "/meetings/" + otherID + ".json"
	putCatalog(t, other, `{"id":"`+n.ID+`"}`)
	if _, err := q.discover(); err == nil || err.Error() != "identity_conflict" {
		t.Fatal(err)
	}
	r, err := (catalogQuery{home: home}).discover()
	catalogOK(t, err)
	if len(*r.Meetings) != 0 || len(r.Issues) != 2 {
		t.Fatal(r)
	}
	q.id = otherID
	for _, data := range []string{
		`{"id":"` + otherID + `","ID":"` + otherID + `"}`,
		`{"id":"` + otherID + `","\u0130d":"` + catalogID + `"}`, `{"id":"` + otherID + `","directory":"../recording"}`, `{"id":"` + otherID + `","path":"/unsafe/../note.md"}`, strings.Repeat("x", 65537)} {
		putCatalog(t, other, data)
		if _, err := q.discover(); err == nil {
			t.Fatal("accepted malformed association")
		}
	}
	catalogOK(t, os.Remove(other))
	catalogOK(t, unix.Mkfifo(other, 0600))
	if _, err := q.discover(); err == nil {
		t.Fatal("accepted fifo")
	}
	catalogOK(t, os.Remove(other))
	catalogOK(t, os.Symlink(n.Path, other))
	if _, err := q.discover(); err == nil {
		t.Fatal("followed link")
	}
	q.id = n.ID
	catalogOK(t, os.Rename(n.Directory, n.Directory+"-old"))
	catalogOK(t, os.Symlink(n.Directory+"-old", n.Directory))
	r, err = q.discover()
	catalogOK(t, err)
	if r.Meeting.Recording != "invalid" {
		t.Fatal(r.Meeting)
	}
	catalogOK(t, os.Chmod(home+"/meetings", 0))
	defer os.Chmod(home+"/meetings", 0700)
	if _, err := (catalogQuery{home: home}).discover(); os.Geteuid() != 0 && err == nil {
		t.Fatal("denied store treated as empty")
	}
}

func TestCatalogPublication(t *testing.T) {
	home := t.TempDir()
	n := catalogFixture(t, home)
	q := catalogQuery{home: home, id: n.ID}
	q.afterOriginal = func() { putCatalog(t, n.Directory+"/transcription/recovered.json", recoveredFixture) }
	r, err := q.discover()
	catalogOK(t, err)
	if r.Meeting.Transcription.Source != "recovered" {
		t.Fatal(r)
	}
	ready, done := make(chan struct{}), make(chan error, 1)
	go func() { <-ready; n.Title = "Changed"; done <- saveMeeting(paths{home: home}, n) }()
	q.beforeRecheck = func() { close(ready); catalogOK(t, <-done) }
	if _, err := q.discover(); err == nil || err.Error() != "state_changed" {
		t.Fatal(err)
	}
}

func catalogTree(t *testing.T, root string) string {
	h := sha256.New()
	catalogOK(t, filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		fmt.Fprintln(h, path, info.Mode(), info.ModTime())
		if info.Mode().IsRegular() {
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			h.Write(b)
		}
		return nil
	}))
	return fmt.Sprintf("%x", h.Sum(nil))
}

// Metadata read operations only: list, select a full ID, show. No content,
// navigation, provider, recording control or local mutation is authorized.
func TestCatalogCLI(t *testing.T) {
	root, err := os.MkdirTemp("/tmp", "tm-cat-")
	catalogOK(t, err)
	defer os.RemoveAll(root)
	root, err = filepath.EvalSymlinks(root)
	catalogOK(t, err)
	cli := root + "/trailmix"
	build := exec.Command("go", "build", "-o", cli, "./cmd/trailmix")
	build.Dir = "../.."
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	home := root + "/history"
	cfg := root + "/cfg"
	for _, name := range []string{"settings", "credentials", "deepgram-credentials"} {
		putCatalog(t, cfg+"/trailmix/"+name+".json", "PRIVATE")
	}
	run := func(exit int, diagnostic string, args ...string) string {
		t.Helper()
		before := catalogTree(t, root)
		argv := append([]string{cli, "meetings"}, args...)
		if args[0] == "usage" {
			argv = append([]string{cli}, args...)
		}
		if runtime.GOOS == "darwin" {
			// Kill even ignored attempts. Allow stat, not content reads, on the note.
			profile := fmt.Sprintf(`(version 1)(allow default)
 (deny network* process-fork (with send-signal SIGKILL))
 (deny file-write* (subpath %q) (with send-signal SIGKILL))
 (deny file-read-data (subpath %q) (literal %q) (literal %q) (literal %q) (subpath %q) (literal %q) (with send-signal SIGKILL))`, root, cfg, home+"/note.md", home+"/recordings/one/recaps/latest.json", home+"/recordings/one/recaps/job.json", home+"/recordings/one/answers", home+"/recordings/one/transcription/private.passage.json")
			if args[0] == "usage" {
				profile += fmt.Sprintf(`(deny file-read-data (literal %q) (literal %q) (with send-signal SIGKILL))`, home+"/recordings/one/transcription/status.json", home+"/recordings/one/transcription/recovered.json")
			}
			argv = append([]string{"/usr/bin/sandbox-exec", "-p", profile}, argv...)
		}
		cmd := exec.Command(argv[0], argv[1:]...)
		cmd.Dir = root
		cmd.Env = []string{"HOME=" + root, "TRAILMIX_HOME=" + home, "XDG_CONFIG_HOME=" + cfg, "XDG_DATA_HOME=" + root, "XDG_CACHE_HOME=" + root, "XDG_STATE_HOME=" + root, "TRAILMIX_CAPTURE_HELPER=" + root + "/forbidden", "PATH=" + root, "TZ=UTC"}
		var out, stderr bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &stderr
		err := cmd.Run()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != exit || stderr.String() != diagnostic || strings.Contains(out.String(), root) || strings.Contains(out.String(), "PRIVATE") || exit != 0 && out.Len() != 0 {
			t.Fatalf("%v: %v stdout=%q stderr=%q", args, err, out.String(), stderr.String())
		}
		if before != catalogTree(t, root) {
			t.Fatal("catalog changed fixture tree")
		}
		return out.String()
	}
	if got := run(0, "", "list", "--json"); got != "{\"schema_version\":1,\"meetings\":[],\"partial\":false,\"issues\":[]}\n" {
		t.Fatal(got)
	}
	n := catalogFixture(t, home)
	putCatalog(t, home+"/meetings/"+otherID+".json", "PRIVATE")
	putCatalog(t, n.Directory+"/transcription/recovered.json", recoveredFixture)
	for _, file := range []string{"answers/request/prompt", "recaps/job.json", "transcription/private.passage.json"} {
		putCatalog(t, n.Directory+"/"+file, "PRIVATE")
	}
	putCatalog(t, n.Directory+"/transcription/usage.json", usageFixture)
	catalogOK(t, os.Chmod(home, 0500))
	defer os.Chmod(home, 0700)
	testUsageCLI(t, run)
	got := run(0, "", "list", "--json")
	var r catalogReport
	catalogOK(t, json.Unmarshal([]byte(got), &r))
	if !strings.HasPrefix(got, `{"schema_version":1,`) || !r.Partial || len(r.Issues) != 1 || r.Issues[0].Code != "invalid_association" || len(*r.Meetings) != 1 {
		t.Fatal(got)
	}
	got = run(0, "", "show", catalogID, "--json")
	var show catalogReport
	catalogOK(t, json.Unmarshal([]byte(got), &show))
	if show.Partial || *show.Meeting != (*r.Meetings)[0] || show.Meeting.Transcription.Source != "recovered" {
		t.Fatal(got)
	}
	if got := run(0, "", "show", catalogID, "--coverage", "--json"); !strings.Contains(got, `"coverage":`) || !strings.Contains(got, "coverage_system_partial") {
		t.Fatal(got)
	}
	if got := run(0, "", "show", catalogID, "--coverage"); !strings.Contains(got, "system: missing") {
		t.Fatal(got)
	}
	run(1, "trailmix: invalid_arguments\n", "list", "--coverage")
	run(0, "", "list", "--since", "7d", "--json")
	if got := run(0, "", "show", catalogID); !strings.Contains(got, "capture_source=session.capture transcription_source=recovered recap=candidate") {
		t.Fatal(got)
	}
	run(1, "trailmix: not_found\n", "show", strings.Repeat("c", 32), "--json")
	run(1, "trailmix: invalid_association\n", "show", otherID, "--json")
	run(1, "trailmix: invalid_id\n", "show", "PRIVATE", "--json")
	run(1, "trailmix: invalid_window\n", "list", "--since", "0d", "--json")
}

package recorder

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
)

func TestNewOpenInterrupted(t *testing.T) {
	p, run := startFixture(t)
	_, q := preparationFixture(t)
	q.cfg.NotesRoot = p.home + "/notes"
	if out, err := run("config", "set", "notes_root", q.cfg.NotesRoot); err != nil {
		t.Fatal(out, err)
	}
	interrupted := errors.New("interrupted")
	q.afterNote = func() error { return interrupted }
	pending, err := q.apply(p.home)
	if !errors.Is(err, interrupted) {
		t.Fatal(err)
	}
	original := rexBytes(t, pending.Path)
	cmd := skillProcess(t, p, "new", q.title, "--date", q.schedule.Date, "--request-id", q.id, "--agenda-stdin", "--open", "--json")
	cmd.Stdin = strings.NewReader(q.agenda)
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "no automatic Open") || !strings.Contains(string(out), pending.Path) || !bytes.Equal(original, rexBytes(t, pending.Path)) {
		t.Fatal(err, string(out))
	}
	if _, err := os.Stat(p.home + "/navigation"); !os.IsNotExist(err) {
		t.Fatal("navigated on recovery")
	}
}

func TestNewOpenRexFailure(t *testing.T) {
	p, run := startFixture(t)
	before := catalogTree(t, p.home)
	for _, args := range [][]string{{"new", "Plan", "--no-open"}, {"new", "Plan", "--open", "--open"}, {"meetings", "reschedule", catalogID, "--date", "today", "--open"}} {
		if out, err := run(args...); err == nil || before != catalogTree(t, p.home) {
			t.Fatal(args, out, err)
		}
	}
	catalogOK(t, os.Remove(p.home+"/bin/tmux"))
	for _, pair := range [][2]string{{"workspace.rex_socket", p.home + "/absent.sock"}, {"workspace.backend", "rex"}} {
		if out, err := run("config", "set", pair[0], pair[1]); err != nil {
			t.Fatal(out, err)
		}
	}
	out, err := run("new", "Plan", "--open", "--request-id", catalogID)
	if err == nil || !strings.Contains(out, "prepared "+catalogID) || !strings.Contains(out, "open --meeting "+catalogID) {
		t.Fatal(out, err)
	}
	note, _, err := exactSavedNote(p.home, catalogID, false)
	catalogOK(t, err)
	if !strings.Contains(out, note.Path) || note.Directory != "" {
		t.Fatal(out)
	}
}

func TestNewOpenResultAndReplay(t *testing.T) {
	p, run := startFixture(t)
	args := []string{"new", "Plan", "--request-id", catalogID, "--date", "2099-01-01", "--open", "--json"}
	out, err := run(args...)
	var result struct{ ID, Path string }
	lines := strings.Split(out, "\n")
	if err == nil || len(lines) < 3 || json.Unmarshal([]byte(lines[1]), &result) != nil || result.ID != catalogID || !strings.Contains(out, "open --meeting "+catalogID) {
		t.Fatal(out, err)
	}
	original := string(rexBytes(t, result.Path))
	if _, err := os.Stat(p.home + "/recording"); !os.IsNotExist(err) {
		t.Fatal("started capture")
	}
	if out, err := run("meetings", "reschedule", catalogID, "--date", "2099-01-02"); err != nil {
		t.Fatal(out, err)
	}
	before := catalogTree(t, p.home)
	out, err = run(args[:len(args)-1]...)
	if err != nil || !strings.Contains(out, "2099-01-02") || !strings.Contains(out, result.Path) || !strings.Contains(out, "open --meeting "+catalogID) || before != catalogTree(t, p.home) || original != string(rexBytes(t, result.Path)) {
		t.Fatal(out, err)
	}
}

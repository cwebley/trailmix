package recorder

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cwebley/trailmix/internal/meeting"
)

func TestPickerSnapshot(t *testing.T) {
	rows := []catalogItem{{ID: meeting.NewID(), Title: "New"}, {ID: meeting.NewID(), Title: "Yesterday"}}
	report := catalogReport{Meetings: &rows, Partial: true}
	for _, input := range []string{"", "\n", "q\n", "0\n", "3\n", "1x\n", "1", "2\n"} {
		var menu bytes.Buffer
		id, err := chooseMeeting(report, strings.NewReader(input), &menu)
		if input == "2\n" {
			if err != nil || id != rows[1].ID || !strings.Contains(menu.String(), "Yesterday") {
				t.Fatal(menu.String(), id, err)
			}
		} else if err == nil || id != "" {
			t.Fatal(input, id)
		}
	}
}

func TestHistoricalPreparation(t *testing.T) {
	home, q := preparationFixture(t)
	r, err := q.apply(home)
	catalogOK(t, err)
	note, _, err := historicalNote(home, r.ID)
	catalogOK(t, err)
	if note.Path != r.Path || note.Session != "trailmix-"+r.Date || note.Window != "10:00" {
		t.Fatal(note)
	}
	if _, err := selectSaved(home, r.ID); err != errNoRecap {
		t.Fatal(err)
	}
	putCatalog(t, home+"/meetings/"+meeting.NewID()+".json", `{"id":"`+r.ID+`"}`)
	if _, _, err := historicalNote(home, r.ID); err == nil || err.Error() != "identity_conflict" {
		t.Fatal(err)
	}
}

func TestHistoricalCLI(t *testing.T) {
	p, run := startFixture(t)
	putCatalog(t, p.home+"/config/trailmix/settings.json", `{"terminal":{"focus":"none"},"transcription":{"backend":"deepgram"},"recap":{"enabled":false,"auto_name":false}}`)
	bin := p.home + "/bin/"
	putCatalog(t, bin+"opencode", "#!/bin/sh\n: > $HOME/assistant\nexit 1\n")
	n := catalogFixture(t, p.home)
	n.StartedAt = time.Date(2026, 3, 8, 9, 7, 0, 0, time.FixedZone("", 19800))
	n.Session, n.Window = "trailmix-"+n.Date, "09:07"
	catalogOK(t, saveMeeting(p, n))
	body := "<!-- trailmix: meeting " + n.ID + " -->\n# Yesterday\n\n## Rough notes\n\nPrivate text\n"
	putCatalog(t, n.Path, body)
	latest := n.Directory + "/recaps/latest.json"
	catalogOK(t, os.Remove(latest))
	must := func(args ...string) string {
		t.Helper()
		out, err := run(args...)
		if err != nil {
			t.Fatal(args, err, out)
		}
		return out
	}
	refuse := func(args ...string) {
		t.Helper()
		out, err := run(args...)
		if err == nil || strings.Contains(out, "Private text") {
			t.Fatal(args, err, out)
		}
	}
	refuse("meetings", "pick")
	refuse("recap", "show", n.ID)
	refuse("recap", "apply", n.ID)
	refuse("recap", "apply", n.ID, "--latest")
	refuse("open", "--meeting", n.ID[:8])
	v := recapView{MeetingID: n.ID, NotePath: n.Path, RecapID: meeting.NewID(), NotesSnapshot: body, Markdown: "## Summary\nSaved only\n## Observations\nNone\n## Questions to follow up\nNone\n## My commitments\nNone\n"}
	v.Path = n.Directory + "/recaps/" + v.RecapID + "/result.json"
	catalogOK(t, meeting.WriteJSON(latest, v))
	if out := must("recap", "show", n.ID, "--json"); !strings.HasPrefix(out, `{"schema_version":1,`) || !strings.Contains(out, "Saved only") || strings.Contains(out, "Private text") {
		t.Fatal(out)
	}
	if out := must("recap", "show", n.ID); strings.TrimSpace(out) != strings.TrimSpace(v.Markdown) {
		t.Fatal(out)
	}
	refuse("recap", "apply", n.ID)
	v.MeetingID = meeting.NewID()
	catalogOK(t, meeting.WriteJSON(latest, v))
	refuse("recap", "show", n.ID)
	v.MeetingID = n.ID
	catalogOK(t, meeting.WriteJSON(latest, v))
	putCatalog(t, n.Path, "wrong marker")
	refuse("open", "--meeting", n.ID)
	refuse("recap", "show", n.ID)
	putCatalog(t, n.Path, body)
	// Plain open follows linked roots, but historical actions must not.
	linked := n
	alias := p.home + "/linked-root"
	catalogOK(t, os.Symlink(p.home, alias))
	linked.Path = filepath.Join(alias, filepath.Base(n.Path))
	catalogOK(t, saveMeeting(p, linked))
	for _, args := range [][]string{{"open", "--meeting", n.ID}, {"recap", "show", n.ID}, {"recap", "apply", n.ID}} {
		if out, err := run(args...); err == nil || !strings.Contains(out, "note_path_invalid") {
			t.Fatal(args, err, out)
		}
	}
	catalogOK(t, saveMeeting(p, n))
	must("quick")
	active := awaitStatus(t, p, func(s status) bool { return s.State == "recording" })
	if active.MeetingID == n.ID || active.Note == nil {
		t.Fatal(active)
	}
	nvim, err := exec.LookPath("nvim")
	catalogOK(t, err)
	root, err := filepath.Abs("../..")
	catalogOK(t, err)
	socket := p.home + "/e-fixture.sock"
	editor := exec.Command(nvim, "--clean", "--headless", "-n", "-i", "NONE", "--listen", socket, "--cmd", `lua vim.opt.runtimepath:prepend(vim.env.FIXTURE_ROOT); require("trailmix.recap").setup({recap_on_stop=false})`, n.Path)
	editor.Dir = p.home
	editor.Env = []string{"HOME=" + p.home, "TRAILMIX_HOME=" + p.home, "FIXTURE_ROOT=" + root, "PATH=" + bin}
	catalogOK(t, editor.Start())
	t.Cleanup(func() { _ = editor.Process.Kill(); _ = editor.Wait() })
	rpc := func(expr string) string {
		t.Helper()
		cmd := exec.Command(nvim, "--server", socket, "--remote-expr", expr)
		cmd.Env = editor.Env
		cmd.Dir = p.home
		out, e := cmd.CombinedOutput()
		if e != nil {
			t.Fatal(e, string(out))
		}
		return strings.TrimSpace(string(out))
	}
	for deadline := time.Now().Add(3 * time.Second); ; {
		if _, e := os.Stat(socket); e == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no socket")
		}
		time.Sleep(10 * time.Millisecond)
	}
	for deadline := time.Now().Add(3 * time.Second); rpc("v:vim_did_enter") != "1"; {
		if time.Now().After(deadline) {
			t.Fatal("editor not ready")
		}
		time.Sleep(10 * time.Millisecond)
	}
	putCatalog(t, bin+"nvim", `#!/bin/sh
case "$4" in
 *restore_saved*)
   if [ -f "$HOME/change" ]; then
     "`+nvim+`" --server "$2" --remote-expr "setbufline(1, 6, 'Changed during restore')" >/dev/null 2>&1 || exit 1
   fi
   if [ -f "$HOME/replace" ]; then
     /bin/mv "$HOME/replace" "$HOME/recordings/one/recaps/latest.json" || exit 1
   fi;;
esac
exec "`+nvim+`" "$@"
`)
	pane := fmt.Sprintf("%s\t$1:@1\t%%1\t%s\t%s\t0\tnvim\t%s\t%d", n.Session, n.ID, n.Path, socket, editor.Process.Pid)
	putCatalog(t, p.home+"/pane", pane)
	putCatalog(t, bin+"tmux", `#!/bin/sh
case "$1:$2" in
 -N:list-panes)
   if [ -f "$HOME/hold" ]; then
     : > "$HOME/opening"
     while [ -f "$HOME/hold" ]; do /bin/sleep 0.01; done
   fi
   /bin/cat "$HOME/pane";;
 -N:list-clients) printf 'fixture\t1\t1\t0\t0\tfixture\n';;
 select-pane:*|switch-client:*) exit 0;;
 *) exit 1;;
esac
`)
	var selected meetingNote
	catalogOK(t, json.Unmarshal([]byte(must("open", "--meeting", n.ID)), &selected))
	if selected.ID != n.ID || selected.Path != n.Path {
		t.Fatal(selected)
	}
	rpc(`execute('call append(line("$"), "Unsaved rough")')`)
	rpc(`execute('hide enew')`)
	lines := func() string { return rpc(`json_encode(getbufline(1,1,'$'))`) }
	before := lines()
	if !strings.Contains(before, "Unsaved rough") {
		t.Fatal(before)
	}
	rpc(`setbufvar(1,'trailmix_recap_swap_pending',1)`)
	refuse("recap", "apply", n.ID)
	rpc(`luaeval('vim.api.nvim_buf_del_var(1, "trailmix_recap_swap_pending")')`)
	putCatalog(t, p.home+"/pane", pane+"\n"+pane)
	refuse("recap", "apply", n.ID)
	refuse("open", "--meeting", n.ID)
	putCatalog(t, p.home+"/pane", pane)
	catalogOK(t, os.Rename(n.Path, n.Path+".moved"))
	refuse("recap", "apply", n.ID)
	catalogOK(t, os.Rename(n.Path+".moved", n.Path))
	// Interrupt after both conflict scans, just before the final RPC.
	replacement := v
	replacement.Markdown += "New result\n"
	catalogOK(t, meeting.WriteJSON(p.home+"/replace", replacement))
	refuse("recap", "apply", n.ID)
	assertTitleAbsent(t, p.home+"/replace")
	catalogOK(t, meeting.WriteJSON(latest, v))
	putCatalog(t, p.home+"/change", "")
	refuse("recap", "apply", n.ID)
	catalogOK(t, os.Remove(p.home+"/change"))
	if !strings.Contains(lines(), "Changed during restore") || strings.Contains(lines(), "Saved only") {
		t.Fatal(lines())
	}
	rpc(`setbufline(1,6,'Private text')`)
	if lines() != before {
		t.Fatal("refusal edited buffer")
	}
	if out := must("recap", "apply", n.ID); !strings.Contains(out, `"applied":true`) {
		t.Fatal(out)
	}
	if after := lines(); !strings.Contains(after, "Saved only") || !strings.Contains(after, "Unsaved rough") || rpc(`bufnr('%')`) == "1" {
		t.Fatal(after)
	}
	rpc(`execute('hide buffer 1')`)
	rpc(`execute('undo')`)
	if lines() != before || string(readTitleTest(t, n.Path)) != body {
		t.Fatal("undo or file changed", lines())
	}
	if out := must("status"); !strings.Contains(out, active.MeetingID) {
		t.Fatal(out)
	}
	// Hold the actual navigation guard during a pane query. Concurrent
	// editor selection must fail fast, but not preparation or capture control.
	putCatalog(t, p.home+"/hold", "")
	done := make(chan string, 1)
	go func() {
		out, err := run("open", "--meeting", n.ID)
		if err != nil {
			done <- out + err.Error()
			return
		}
		done <- ""
	}()
	for deadline := time.Now().Add(3 * time.Second); ; {
		if _, err := os.Stat(p.home + "/opening"); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("navigation did not reach barrier")
		}
		time.Sleep(10 * time.Millisecond)
	}
	prepared := preparation{ID: meeting.NewID()}
	must("new", "Next", "--request-id", prepared.ID)
	if out, err := run("open", "--meeting", prepared.ID); err == nil || !strings.Contains(out, "meeting navigation busy") {
		t.Fatal(out, err)
	}
	must("stop")
	if out, err := run("start", "--meeting", prepared.ID); err == nil || !strings.Contains(out, "meeting navigation busy") {
		t.Fatal(out, err)
	}
	if s := awaitStatus(t, p, func(s status) bool { return s.State == "recording" }); s.MeetingID != prepared.ID {
		t.Fatal(s)
	}
	must("stop")
	catalogOK(t, os.Remove(p.home+"/hold"))
	if failure := <-done; failure != "" {
		t.Fatal(failure)
	}
	assertTitleAbsent(t, p.home+"/assistant")
}

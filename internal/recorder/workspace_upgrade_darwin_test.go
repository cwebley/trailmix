package recorder

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cwebley/trailmix/internal/meeting"
	"github.com/cwebley/trailmix/internal/navigation"
	"github.com/cwebley/trailmix/internal/settings"
)

// Both background gates stay at their installed defaults. A fake writer
// remains controllable even when Record cannot prepare either editor.
func TestWorkspaceManualRex(t *testing.T) {
	f := newRexLab(t)
	for i := 0; i < 2; i++ {
		n := f.note("2020-01-02")
		before := catalogTree(t, n.Path)
		s := testWriter()
		s.identity.MeetingID, s.status.MeetingID, s.status.Note = n.ID, n.ID, &n
		closePeer := controlPeer(t, f.p, s.handleControl)
		err := workspace(f.p, "start")
		if err == nil || !strings.Contains(err.Error(), "capture remains recording") || !strings.Contains(err.Error(), "open --meeting "+n.ID) || f.created != i || catalogTree(t, n.Path) != before {
			t.Fatal("Record did not retain note and writer without launching", err)
		}
		catalogOK(t, workspace(f.p, "open"))
		if f.created != i+1 || f.view != "foreign" || f.record(n).State != "verified" || catalogTree(t, n.Path) != before {
			t.Fatal("manual Open changed view or note")
		}
		if got := exchangeControl(f.p.socket, &s.identity, controlTimeout); got.Result != "accepted" {
			t.Fatal(got)
		}
		closePeer()
	}
}

// Use a fresh installation per scenario with separate notes and private state.
func TestWorkspaceUpgrade(t *testing.T) {
	for _, scenario := range []string{"original-without-tmux", "later-dirty-tmux"} {
		t.Run(scenario, func(t *testing.T) {
			dirty := scenario == "later-dirty-tmux"
			var tmux string
			if dirty {
				var err error
				tmux, err = exec.LookPath("tmux")
				if err != nil {
					t.Skip("tmux not installed")
				}
			}
			f := newRexLab(t)
			root := f.p.home
			home := root + "/state"
			f.p.home, f.p.socket = home, home+"/recorder.sock"
			t.Setenv("TRAILMIX_HOME", home)
			notes, err := filepath.EvalSymlinks(t.TempDir())
			catalogOK(t, err)
			const id, day = "11111111111111111111111111111111", "2020-01-02"
			path := notes + "/" + day + "/09-45-00.md"
			dir := home + "/recordings/old"
			assoc := home + "/meetings/" + id + ".json"
			config := os.Getenv("XDG_CONFIG_HOME") + "/trailmix/settings.json"
			putCatalog(t, config, fmt.Sprintf(`{"notes_root":%q,"recap":{"enabled":false,"auto_name":false}}`, notes))
			putCatalog(t, path, "<!-- trailmix: meeting "+id+" -->\nsaved\n")
			extra, format := "", ""
			if dirty {
				extra = `,"title":"Later","started_at":"2020-01-02T09:45:00Z"`
				format = `,"recording_format_version":2,"transcription_pin_required":true`
				putCatalog(t, dir+"/recording-format.json", `{"meeting_id":"`+id+`"`+format+`}`)
				putCatalog(t, dir+"/meeting.json", `{"id":"`+id+`"}`)
			}
			putCatalog(t, assoc, fmt.Sprintf(`{"id":%q,"path":%q,"date":%q,"session":"trailmix-2020-01-02","window":"09:45","directory":%q%s}`, id, path, day, dir, extra))
			putCatalog(t, dir+"/transcription/meeting.json", `{"id":"`+id+`","segmentation_version":1}`)
			putCatalog(t, dir+"/transcription/status.json", `{"meeting_id":"`+id+`","state":"complete"}`)
			putCatalog(t, dir+"/session.json", fmt.Sprintf(`{"meeting_id":%q,"state":"stopped","directory":%q,"started_at":"2020-01-02T09:45:00Z"%s}`, id, dir, format))
			putCatalog(t, dir+"/transcription-pin.json", `{"version":1,"meeting_id":"`+id+`","backend":"openai","model":"gpt-live-transcribe","segmentation_version":1}`)
			v := recapView{MeetingID: id, NotePath: path, RecapID: "22222222222222222222222222222222", Markdown: "## Summary\nSaved only\n"}
			v.Path = dir + "/recaps/" + v.RecapID + "/result.json"
			catalogOK(t, os.MkdirAll(filepath.Dir(v.Path), 0700))
			catalogOK(t, meeting.WriteJSON(v.Path, v))
			catalogOK(t, meeting.WriteJSON(dir+"/recaps/latest.json", v))

			// Browse the old installation before opting in. Neither picker opens a note.
			before := catalogTree(t, root) + catalogTree(t, notes)
			plan, err := planWorkspace(paths{home: home})
			catalogOK(t, err)
			report, err := (catalogQuery{home: home}).discover()
			catalogOK(t, err)
			selected, err := chooseMeeting(report, strings.NewReader("1\n"), io.Discard)
			catalogOK(t, err)
			panel := browseMeetings(home, time.Now(), true)
			if plan.rexPreferred || f.created != 0 || before != catalogTree(t, root)+catalogTree(t, notes) {
				t.Fatal("browsing changed installation")
			}
			if report.Partial || selected != id || (*report.Meetings)[0].Recording != "present" || len(panel.Recent) != 1 || panel.Recent[0].ID != id {
				t.Fatal(report, panel)
			}
			n, _, err := historicalNote(home, id)
			catalogOK(t, err)
			if n.Path != path || n.Date != day || n.Directory != dir {
				t.Fatal(n)
			}
			history := func() string {
				return catalogTree(t, notes) + catalogTree(t, home+"/recordings") + catalogTree(t, assoc)
			}
			original := history()
			var closeEditor func()
			if dirty {
				closeEditor = dirtyUpgradePane(t, f, tmux, n)
			}
			proposal, err := settings.Propose(settings.Edit{Key: "workspace.backend", Value: "rex"})
			catalogOK(t, err)
			catalogOK(t, proposal.Apply())
			// Do not let the injected adapter force the preference.
			f.p.workspaceAdapter.preferred = false
			plan, err = planWorkspace(f.p)
			catalogOK(t, err)
			if !plan.rexPreferred || plan.cfg.NotesRoot != notes {
				t.Fatal("lost preference or notes root")
			}
			if dirty {
				catalogOK(t, openHistorical(f.p, id))
				if f.created != 0 || f.record(n).State != "" {
					t.Fatal("replaced dirty pane")
				}
				closeEditor()
			}
			catalogOK(t, openHistorical(f.p, id))
			catalogOK(t, openHistorical(f.p, id))
			r := f.record(n)
			if f.created != 1 || r.State != "verified" || r.ID != id || r.Path != path || r.Day != day || f.labels[r.Owner.Session] != "trailmix-"+day || f.view != "foreign" {
				t.Fatal(r)
			}
			f.lua(r, fmt.Sprintf(`assert(a.nvim_buf_get_name(0)==%q and a.nvim_buf_get_lines(0,1,2,false)[1]=="saved")`, path))
			stored, err := meeting.Read(dir)
			catalogOK(t, err)
			saved, err := selectSaved(home, id)
			catalogOK(t, err)
			if stored != id || saved.view != v || history() != original {
				t.Fatal("history changed during upgrade")
			}
			for base, want := range map[string][]string{
				home:               {"meetings", "recordings", r.file(), filepath.Base(r.RPC)},
				home + "/meetings": {id + ".json", id + ".artifacts.lock"},
			} {
				entries, err := os.ReadDir(base)
				catalogOK(t, err)
				if len(entries) != len(want) {
					t.Fatal(entries)
				}
				for _, name := range want {
					_, err := os.Lstat(filepath.Join(base, name))
					catalogOK(t, err)
				}
			}
		})
	}
}

func upgradeCommand(ctx context.Context, program string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.WaitDelay = 250 * time.Millisecond
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), errors.Join(err, ctx.Err())
}

func TestUpgradeStalledTool(t *testing.T) {
	tool := t.TempDir() + "/stalled"
	putCatalog(t, tool, "#!/bin/sh\nexec /bin/sleep 30\n")
	catalogOK(t, os.Chmod(tool, 0700))
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := upgradeCommand(ctx, tool); !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 3*time.Second {
		t.Fatal("fixture command did not time out promptly", err)
	}
}

// Pin every tmux call to a disposable server. Keep another session alive so
// closure means the pane disappeared on the same server, not a lookup failure.
func dirtyUpgradePane(t *testing.T, f *rexLab, tmux string, n meetingNote) func() {
	root := os.Getenv("HOME")
	t.Setenv("TMUX", "")
	t.Setenv("TMUX_PANE", "")
	t.Setenv("TRAILMIX_TMUX_CLIENT", "")
	t.Setenv("TMUX_TMPDIR", root)
	// root/nvim is the fixture executable, not a swap directory.
	t.Setenv("XDG_STATE_HOME", root+"/editor-state")
	socket := root + "/tmux.sock"
	wrapper := root + "/tmux"
	// The executable path must survive shell metacharacters literally.
	tool := root + "/private $HOME $(false) tmux"
	catalogOK(t, os.Symlink(tmux, tool))
	t.Setenv("FIXTURE_TMUX", tool)
	t.Setenv("FIXTURE_SOCKET", socket)
	putCatalog(t, wrapper, "#!/bin/sh\nexec \"$FIXTURE_TMUX\" -S \"$FIXTURE_SOCKET\" -f /dev/null \"$@\"\n")
	catalogOK(t, os.Chmod(wrapper, 0700))
	run := func(args ...string) string {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
		defer cancel()
		out, err := upgradeCommand(ctx, wrapper, args...)
		if err != nil {
			t.Fatal(args, err, out)
		}
		return out
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		if _, err := os.Stat(socket); os.IsNotExist(err) {
			return
		}
		if out, err := upgradeCommand(ctx, tmux, "-S", socket, "kill-server"); err != nil {
			t.Error("private server cleanup", err, out)
		}
	})
	run("new-session", "-d", "-s", "other", "/bin/sleep", "90")
	if got := run("display-message", "-p", "#{socket_path}"); got != socket {
		t.Fatal("wrong private socket", got)
	}
	rpc := f.p.home + "/e-old.sock"
	pane := run("new-session", "-d", "-P", "-F", "#{pane_id}", "-s", n.Session, f.x.nvim, "--clean", "-n", "-i", "NONE", "--listen", rpc, n.Path)
	for key, value := range map[string]string{"@trailmix_editor": rpc, "@trailmix_note": n.Path, "@trailmix_meeting": n.ID} {
		run("set-option", "-p", "-t", pane, key, value)
	}
	await := func(ready func(context.Context) bool) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
		defer cancel()
		for !ready(ctx) {
			select {
			case <-ctx.Done():
				t.Fatal("private editor transition timed out")
			case <-time.After(10 * time.Millisecond):
			}
		}
	}
	await(func(ctx context.Context) bool {
		if _, err := os.Stat(rpc); err != nil {
			return false
		}
		out, err := upgradeCommand(ctx, f.x.nvim, "--server", rpc, "--remote-expr", "v:vim_did_enter && empty(state('x'))")
		return err == nil && out == "1"
	})
	r := rexRecord{rexAttempt: rexAttempt{RPC: rpc}}
	f.lua(r, `a.nvim_buf_set_lines(0,1,2,false,{"unsaved"})`)
	f.p.workspaceAdapter.tmuxOwner = func(note navigation.Target) (func() error, error) {
		return navigation.TmuxOwner(f.p.home, note, func() bool { return true })
	}
	return func() {
		f.lua(r, `assert(vim.bo.modified and a.nvim_buf_get_lines(0,1,2,false)[1]=="unsaved");vim.cmd("undo");assert(not vim.bo.modified);vim.schedule(function() vim.cmd("quit") end)`)
		await(func(ctx context.Context) bool {
			out, err := upgradeCommand(ctx, wrapper, "list-panes", "-a", "-F", "#{session_name}")
			return err == nil && out == "other"
		})
	}
}

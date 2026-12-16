package navigation

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Exercise just the final RPC with a fixture process instead of tmux.
func (n Navigator) displayNote(note Target, socket string, pid, buffer int) error {
	var err error
	n.canonical, err = filepath.EvalSymlinks(note.Path)
	if err != nil {
		return err
	}
	_, evidence, err := recapEditorSockets(n.home)
	if err != nil {
		return err
	}
	return n.showPinned(note, socket, RestoreTarget{pid: pid, buffer: buffer, evidence: evidence, peers: "{}"})
}

func TestManagedEditor(t *testing.T) {
	nvim, err := exec.LookPath("nvim")
	if err != nil {
		t.Skip("Neovim unavailable")
	}
	home, err := os.MkdirTemp("/tmp", "tm21-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	n := &Navigator{home: home, nvim: nvim}
	note := Target{ID: "0123456789abcdef0123456789abcdef", Path: home + "/meeting's note.md", Session: "fixture"}
	body := "<!-- trailmix: meeting " + note.ID + " -->\n# Saved\n"
	write := func(path, data string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(note.Path, body)
	write(home+"/other", "Other\n")
	socket := home + "/e-fixture.sock"
	start := func(server string) *exec.Cmd {
		t.Helper()
		cmd := exec.Command(nvim, "--clean", "--headless", "-n", "-i", "NONE", "--listen", server, "--", note.Path)
		cmd.Dir = home
		cmd.Env = []string{"HOME=" + home, "TRAILMIX_HOME=" + home, "PATH=/usr/bin:/bin", "LANG=en_US.UTF-8"}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
		if err := n.waitEditor(server); err != nil {
			t.Fatal(err)
		}
		return cmd
	}
	server := start(socket)
	pid := strconv.Itoa(server.Process.Pid)
	pane := fmt.Sprintf("fixture\t$1:@2\t%%3\t%s\t%s\t0\tnvim\t%s\t%s", note.ID, note.Path, socket, pid)
	lua := func(code string) {
		t.Helper()
		out, err := run(nvim, "--server", socket, "--remote-expr", `luaeval('(function() local a=vim.api; `+strings.ReplaceAll(code, "'", "''")+`; return "ok" end)()')`)
		if err != nil || out != "ok" {
			t.Fatalf("%s: %q %v", code, out, err)
		}
	}
	blocked := func(panes string) {
		t.Helper()
		if _, err := n.inspectPanes(note, panes, "nvim"); err == nil {
			t.Fatal("unsafe editor selection or launch allowed")
		}
	}
	lua(`_G.note = a.nvim_get_current_buf(); _G.first = a.nvim_get_current_win()
    a.nvim_buf_set_lines(note,1,2,false,{"# Dirty"}); vim.cmd("tabnew other")
    _G.other = a.nvim_get_current_buf(); _G.second = a.nvim_get_current_win()
    a.nvim_buf_set_lines(other,0,1,false,{"Other dirty"}); vim.o.hidden=false; vim.o.autowriteall=true`)
	blocked("") // Managed socket alone does not establish containment.
	blocked(strings.TrimSuffix(pane, pid) + "2147483647")
	if _, err := n.inspectPanes(note, pane, "nvim"); err != nil {
		t.Fatal(err)
	}
	show := func() {
		t.Helper()
		if err := n.displayNote(note, socket, server.Process.Pid, 0); err != nil {
			t.Fatal(err)
		}
	}
	show()
	lua(`assert(a.nvim_get_current_win()==first); vim.cmd("hide enew"); a.nvim_set_current_win(second)`)
	show()
	lua(`assert(a.nvim_get_current_win()==second and a.nvim_get_current_buf()==note)
    assert(vim.bo[note].modified and vim.bo[other].modified)
    assert(vim.deep_equal(a.nvim_buf_get_lines(other,0,-1,false),{"Other dirty"}))
    assert(vim.deep_equal(a.nvim_buf_get_lines(note,0,-1,false),{"<!-- trailmix: meeting 0123456789abcdef0123456789abcdef -->","# Dirty"}))
    vim.cmd("silent undo"); assert(not vim.bo[note].modified and a.nvim_buf_get_lines(note,1,2,false)[1] == "# Saved")
    vim.cmd("hide enew"); vim.b.trailmix_kind="answers"; _G.panel=a.nvim_get_current_buf()
    _G.float=a.nvim_open_win(a.nvim_create_buf(false,true),true,{relative="editor",width=5,height=1,row=1,col=1})`)
	if err := n.displayNote(note, socket, server.Process.Pid, 0); err == nil {
		t.Fatal("only panel and float available")
	}
	lua(`assert(a.nvim_get_current_win()==float and a.nvim_win_get_buf(second)==panel)
    a.nvim_win_close(float,true); vim.b.trailmix_kind=nil; vim.b[note].trailmix_recap_swap_pending=true`)
	blocked(pane)
	if err := n.displayNote(note, socket, server.Process.Pid, 0); err == nil {
		t.Fatal("pending swap accepted")
	}
	lua(`vim.b[note].trailmix_recap_swap_pending=nil; a.nvim_buf_set_lines(note,-1,-1,false,{a.nvim_buf_get_lines(note,0,1,false)[1]})`)
	blocked(pane)
	if err := n.displayNote(note, socket, server.Process.Pid, 0); err == nil {
		t.Fatal("duplicate marker accepted")
	}
	lua(`a.nvim_buf_set_lines(note,-2,-1,false,{}); assert(a.nvim_get_current_buf()==panel)`)
	for path, want := range map[string]string{note.Path: body, home + "/other": "Other\n"} {
		if data, err := os.ReadFile(path); err != nil || string(data) != want {
			t.Fatalf("disk changed: %s %q %v", path, data, err)
		}
	}
	registry := home + "/recap-editors"
	if err := os.Mkdir(registry, 0700); err != nil {
		t.Fatal(err)
	}
	register := func(server string, pid int) {
		data, _ := json.Marshal(recapEditorRegistration{PID: pid, Socket: server})
		write(filepath.Join(registry, strconv.Itoa(pid)+".json"), string(data))
	}
	// A second listener on this process is registration evidence, never a
	// competing editor or a substitute for the tagged endpoint.
	lua(`assert(vim.fn.serverstart(vim.env.HOME.."/alias.sock") ~= "")`)
	register(home+"/alias.sock", server.Process.Pid)
	for i := 0; i < 5; i++ {
		match, err := n.inspectPanes(note, pane, "nvim")
		if err != nil || match.editor.socket != socket || match.editor.buffer != 1 {
			t.Fatal(match, err)
		}
	}
	// Change the note between queries to two sockets on the same PID.
	wrapper := home + "/nvim"
	write(wrapper, fmt.Sprintf(`#!/bin/sh
case "$4" in
 *"'inspect'"*|*"'snapshot'"*)
 if [ -e %[1]s/first ]; then
   "%[2]s" --server "$2" --remote-expr "setbufline(1,2,'# Changed between reads')" >/dev/null 2>&1 || exit 1
 else : > %[1]s/first; fi;;
esac
exec "%[2]s" "$@"
`, home, nvim))
	if err := os.Chmod(wrapper, 0700); err != nil {
		t.Fatal(err)
	}
	n.nvim = wrapper
	blocked(pane)
	n.nvim = nvim
	lua(`assert(a.nvim_buf_get_lines(note,1,2,false)[1]=="# Changed between reads"); a.nvim_buf_call(note,function() vim.cmd("silent undo") end)`)
	unrelated := Target{ID: "unrelated", Path: home + "/unrelated.md", Session: "fixture"}
	for _, endpoint := range []string{"", socket} {
		foreign := fmt.Sprintf("fixture\t$1:@2\t%%3\t%s\t%s\t0\tnvim\t%s\t2147483647", note.ID, note.Path, endpoint)
		if _, err := n.inspectPanes(unrelated, foreign, "nvim"); err == nil {
			t.Fatal("unverified clear response allowed launch")
		}
		if err := n.checkManagedTitleSockets(unrelated, []titlePane{{id: note.ID, path: note.Path, dead: "0", socket: endpoint, pid: "2147483647"}}); err == nil {
			t.Fatal("unverified clear response allowed rename")
		}
	}
	sidecar := strings.TrimSuffix(note.Path, ".md") + ".answers.md"
	write(sidecar, "Saved answers\n")
	if err := os.Symlink(sidecar, home+"/alias.md"); err != nil {
		t.Fatal(err)
	}
	lua(`vim.cmd("hide edit alias.md"); _G.answers=a.nvim_get_current_buf()`)
	for i := 0; i < 2; i++ {
		state, err := RecapEditors(home, note)
		if err != nil || state.Loaded != 1 || state.Conflict {
			t.Fatal(state, err)
		}
		if err := n.displayNote(note, socket, server.Process.Pid, 0); err == nil {
			t.Fatal("sidecar window replaced")
		}
		lua(`assert(a.nvim_get_current_buf()==answers); a.nvim_buf_set_lines(answers,0,1,false,{a.nvim_buf_get_lines(note,0,1,false)[1]})`)
	}
	write(home+"/different.transcript.md", "Unrelated transcript\n")
	if err := os.Symlink(home+"/different.transcript.md", home+"/another.md"); err != nil {
		t.Fatal(err)
	}
	lua(`vim.o.autowriteall=false; vim.cmd("hide edit another.md"); _G.transcript=a.nvim_get_current_buf()`)
	if err := n.displayNote(note, socket, server.Process.Pid, 0); err == nil {
		t.Fatal("unrelated sidecar replaced")
	}
	lua(`assert(a.nvim_get_current_win()==second and a.nvim_get_current_buf()==transcript and not vim.bo.modified); vim.cmd("hide enew")`)
	if data, err := os.ReadFile(home + "/different.transcript.md"); err != nil || string(data) != "Unrelated transcript\n" {
		t.Fatal("sidecar changed")
	}

	show()
	// Preserve a real swap header as a second recovery file. The current
	// swap is safe; the second one must block even a plugin-free reload.
	lua(`vim.opt.directory={"."}; vim.o.updatecount=200; vim.bo.swapfile=true; vim.cmd("silent preserve")`)
	show()
	active := home + "/." + filepath.Base(note.Path) + ".swp"
	if err := os.Rename(active, home+"/active"); err != nil {
		t.Fatal(err)
	}
	write(active, "not this buffer's swap")
	if err := n.displayNote(note, socket, server.Process.Pid, 0); err == nil {
		t.Fatal("replaced active swap accepted")
	}
	if data, err := os.ReadFile(active); err != nil || string(data) != "not this buffer's swap" {
		t.Fatal("replacement changed")
	}
	if err := os.Rename(home+"/active", active); err != nil {
		t.Fatal(err)
	}
	lua(`local swap=vim.fn.swapname(note); assert(vim.uv.fs_copyfile(swap,swap:sub(1,-2).."o"))`)
	swap := home + "/." + filepath.Base(note.Path) + ".swo"
	recovery, err := os.ReadFile(swap)
	if err != nil || len(recovery) == 0 {
		t.Fatal(err)
	}
	blocked(pane)
	if err := n.displayNote(note, socket, server.Process.Pid, 0); err == nil {
		t.Fatal("recovery allowed loaded note")
	}
	lua(`vim.bo.swapfile=false; vim.cmd("silent undo"); vim.cmd("silent undo"); vim.cmd("hide enew"); vim.cmd("bunload "..note)`)
	if err := n.displayNote(note, socket, server.Process.Pid, 0); err == nil {
		t.Fatal("recovery allowed unloaded note")
	}
	lua(`assert(not a.nvim_buf_is_loaded(note))`)
	if data, err := os.ReadFile(swap); err != nil || string(data) != string(recovery) {
		t.Fatal("recovery file changed")
	}
	if data, err := os.ReadFile(note.Path); err != nil || string(data) != body {
		t.Fatal("note changed")
	}
	if err := os.Rename(swap, home+"/backup"); err != nil {
		t.Fatal(err)
	}
	lua(`vim.b[note].trailmix_recap_original_swap=vim.env.HOME.."/backup"
    a.nvim_create_autocmd("BufReadPost",{buffer=note,callback=function() _G.early_read=true end})`)
	if err := n.displayNote(note, socket, server.Process.Pid, 0); err == nil {
		t.Fatal("unloaded recovery ignored")
	}
	lua(`assert(not early_read and not a.nvim_buf_is_loaded(note))`)
	if data, err := os.ReadFile(home + "/backup"); err != nil || string(data) != string(recovery) {
		t.Fatal("old recovery changed")
	}
	lua(`vim.cmd("bwipeout "..note)
    a.nvim_create_autocmd("BufNew",{once=true,callback=function(ev)
      _G.late=ev.buf
      assert(vim.uv.fs_copyfile(vim.env.HOME.."/backup",vim.env.HOME.."/.meeting's note.md.swo"))
    end})`)
	if err := n.displayNote(note, socket, server.Process.Pid, 0); err == nil {
		t.Fatal("late recovery allowed load")
	}
	lua(`assert(late and not a.nvim_buf_is_loaded(late))`)
	if data, err := os.ReadFile(swap); err != nil || string(data) != string(recovery) {
		t.Fatal("late swap changed")
	}
	if err := os.Remove(swap); err != nil {
		t.Fatal(err)
	}
	lua(`vim.cmd("bwipeout "..late)
    _G.rival=a.nvim_create_buf(true,false)
    a.nvim_create_autocmd("BufNew",{once=true,callback=function(ev)
      _G.late=ev.buf
      a.nvim_create_autocmd("BufReadPost",{buffer=late,callback=function() _G.read=true end})
      a.nvim_buf_set_lines(rival,0,-1,false,{"<!-- trailmix: meeting 0123456789abcdef0123456789abcdef -->"})
    end})`)
	if err := n.displayNote(note, socket, server.Process.Pid, 0); err == nil {
		t.Fatal("late copy allowed load")
	}
	lua(`assert(not _G.read and not a.nvim_buf_is_loaded(late)); a.nvim_buf_set_lines(rival,0,-1,false,{"unrelated"})`)
	if data, err := os.ReadFile(note.Path); err != nil || string(data) != body {
		t.Fatal("note changed")
	}
	show()
	lua(`vim.o.autoread=true; _G.ar=vim.fn.getbufvar(late,"&l:autoread")
    _G.tick=a.nvim_buf_get_changedtick(late); _G.seq=vim.fn.undotree().seq_cur
    vim.cmd("hide enew")`)
	write(note.Path, body+"Changed externally\n")
	show()
	lua(`assert(a.nvim_get_current_buf()==late and not vim.bo.modified)
    assert(a.nvim_buf_get_changedtick(late)==tick and vim.fn.undotree().seq_cur==seq)
    assert(vim.fn.getbufvar(late,"&l:autoread")==ar and a.nvim_buf_line_count(late)==2)`)
	write(note.Path, body)
	fifo := home + "/." + filepath.Base(note.Path) + ".swn"
	if err := syscall.Mkfifo(fifo, 0600); err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	if err := n.displayNote(note, socket, server.Process.Pid, 0); err == nil || time.Since(started) > 2*time.Second {
		t.Fatal("swap FIFO did not fail promptly", err)
	}
	lua(`assert(a.nvim_get_current_buf()==late)`)
	if err := os.Remove(fifo); err != nil {
		t.Fatal(err)
	}
	stale := home + "/e-stale.sock"
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: stale, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	listener.SetUnlinkOnClose(false)
	listener.Close()
	if _, err := n.inspectPanes(note, pane, "nvim"); err == nil || !strings.Contains(err.Error(), stale) || !strings.Contains(err.Error(), "exited") {
		t.Fatal("missing stale socket recovery", err)
	}
	register(stale, os.Getpid())
	blocked(pane)
	if err := n.checkManagedTitleSockets(note, nil); err == nil {
		t.Fatal("unreachable registration allowed title")
	}
	if err := os.Remove(registry + "/" + strconv.Itoa(os.Getpid()) + ".json"); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(stale); err != nil {
		t.Fatal(err)
	}
	if _, err := n.inspectPanes(note, pane, "nvim"); err != nil {
		t.Fatal(err)
	}
	copySocket := home + "/0-ordinary.sock"
	copyPID := start(copySocket).Process.Pid
	register(copySocket, copyPID)
	blocked(pane)
	// Simulate a second editor picking up the note during startup.
	// The just-created pane is still blank when its tags are re-read.
	lua(`vim.cmd("hide enew"); vim.cmd("bunload "..late)`)
	if _, err := run(nvim, "--server", copySocket, "--remote-expr", "execute('hide enew | bunload 1')"); err != nil {
		t.Fatal(err)
	}
	if _, err := n.inspectPanes(note, pane, "nvim"); err != nil {
		t.Fatal(err)
	}
	n.tmux = home + "/tmux"
	write(home+"/pane", pane)
	write(n.tmux, fmt.Sprintf("#!/bin/sh\n%q --server %q --remote-expr 'bufload(1)' >/dev/null 2>&1 || exit 1\n/bin/cat %q\n", nvim, copySocket, home+"/pane"))
	if err := os.Chmod(n.tmux, 0700); err != nil {
		t.Fatal(err)
	}
	if err := n.confirmPane(note, "$1:@2", "%3", socket, pid); err == nil {
		t.Fatal("loaded a second editor after startup")
	}
	if loaded, err := run(nvim, "--server", copySocket, "--remote-expr", "bufloaded(1)"); err != nil || loaded != "1" {
		t.Fatal(loaded, err)
	}
	lua(`assert(not a.nvim_buf_is_loaded(late))`)
	// Publish a previously unknown editor during an inspection RPC. Even
	// clear responses cannot authorize open or rename from that round.
	reg := filepath.Join(registry, strconv.Itoa(copyPID)+".json")
	write(wrapper, fmt.Sprintf("#!/bin/sh\ncase \"$4\" in *\"'inspect'\"*) if [ -f %q ]; then /bin/mv %q %q || exit 1; fi;; esac\nexec %q \"$@\"\n", home+"/pending", home+"/pending", reg, nvim))
	n.nvim = wrapper
	for _, check := range []func() error{
		func() error { _, err := n.inspectPanes(note, pane, "nvim"); return err },
		func() error { return n.checkManagedTitleSockets(note, nil) },
	} {
		if err := os.Rename(reg, home+"/pending"); err != nil {
			t.Fatal(err)
		}
		if err := check(); err != errEditor {
			t.Fatal("late registration ignored", err)
		}
		if _, err := os.Stat(reg); err != nil {
			t.Fatal(err)
		}
	}
	lua(`assert(not a.nvim_buf_is_loaded(late))`)
	// The first process stays registered but changes its buffer inventory
	// while the next one answers. Discovery alone would still compare equal.
	fresh := Target{ID: "other-meeting", Path: home + "/fresh.md", Session: "another"}
	write(fresh.Path, "<!-- trailmix: meeting other-meeting -->\n")
	write(wrapper, fmt.Sprintf(`#!/bin/sh
if [ "$2" = %q ] && [ ! -f %q ]; then
  "%s" --server %q --remote-expr "bufload(bufadd('fresh.md'))" >/dev/null 2>&1 || exit 1
  : > %q
fi
exec "%s" "$@"
`, socket, home+"/loaded", nvim, copySocket, home+"/loaded", nvim))
	for _, check := range []func() error{
		func() error { _, err := n.inspectPanes(fresh, pane, "nvim"); return err },
		func() error { return n.checkManagedTitleSockets(fresh, nil) },
	} {
		if err := check(); err != errEditor {
			t.Fatal("late buffer transition ignored", err)
		}
		if err := os.Remove(home + "/loaded"); err != nil {
			t.Fatal(err)
		}
		if _, err := run(nvim, "--server", copySocket, "--remote-expr", "execute('bunload ' . bufnr('fresh.md'))"); err != nil {
			t.Fatal(err)
		}
	}
	n.nvim = nvim
	// The endpoint set is stable throughout BufNew. Exercise an ordinary
	// registered editor and a plugin-free managed socket with no record.
	peerRPC := func(expr string) string {
		t.Helper()
		out, err := run(nvim, "--server", copySocket, "--remote-expr", expr)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	peerRPC("execute('bunload 1')")
	managed := home + "/e-peer.sock"
	for _, endpoint := range []string{copySocket, managed} {
		if endpoint == managed {
			if err := os.Remove(reg); err != nil {
				t.Fatal(err)
			}
			peerRPC("serverstart('" + managed + "')")
		}
		lua(fmt.Sprintf(`vim.cmd("bwipeout "..late)
		  a.nvim_create_autocmd("BufNew",{once=true,callback=function(ev)
		    _G.late=ev.buf
		    vim.fn.system({%q,"--server",%q,"--remote-expr","bufload(1)"})
		    assert(vim.v.shell_error==0)
		  end})`, nvim, endpoint))
		match, err := n.inspectPanes(note, pane, "nvim")
		if err != nil {
			t.Fatal(err)
		}
		if n.showPinned(note, socket, match.editor) == nil || peerRPC("bufloaded(1)") != "1" {
			t.Fatal("unchanged endpoint allowed a second load")
		}
		lua(`assert(not a.nvim_buf_is_loaded(late))`)
		peerRPC("execute('bunload 1')")
	}
	// Rebind an alias of the target without changing the discovery names.
	alias := home + "/e-secondary.sock"
	lua(fmt.Sprintf(`assert(vim.fn.serverstart(%q) ~= "")
	  vim.cmd("bwipeout "..late)
	  a.nvim_create_autocmd("BufNew",{once=true,callback=function(ev)
	    _G.late=ev.buf
	    vim.fn.serverstop(%q)
	    vim.fn.system({%q,"--server",%q,"--remote-expr","serverstart('"..%q.."')"})
	    assert(vim.v.shell_error==0)
	  end})`, alias, alias, nvim, copySocket, alias))
	rebound, err := n.inspectPanes(note, pane, "nvim")
	if err != nil {
		t.Fatal(err)
	}
	if n.showPinned(note, socket, rebound.editor) == nil || peerRPC("index(serverlist(), '"+alias+"') >= 0") != "1" {
		t.Fatal("rebound target alias accepted")
	}
	lua(`assert(not a.nvim_buf_is_loaded(late))`)
	peerRPC("serverstop('" + alias + "')")
	// A clear peer must not disable navigation.
	match, err := n.inspectPanes(note, pane, "nvim")
	if err != nil {
		t.Fatal(err)
	}
	if err := n.showPinned(note, socket, match.editor); err != nil {
		t.Fatal(err)
	}
	lua(`assert(a.nvim_get_current_buf()==late); vim.cmd("hide enew"); vim.cmd("bunload "..late)`)
	peerRPC("serverstop('" + managed + "')")
	register(copySocket, copyPID)
	if err := os.Rename(reg, home+"/pending"); err != nil {
		t.Fatal(err)
	}
	lua(fmt.Sprintf(`vim.cmd("bwipeout "..late)
    a.nvim_create_autocmd("BufNew",{once=true,callback=function(ev)
      _G.late=ev.buf
      assert(vim.uv.fs_rename(vim.env.HOME.."/pending",%q))
    end})`, reg))
	if err := n.displayNote(note, socket, server.Process.Pid, 0); err == nil {
		t.Fatal("new registration allowed load")
	}
	lua(`assert(not a.nvim_buf_is_loaded(late))`)
	if _, err := os.Stat(reg); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(note.Path); err != nil || string(data) != body {
		t.Fatal("disk changed")
	}
	if err := os.Symlink(socket, home+"/e-link.sock"); err != nil {
		t.Fatal(err)
	}
	if checkSocket(home+"/e-link.sock") == nil {
		t.Fatal("socket symlink accepted")
	}
}

func TestEditorPrivateFallback(t *testing.T) {
	nvim, err := exec.LookPath("nvim")
	if err != nil {
		t.Skip("Neovim unavailable")
	}
	home, err := os.MkdirTemp("/tmp", "tm21-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(home)
	shared := home + "/shared"
	if err := os.Mkdir(shared, 0700); err != nil {
		t.Fatal(err)
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	note := Target{ID: "0123456789abcdef0123456789abcdef", Path: home + "/meeting.md"}
	if err := os.WriteFile(note.Path, []byte("<!-- trailmix: meeting "+note.ID+" -->\n"), 0600); err != nil {
		t.Fatal(err)
	}
	listener := shared + "/ordinary.sock"
	cmd := exec.Command(nvim, "--clean", "--headless", "-n", "-i", "NONE", "--listen", listener, "--cmd", `lua vim.opt.runtimepath:prepend(vim.env.FIXTURE_ROOT); require('trailmix.recap').setup({recap_on_stop=false})`, note.Path)
	cmd.Dir = home
	cmd.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin", "TRAILMIX_HOME=" + home, "FIXTURE_ROOT=" + root}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	n := Navigator{home: home, nvim: nvim}
	if err := n.waitEditor(listener); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(shared, 0755); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if out, err := run(nvim, "--server", listener, "--remote-expr", `luaeval('require("trailmix.recap_editors").update(true) and 1 or 0')`); err != nil || out != "1" {
			t.Fatal(out, err)
		}
		endpoints, _, err := recapEditorSockets(home)
		private := fmt.Sprintf("%s/e-%d.sock", home, cmd.Process.Pid)
		if err != nil || len(endpoints) != 1 || endpoints[private] != cmd.Process.Pid || checkSocket(private) != nil {
			t.Fatal(endpoints, err)
		}
		if _, err := n.inspectPanes(note, "", "nvim"); err == nil {
			t.Fatal("private fallback lost loaded note")
		}
		if _, err := n.inspectPanes(Target{ID: "other", Path: home + "/other.md"}, "", "nvim"); err != nil {
			t.Fatal(err)
		}
	}
}

func TestEditorRejectsInvalidRegistrationFiles(t *testing.T) {
	home := t.TempDir()
	if err := os.Mkdir(home+"/recap-editors", 0700); err != nil {
		t.Fatal(err)
	}
	n := &Navigator{home: home}
	note := Target{ID: "fixture", Path: home + "/note.md"}
	path := home + "/recap-editors/123.json"
	for _, create := range []func() error{
		func() error { return syscall.Mkfifo(path, 0600) },
		func() error { return os.Symlink(home+"/absent", path) },
		func() error { return os.WriteFile(path, make([]byte, 65537), 0600) },
	} {
		if err := create(); err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		if _, err := n.inspectPanes(note, "", "nvim"); err == nil {
			t.Fatal("invalid registration allowed open")
		}
		if _, err := RecapEditors(home, note); err == nil {
			t.Fatal("invalid registration allowed snapshot")
		}
		if err := n.checkManagedTitleSockets(note, nil); err == nil {
			t.Fatal("invalid registration allowed title")
		}
		if time.Since(start) > time.Second {
			t.Fatal("registration inspection stalled")
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRegisteredHiddenSidecarAlias(t *testing.T) {
	nvim, err := exec.LookPath("nvim")
	if err != nil {
		t.Skip("Neovim unavailable")
	}
	home, err := os.MkdirTemp("/tmp", "tm21-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(home)
	note := Target{ID: "0123456789abcdef0123456789abcdef", Path: home + "/note.md"}
	if err := os.WriteFile(home+"/note.answers.md", []byte("<!-- trailmix: answers "+note.ID+" -->\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(home+"/note.answers.md", home+"/alias.md"); err != nil {
		t.Fatal(err)
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	socket := home + "/ordinary.sock"
	cmd := exec.Command(nvim, "--clean", "--headless", "-n", "-i", "NONE", "--listen", socket,
		"-c", `lua vim.opt.runtimepath:prepend(vim.env.ROOT); vim.cmd("hide enew"); require("trailmix.recap").setup({cli="/usr/bin/false",recap_on_stop=false})`, home+"/alias.md")
	cmd.Dir = home
	cmd.Env = []string{"HOME=" + home, "TRAILMIX_HOME=" + home, "ROOT=" + root, "PATH=/usr/bin:/bin", "LANG=en_US.UTF-8"}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	n := &Navigator{home: home, nvim: nvim}
	if err := n.waitEditor(socket); err != nil {
		t.Fatal(err)
	}
	if err := n.checkManagedTitleSockets(note, nil); err == nil || !strings.Contains(err.Error(), "hidden or clean") {
		t.Fatalf("hidden registered sidecar alias: %v", err)
	}
	// Replace the sidecar with an ordinary main note in this same editor.
	// The endpoint has no e-* socket or managed pane to fall back on.
	if err := os.WriteFile(note.Path, []byte("<!-- trailmix: meeting "+note.ID+" -->\n"), 0600); err != nil {
		t.Fatal(err)
	}
	rpc := func(expr string) {
		t.Helper()
		if out, err := run(nvim, "--server", socket, "--remote-expr", expr); err != nil {
			t.Fatal(err, out)
		}
	}
	rpc(`execute('bwipeout 1 | edit note.md')`)
	rpc(`execute('call setline(1,"Damaged") | setlocal nobuflisted | hide enew')`)
	if _, err := n.inspectPanes(note, "", "nvim"); err == nil {
		t.Fatal("unlisted dirty note allowed open")
	}
	if err := n.checkManagedTitleSockets(note, nil); err == nil {
		t.Fatal("unlisted dirty note allowed rename")
	}
	rpc(`execute('bwipeout! ' . bufnr("note.md"))`)
	if err := n.checkManagedTitleSockets(note, nil); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(home, home+"/linked"); err != nil {
		t.Fatal(err)
	}
	linked := note
	linked.Path = home + "/linked/note.md"
	rpc(`execute('edit note.transcript.md | call setline(1,"Unsaved") | hide enew')`)
	if err := n.checkManagedTitleSockets(linked, nil); err == nil || !strings.Contains(err.Error(), "hidden or clean") {
		t.Fatal("missing sidecar via linked directory", err)
	}
	rpc(`execute('bwipeout! note.transcript.md | edit note.md')`)
	// A dirty unmarked sidecar still belongs in discovery, even without
	// a completed title/status lookup or a loaded main note.
	rpc(`execute('edit alias.md | call setline(1,"Unmarked") | hide enew | bwipeout note.md')`)
	rpc(`luaeval('require("trailmix.recap").setup({cli="/usr/bin/false",recap_on_stop=false})')`)
	if err := n.checkManagedTitleSockets(note, nil); err == nil || !strings.Contains(err.Error(), "hidden or clean") {
		t.Fatal("unmarked sidecar hidden", err)
	}
	rpc(`execute('bwipeout! alias.md')`)
	if err := n.checkManagedTitleSockets(note, nil); err != nil {
		t.Fatal(err)
	}
	rpc(`execute('edit note.md')`)
	if state, err := RecapEditors(home, note); err != nil || state.Loaded != 1 || state.Conflict {
		t.Fatal(state, err)
	}
	rpc(`execute('call append(1, getline(1)) | doautocmd TextChanged')`)
	if state, err := RecapEditors(home, note); err != nil || !state.Conflict || state.Notes != nil {
		t.Fatal(state, err)
	}
	if _, err := n.inspectPanes(note, "", "nvim"); err == nil {
		t.Fatal("lost registration allowed launch")
	}
	if err := n.checkManagedTitleSockets(note, nil); err == nil {
		t.Fatal("lost registration allowed rename")
	}
	rpc(`execute('bwipeout!')`)
	if err := n.checkManagedTitleSockets(note, nil); err != nil {
		t.Fatal(err)
	}
	rpc(`execute('edit note.md | call append(1, getline(1)) | hide enew')`)
	if state, err := RecapEditors(home, note); err != nil || !state.Conflict || state.Notes != nil {
		t.Fatal(state, err)
	}
	if _, err := n.inspectPanes(note, "", "nvim"); err == nil {
		t.Fatal("early duplicate allowed launch")
	}
	if err := n.checkManagedTitleSockets(note, nil); err == nil {
		t.Fatal("early duplicate allowed rename")
	}
	rpc(`execute('bwipeout! note.md')`)
	for _, setup := range []string{
		`vim.cmd("noautocmd edit note.md"); vim.fn.setline(1,vim.fn.getline(1):sub(5)); plugin.setup(opts)`,
		`vim.api.nvim_create_autocmd("BufReadPost",{once=true,callback=function() vim.fn.setline(1,vim.fn.getline(1):sub(5)) end}); plugin.setup(opts); vim.cmd("edit note.md")`,
		`vim.cmd("noautocmd edit note.md"); vim.fn.append(1,vim.fn.getline(1)); plugin.setup(opts)`,
		`vim.api.nvim_create_autocmd("BufReadPost",{once=true,callback=function() vim.fn.append(1,vim.fn.getline(1)) end}); plugin.setup(opts); vim.cmd("edit note.md")`,
	} {
		rpc(`luaeval('(function() local plugin=require("trailmix.recap"); local opts={cli="/usr/bin/false",recap_on_stop=false}; ` + setup + `; vim.cmd("hide enew"); return 1 end)()')`)
		if state, err := RecapEditors(home, note); err != nil || !state.Conflict || state.Notes != nil {
			t.Fatal(state, err)
		}
		if _, err := n.inspectPanes(note, "", "nvim"); err == nil {
			t.Fatal("initial duplicate allowed launch")
		}
		if err := n.checkManagedTitleSockets(note, nil); err == nil {
			t.Fatal("initial duplicate allowed rename")
		}
		rpc(`execute('bwipeout! note.md')`)
		if err := n.checkManagedTitleSockets(note, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := n.checkManagedTitleSockets(note, nil); err != nil {
		t.Fatal(err)
	}

}

func TestEditorStartScreen(t *testing.T) {
	nvim, err := exec.LookPath("nvim")
	if err != nil {
		t.Skip("Neovim unavailable")
	}
	home, err := os.MkdirTemp("/tmp", "tm21-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(home)
	n := Navigator{home: home, nvim: nvim, tmux: home + "/tmux"}
	note := Target{ID: "fixture", Session: "day", Path: home + "/note.md"}
	note.ID = "0123456789abcdef0123456789abcdef"
	body := "<!-- trailmix: meeting " + note.ID + " -->\n# Meeting 2026-02-01 14:35:00\n\n## Rough notes\n\n"
	if err := os.WriteFile(note.Path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	socket := home + "/e-start.sock"
	cmd := exec.Command(nvim, "--clean", "--headless", "-n", "-i", "NONE", "--listen", socket, "--cmd", `lua vim.opt.runtimepath:prepend(vim.env.FIXTURE_ROOT); require('trailmix.recap').setup({cli="/usr/bin/false",recap_on_stop=false})`, "--cmd", "autocmd VimEnter * sleep 300m | enew | setlocal buftype=nofile bufhidden=wipe", "-c", markStartScreen)
	cmd.Dir = home
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	cmd.Env = []string{"HOME=" + home, "TRAILMIX_HOME=" + home, "FIXTURE_ROOT=" + root, "PATH=/usr/bin:/bin"}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	pid := strconv.Itoa(cmd.Process.Pid)
	pane := "day\t$1:@1\t%1\t" + note.ID + "\t" + note.Path + "\t0\tnvim\t" + socket + "\t" + pid
	if err := os.WriteFile(n.tmux, []byte("#!/bin/sh\necho '"+pane+"'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	n.deadline = time.Now().Add(50 * time.Millisecond)
	if err := n.confirmPane(note, "$1:@1", "%1", socket, pid); err == nil || !strings.Contains(err.Error(), "deadline exceeded") {
		t.Fatal("expected initial timeout", err)
	}
	n.deadline = time.Time{}
	if err := n.confirmPane(note, "$1:@1", "%1", socket, pid); err != nil {
		t.Fatal(err)
	}
	if out, err := run(nvim, "--server", socket, "--remote-expr", "expand('%:t')"); err != nil || out != "note.md" {
		t.Fatal(out, err)
	}
	if out, err := run(nvim, "--server", socket, "--remote-expr", "line('.')"); err != nil || out != "5" {
		t.Fatal("template cursor", out, err)
	}
	if disk, err := os.ReadFile(note.Path); err != nil || string(disk) != body {
		t.Fatal("disk changed", err)
	}
	if _, err := run(nvim, "--server", socket, "--remote-expr", "execute('hide enew | setlocal buftype=nofile bufhidden=wipe')"); err != nil {
		t.Fatal(err)
	}
	if err := n.confirmPane(note, "$1:@1", "%1", socket, pid); err != errEditor {
		t.Fatal("reuse replaced later scratch", err)
	}
}

func TestEditorSnapshotExit(t *testing.T) {
	home, err := os.MkdirTemp("/tmp", "tm21-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(home)
	n := Navigator{home: home, nvim: home + "/nvim"}
	note := Target{ID: "fixture", Path: home + "/note.md"}
	first, err := net.Listen("unix", home+"/e-a.sock")
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	late := home + "/e-b.sock"
	// The first response removes the second socket after both were listed.
	if err := os.WriteFile(n.nvim, []byte("#!/bin/sh\n/bin/rm -f "+late+"\necho '{\"pid\":123,\"related\":false,\"unsafe\":false,\"matches\":[],\"swaps\":[]}'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, snapshot := range []bool{true, false} {
		listener, err := net.Listen("unix", late)
		if err != nil {
			t.Fatal(err)
		}
		_, err = n.inventory(note, snapshot)
		listener.Close()
		if (err == nil) != snapshot {
			t.Fatal(snapshot, err)
		}
	}
}

func TestRediscoverStartingEditor(t *testing.T) {
	nvim, err := exec.LookPath("nvim")
	if err != nil {
		t.Skip("Neovim unavailable")
	}
	home, err := os.MkdirTemp("/tmp", "tm21-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(home)
	n := &Navigator{home: home, nvim: nvim}
	note := Target{ID: "fixture", Session: "day", Path: home + "/note.md"}
	if err := os.WriteFile(note.Path, []byte("<!-- trailmix: meeting fixture -->\n"), 0600); err != nil {
		t.Fatal(err)
	}
	socket := home + "/e-start.sock"
	pane := "day\t$1:@1\t%1\tfixture\t" + note.Path + "\t0\tnvim\t" + socket + "\t"
	calls := 0
	cancelled := n.While(func() bool { calls++; return calls < 2 })
	if err := cancelled.confirmPane(note, "$1:@1", "%1", socket, "123"); err == nil || calls < 2 || !strings.Contains(err.Error(), "recording changed") {
		t.Fatal(err, calls)
	}
	cmd := exec.Command("/bin/sh", "-c", `/bin/sleep 0.2; exec "$@"`, "fixture", nvim, "--clean", "--headless", "-n", "-i", "NONE", "--listen", socket, "--cmd", "sleep 500m", "--cmd", "autocmd VimEnter * sleep 400m | let g:configured = 1", "--", note.Path)
	cmd.Dir = home
	cmd.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin", "LANG=en_US.UTF-8"}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	n.deadline = time.Now().Add(5 * time.Second)
	pid := strconv.Itoa(cmd.Process.Pid)
	n.tmux = home + "/tmux"
	if err := os.WriteFile(n.tmux, []byte("#!/bin/sh\n/bin/cat "+home+"/pane\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(home+"/pane", []byte(pane+pid+"\n"+pane+pid), 0600); err != nil {
		t.Fatal(err)
	}
	if err := n.confirmPane(note, "$1:@1", "%1", socket, pid); err != errEditor {
		t.Fatal("duplicate pane during startup", err)
	}
	if out, err := run(nvim, "--server", socket, "--remote-expr", "exists('g:configured')"); err != nil || out != "1" {
		t.Fatal("VimEnter still in progress", out, err)
	}
	if err := os.WriteFile(home+"/pane", []byte(pane+pid), 0600); err != nil {
		t.Fatal(err)
	}
	if err := n.confirmPane(note, "$1:@1", "%1", socket, pid); err != nil {
		t.Fatal(err)
	}
}

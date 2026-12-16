package recorder

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cwebley/trailmix/internal/meeting"
	"github.com/cwebley/trailmix/internal/navigation"
)

// Synthetic 1.0.1 revision 31. The test process stands in for the terminal
// parent. Only its clean child and private RPC socket are real Neovim.
type rexLab struct {
	t           *testing.T
	p           paths
	x           rexNative
	launches    map[rexAttempt]rexWitness
	children    map[string]*exec.Cmd
	active      map[string]string
	labels      map[string]string
	view, fault string
	created     int
}

func newRexLab(t *testing.T) *rexLab {
	nvim, err := exec.LookPath("nvim")
	if err != nil {
		t.Skip("Neovim not installed")
	}
	p := testPaths(t)
	t.Setenv("HOME", p.home)
	t.Setenv("XDG_CONFIG_HOME", p.home+"/config root")
	t.Setenv("SYNTHETIC_SECRET", "never-forward")
	t.Setenv("NVIM_LOG_FILE", p.home+"/nvim.log")
	t.Setenv("LANG", "en_US.UTF-8")
	for _, k := range []string{"XDG_STATE_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME", "XDG_RUNTIME_DIR"} {
		t.Setenv(k, p.home)
	}
	for _, k := range []string{"REX_SERVER", "REX_CLIENT", "REX_BLOCK", "REX_SESSION"} {
		t.Setenv(k, "remote-default")
	}
	t.Setenv("PATH", p.home)
	catalogOK(t, os.Symlink(nvim, p.home+"/nvim"))
	f := &rexLab{t: t, p: p, launches: map[rexAttempt]rexWitness{}, children: map[string]*exec.Cmd{}, active: map[string]string{"foreign": "unrelated"}, labels: map[string]string{"foreign": "trailmix-2020-01-01"}, view: "foreign"}
	serverDir := p.home + "/Rex café #100%"
	catalogOK(t, os.Mkdir(serverDir, 0700))
	endpoint := serverDir + "/local.sock"
	l, err := net.Listen("unix", endpoint)
	catalogOK(t, err)
	t.Cleanup(func() { l.Close() })
	info, err := os.Lstat(endpoint)
	catalogOK(t, err)
	f.x = rexNative{rexCLI: rexCLI{binary: p.home + "/fake-rex", endpoint: endpoint, listener: info, instance: "original", host: "local", serverPID: 1234, localRevision31: func() bool { return f.fault != "remote" }, run: f.call}, nvim: nvim, process: rexLocalProcess, witness: func(a rexAttempt) rexWitness {
		if f.fault == "lost proof" {
			return rexWitness{}
		}
		return f.launches[a]
	}}
	f.connect()
	return f
}
func (f *rexLab) connect() {
	f.p.workspaceAdapter = f.x.adapter(func(navigation.Target) (func() error, error) { return nil, nil })
}
func (f *rexLab) note(day string) meetingNote {
	id := meeting.NewID()
	n := meetingNote{Target: navigation.Target{ID: id, Date: day, Session: "trailmix-" + day, Path: f.p.home + "/note ' $ " + id + ".md"}}
	catalogOK(f.t, os.WriteFile(n.Path, []byte("<!-- trailmix: meeting "+id+" -->\nsaved\n"), 0600))
	catalogOK(f.t, saveMeeting(f.p, n))
	return n
}
func (f *rexLab) record(n meetingNote) rexRecord {
	d, problem := openCatalogDir(f.p.home)
	if problem != "" {
		f.t.Fatal(problem)
	}
	defer d.Close()
	r, err := routeRecord(d.File, binding(f.p.home, n))
	catalogOK(f.t, err)
	return r
}
func (f *rexLab) call(cmd *exec.Cmd) error {
	t := f.t
	// Simulate a Unix URL parser, not a raw address concatenation.
	address, err := url.Parse(cmd.Args[2])
	if err != nil || address.Scheme != "unix" || address.Host != "" || address.User != nil || address.RawQuery != "" || address.Fragment != "" || address.Path != f.x.endpoint {
		t.Fatal("wrong local socket")
	}
	if !slices.Equal(cmd.Env, []string{"HOME=" + cmd.Dir, "XDG_CONFIG_HOME=" + cmd.Dir, "LANG=en_US.UTF-8"}) || cmd.Dir == f.p.home || !slices.Equal(cmd.Args[:2], []string{f.x.binary, "--server"}) || !slices.Equal(cmd.Args[3:5], []string{"--autostart=false", "--timeout=1s"}) {
		t.Fatal("unscoped CLI")
	}
	args := cmd.Args[5:]
	write := func(v any) error { return json.NewEncoder(cmd.Stdout).Encode(v) }
	if f.fault == "offline" {
		return errors.New("offline")
	}
	if slices.Equal(args, []string{"version", "--json"}) {
		rev := 31
		if f.fault == "version" {
			rev++
		}
		return write(map[string]any{"rex_version": "1.0.1", "api_revision": rev})
	}
	if slices.Equal(args, []string{"server", "status", "--json"}) {
		status := map[string]any{"rex_version": "1.0.1", "api_revision": 31, "endpoint": cmd.Args[2], "instance_id": "original", "host_id": "local", "pid": 1234}
		switch f.fault {
		case "server version":
			status["rex_version"] = "1.0.0"
		case "server revision":
			status["api_revision"] = 30
		case "restart":
			status["instance_id"] = "replacement"
		case "server pid":
			status["pid"] = 1235
		case "server host":
			status["host_id"] = "remote"
		case "endpoint":
			status["endpoint"] = "unix:///other"
		}
		return write(status)
	}
	if args[0] == "new" || args[0] == "window" {
		return f.launch(args, write)
	}
	for _, proof := range f.launches {
		o := proof.Original
		switch {
		case slices.Equal(args, []string{"session", "inspect", o.Session, "--json"}):
			if f.fault == "malformed" {
				fmt.Fprint(cmd.Stdout, `{"windows":`)
				return nil
			}
			var windows []map[string]string
			for _, p := range f.launches {
				if p.Original.Session == o.Session {
					windows = append(windows, map[string]string{"window_id": p.Original.Window, "focused_block_id": p.Original.Block})
				}
			}
			return write(map[string]any{"session_id": o.Session, "active_window_id": f.active[o.Session], "windows": windows})
		case slices.Equal(args, []string{"block", "ls", "-s", o.Session, "-w", o.Window, "--json"}):
			if f.fault == "moved" {
				o.Window = labID("window", 555)
			}
			if f.fault == "recycled block" {
				o.Block = labID("block", 555)
			}
			block := map[string]string{"block_id": o.Block, "window_id": o.Window, "host_id": "local", "creator_name": "com.superlogical.terminal", "placement": "placed", "flavor": "com.superlogical.terminal.shell"}
			blocks := []map[string]string{block}
			switch f.fault {
			case "duplicate":
				blocks = append(blocks, block)
			case "unplaced":
				block["placement"] = "unplaced"
			case "foreign":
				block["host_id"] = "foreign"
			case "plugin":
				block["creator_name"] = "other"
			case "wrong flavor":
				block["flavor"] = "other"
			}
			return write(map[string]any{"blocks": blocks})
		case slices.Equal(args, []string{"block", "call", "-s", o.Session, "-b", o.Block, "process"}):
			if f.fault == "shell" {
				o.Terminal.PID++
			}
			if f.fault == "flat pid" {
				return write(map[string]any{"running": true, "pid": o.Terminal.PID})
			}
			if f.fault == "no child" {
				return write(map[string]any{"child": nil, "foreground": map[string]int{"pid": o.Terminal.PID}})
			}
			return write(map[string]any{"child": map[string]int{"pid": o.Terminal.PID}})
		}
	}
	t.Fatalf("unexpected Rex operation: %q", args)
	return nil
}
func labID(kind string, i int) string {
	return fmt.Sprintf("%s:01a10cf3-2655-7e48-9b9c-%012d", kind, i)
}
func (f *rexLab) launch(args []string, write func(any) error) error {
	t := f.t
	var r rexRecord
	files, err := filepath.Glob(f.p.home + "/rex-*.json")
	catalogOK(t, err)
	for _, path := range files {
		var data struct{ Record rexRecord }
		catalogOK(t, json.Unmarshal(rexBytes(t, path), &data))
		if data.Record.RPC == args[len(args)-3] {
			r = data.Record
		}
	}
	n, err := readMeeting(f.p, r.ID)
	catalogOK(t, err)
	if r.State != "pending" || f.children[r.RPC] != nil {
		t.Fatal("missing reservation or duplicate dispatch")
	}
	f.created++
	sid := labID("session", f.created)
	wid := labID("window", f.created)
	bid := labID("block", f.created)
	prefix := []string{"new", "trailmix-" + n.Date}
	if args[0] == "window" {
		sid = args[3]
		prefix = []string{"window", "new", "-s", sid, "--focus=false"}
		if _, ok := f.active[sid]; !ok {
			t.Fatal("foreign session")
		}
		if f.active[sid] == "" || !slices.Contains(args, "--focus=false") {
			f.active[sid] = wid
		}
	} else {
		f.active[sid] = wid
		f.labels[sid] = args[1]
		if f.fault == "steals focus" {
			f.view = sid
		}
	}
	cli, err := os.Executable()
	catalogOK(t, err)
	want := append(prefix, "--shell=none", "-c", filepath.Dir(n.Path), "--json", "--", "/usr/bin/env", "XDG_CONFIG_HOME="+os.Getenv("XDG_CONFIG_HOME"), "TRAILMIX_CLI="+cli, "TRAILMIX_HOME="+f.p.home, f.x.nvim, "--listen", r.RPC, "-c")
	if !slices.Equal(args[:len(args)-1], want) || !strings.HasPrefix(args[len(args)-1], "autocmd VimEnter ") {
		t.Fatalf("wrong launch: %q", args)
	}
	start := append([]string{}, args[len(prefix)+6:len(args)-4]...)
	start = append(start, "--clean", "--headless", "-n", "-i", "NONE")
	child := exec.Command("/usr/bin/env", append(start, args[len(args)-4:]...)...)
	child.Dir = f.p.home
	child.Env = []string{"HOME=" + f.p.home, "LANG=en_US.UTF-8", "PATH=" + f.p.home, "NVIM_LOG_FILE=" + os.DevNull}
	catalogOK(t, child.Start())
	f.children[r.RPC] = child
	t.Cleanup(func() {
		if child.ProcessState == nil {
			child.Process.Kill()
			child.Wait()
		}
	})
	editor, parent := rexLocalProcess(child.Process.Pid)
	terminal, _ := rexLocalProcess(parent)
	o := rexOwner{sid, wid, bid, terminal, editor}
	if !o.valid() || parent != os.Getpid() {
		t.Fatal("missing test process ancestry", o)
	}
	f.launches[r.rexAttempt] = rexWitness{Original: o}
	if f.fault == "timeout" {
		return context.DeadlineExceeded
	}
	w := rexWindow{wid, []string{bid}}
	if args[0] == "new" {
		return write(map[string]any{"session_id": sid, "initial_windows": []rexWindow{w}})
	}
	return write(w)
}
func (f *rexLab) lua(r rexRecord, code string) {
	f.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, f.x.nvim, "--server", r.RPC, "--remote-expr", `luaeval('(function() local a=vim.api; `+strings.ReplaceAll(code, "'", "''")+`;return "ok" end)()')`)
	out, err := cmd.CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "ok" {
		f.t.Fatalf("RPC: %s %v", out, err)
	}
}
func (f *rexLab) open(n meetingNote, explicit bool) error {
	return (workspacePlan{rexPreferred: true}).navigate(f.p, n, explicit, true, nil)
}

func TestNativeRexStartArgs(t *testing.T) {
	f := newRexLab(t)
	n := f.note("2026-01-01")
	t.Setenv("XDG_CONFIG_HOME", "relative")
	if f.open(n, true) == nil || f.created != 0 || f.record(n).State != "closed" {
		t.Fatal("dispatched relative config")
	}
	t.Setenv("XDG_CONFIG_HOME", "")
	m := f.x.editor(f.record(n).rexAttempt)
	args, err := m.StartArgs()
	catalogOK(t, err)
	cli, err := os.Executable()
	catalogOK(t, err)
	if !slices.Equal(args[:6], []string{"/usr/bin/env", "-u", "XDG_CONFIG_HOME", "TRAILMIX_CLI=" + cli, "TRAILMIX_HOME=" + f.p.home, f.x.nvim}) {
		t.Fatal(args)
	}
	for _, m.Nvim = range []string{"/opt/a=b/nvim", "/opt/a\nb/nvim"} {
		if _, err := m.StartArgs(); err == nil {
			t.Fatal("unsafe executable")
		}
	}
}

func TestNativeRexInitialSwap(t *testing.T) {
	f := newRexLab(t)
	n := f.note("2026-01-01")
	swap := filepath.Join(filepath.Dir(n.Path), "."+filepath.Base(n.Path)+".swp")
	catalogOK(t, os.WriteFile(swap, []byte("recovery"), 0600))
	if f.open(n, true) == nil || f.record(n).State != "pending" {
		t.Fatal("accepted unresolved swap")
	}
	f.lua(f.record(n), `assert(a.nvim_buf_get_name(0)=="")`)
	if f.open(n, true) == nil || f.created != 1 || string(rexBytes(t, swap)) != "recovery" {
		t.Fatal("retried or changed swap")
	}
}

func TestNativeRexDaily(t *testing.T) {
	f := newRexLab(t)
	a, b, c := f.note("2020-01-01"), f.note("2020-01-01"), f.note("2020-01-02")
	s := testWriter()
	s.identity.MeetingID, s.status.MeetingID, s.status.Note = a.ID, a.ID, &a
	controlPeer(t, f.p, s.handleControl)
	f.fault = "steals focus"
	if err := recordWorkspace(f.p, s); err == nil || !strings.Contains(err.Error(), "capture remains recording") || !strings.Contains(err.Error(), "trailmix open --meeting "+a.ID) || f.created != 0 || f.view != "foreign" || f.active[f.view] != "unrelated" {
		t.Fatal(err)
	}
	f.fault = ""
	f.x.firstBackground = true
	f.connect()
	catalogOK(t, recordWorkspace(f.p, s))
	r := f.record(a)
	if r.State != "verified" || f.view != "foreign" || f.active[f.view] != "unrelated" {
		t.Fatal("first session disturbed app")
	}
	f.lua(r, `_G.note=a.nvim_get_current_buf();a.nvim_buf_set_lines(note,1,2,false,{"dirty"});vim.cmd("hide enew");_G.other=a.nvim_get_current_buf()`)
	catalogOK(t, recordWorkspace(f.p, s))
	f.lua(r, `assert(a.nvim_get_current_buf()==other)`)
	later := testWriter()
	later.identity.MeetingID, later.status.MeetingID, later.status.Note = b.ID, b.ID, &b
	q := f.p
	q.socket = f.p.home + "/later.sock"
	controlPeer(t, q, later.handleControl)
	if err := recordWorkspace(q, later); err == nil || !strings.Contains(err.Error(), "background creation disabled") || !strings.Contains(err.Error(), "capture remains recording") || f.created != 1 {
		t.Fatal(err)
	}
	f.x.laterBackground = true
	f.connect()
	f.active[r.Owner.Session] = ""
	if f.open(b, false) == nil || f.created != 1 {
		t.Fatal("no active window")
	}
	f.active[r.Owner.Session] = r.Owner.Window
	q.workspaceAdapter = f.p.workspaceAdapter
	catalogOK(t, recordWorkspace(q, later))
	second := f.record(b)
	if second.Owner.Session != r.Owner.Session || second.Owner.Window == r.Owner.Window || f.active[r.Owner.Session] != r.Owner.Window || f.view != "foreign" {
		t.Fatal("wrong day or focus")
	}
	catalogOK(t, f.open(c, false))
	if f.record(c).Owner.Session == r.Owner.Session {
		t.Fatal("crossed midnight")
	}
	catalogOK(t, openHistorical(f.p, a.ID))
	f.lua(r, `assert(a.nvim_get_current_buf()==note and vim.bo.modified and a.nvim_buf_get_lines(note,1,2,false)[1]=="dirty")`)
	if f.created != 3 || !strings.HasSuffix(string(rexBytes(t, a.Path)), "saved\n") {
		t.Fatal("duplicate or write")
	}
}

func TestNativeRexFocusNegativeControl(t *testing.T) {
	// A false qualification must be observable in the fake app.
	f := newRexLab(t)
	f.fault = "steals focus"
	f.x.firstBackground = true
	f.connect()
	n := f.note("2020-01-01")
	catalogOK(t, f.open(n, false))
	if f.view == "foreign" || f.view != f.record(n).Owner.Session {
		t.Fatal("fixture did not expose redirected app")
	}
}

func TestNativeRexReconcile(t *testing.T) {
	f := newRexLab(t)
	a, b := f.note("2021-01-01"), f.note("2021-01-01")
	for _, fault := range []string{"version", "remote", "offline", "server version", "server revision", "restart", "server pid", "server host", "endpoint"} {
		f.fault = fault
		if err := f.open(a, true); err == nil || !strings.Contains(err.Error(), "start the original local Rex") || f.created != 0 {
			t.Fatal(fault, err)
		}
	}
	f.fault = "timeout"
	if err := f.open(a, true); !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "may arrive late") || strings.Contains(err.Error(), "retry") {
		t.Fatal("lost reply", err)
	}
	r := f.record(a)
	if r.State != "pending" {
		t.Fatal(r.State)
	}
	catalogOK(t, f.x.editor(r.rexAttempt).Wait(func() bool { return true }))
	f.lua(r, `assert(a.nvim_buf_get_name(0)=="" and vim.env.TRAILMIX_HOME==vim.env.HOME and vim.env.TRAILMIX_CLI and vim.env.XDG_CONFIG_HOME==vim.env.HOME.."/config root" and not vim.env.SYNTHETIC_SECRET)`)
	// Only the simulated witness can recover this manually loaded fixture.
	f.lua(r, `vim.cmd("edit "..vim.fn.fnameescape("`+a.Path+`"))`)
	f.fault = "lost proof"
	if f.open(a, true) == nil || f.open(b, true) == nil || f.created != 1 {
		t.Fatal("blind redispatch")
	}
	f.fault = ""
	catalogOK(t, f.open(a, true))
	r = f.record(a)
	f.lua(r, `vim.cmd("hide enew");_G.other=a.nvim_get_current_buf()`)
	for _, fault := range []string{"moved", "recycled block", "duplicate", "foreign", "unplaced", "plugin", "wrong flavor", "shell", "flat pid", "no child", "restart", "offline", "malformed", "lost proof"} {
		f.fault = fault
		if f.open(a, true) == nil || f.created != 1 {
			t.Fatal(fault)
		}
		f.lua(r, `assert(a.nvim_get_current_buf()==other)`)
	}
	f.fault = ""
	f.x.process = func(pid int) (rexProcess, int) { p, parent := rexLocalProcess(pid); p.Start++; return p, parent }
	f.connect()
	if f.open(a, true) == nil {
		t.Fatal("recycled PID")
	}
	f.x.process = rexLocalProcess
	f.connect()
	f.lua(r, `assert(a.nvim_get_current_buf()==other)`)
	d, problem := openCatalogDir(f.p.home)
	if problem != "" {
		t.Fatal(problem)
	}
	defer d.Close()
	if _, err := restoreOwner(f.p, d.File, a); err != nil {
		t.Fatal(err)
	}
	f.fault = "moved"
	if _, err := restoreOwner(f.p, d.File, a); err == nil {
		t.Fatal("restore into moved tab")
	}
	f.fault = ""
	if _, err := retitleForTest(f.p, a, "new"); err == nil {
		t.Fatal("retitled live editor")
	}
	f.lua(r, `vim.cmd("edit "..vim.fn.fnameescape("`+strings.TrimSuffix(b.Path, ".md")+`.answers.md"));vim.cmd("hide enew")`)
	if f.open(b, true) == nil || f.created != 1 {
		t.Fatal("ignored hidden sidecar")
	}
}

// Hold the first launch just after intent publication. A second meeting
// must not race to create a namesake session.
func TestNativeRexConcurrentDay(t *testing.T) {
	f := newRexLab(t)
	a, b := f.note("2023-03-02"), f.note("2023-03-02")
	f.x.run = func(cmd *exec.Cmd) error {
		if cmd.Args[5] == "new" {
			if err := f.open(b, true); err == nil || !strings.Contains(err.Error(), "navigation busy") {
				t.Fatal("unserialized first opens", err)
			}
		}
		return f.call(cmd)
	}
	f.connect()
	catalogOK(t, f.open(a, true))
	catalogOK(t, f.open(b, true))
	if f.created != 2 || f.record(a).Owner.Session != f.record(b).Owner.Session {
		t.Fatal("duplicate session")
	}
}

func TestNativeRexRestartDuringDispatch(t *testing.T) {
	f := newRexLab(t)
	n := f.note("2023-01-01")
	f.x.run = func(cmd *exec.Cmd) error {
		err := f.call(cmd)
		if cmd.Args[5] == "new" {
			f.fault = "restart"
		}
		return err
	}
	f.connect()
	if f.open(n, true) == nil || f.record(n).State != "pending" {
		t.Fatal("trusted creation across a restart")
	}
	if f.open(n, true) == nil || f.created != 1 || f.record(n).State != "pending" {
		t.Fatal("reused or repeated uncertain launch")
	}
}

func TestNativeRexLastClose(t *testing.T) {
	f := newRexLab(t)
	a, b := f.note("2023-02-01"), f.note("2023-02-01")
	catalogOK(t, f.open(a, true))
	r := f.record(a)
	child := f.children[r.RPC]
	catalogOK(t, child.Process.Kill())
	child.Wait()
	// Remove only our dead fixture's own socket. Production never cleans it up.
	if err := os.Remove(r.RPC); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if f.open(b, true) == nil || f.created != 1 {
		t.Fatal("assumed closure")
	}
	f.launches[r.rexAttempt] = rexWitness{Original: r.Owner, Final: true}
	if f.open(a, true) == nil || f.record(a).State != "closed" {
		t.Fatal("missing closure transition")
	}
	// Two surviving sessions carry exactly the same label. Neither is proof.
	f.active[labID("session", 99)] = labID("window", 99)
	f.labels[labID("session", 99)] = f.labels[r.Owner.Session]
	catalogOK(t, f.open(b, true))
	if f.labels[labID("session", 2)] != f.labels[r.Owner.Session] || f.record(b).Owner.Session != labID("session", 2) || f.active[r.Owner.Session] != r.Owner.Window || f.active[labID("session", 99)] != labID("window", 99) {
		t.Fatal("adopted namesake")
	}
}

func TestNativeRexCLI(t *testing.T) {
	f := newRexLab(t)
	c := f.x.rexCLI
	catalogOK(t, c.version()) // round-trip the escaped endpoint through the fake parser
	c.run = (*exec.Cmd).Run
	script := func(body string) { catalogOK(t, os.WriteFile(c.binary, []byte("#!/bin/sh\n"+body+"\n"), 0700)) }
	script(`printf '%s' '{"rex_version":"1.0.1","api_revision":31,"instance_id":"original","host_id":"local","pid":1234,"endpoint":"'` + c.address() + `'"}'`)
	catalogOK(t, c.version())
	script(`printf '{"rex_version":"1.0.1","api_revision":31}'; printf '%70000s' ''`)
	if c.version() == nil {
		t.Fatal("unbounded output")
	}
	script("exec /bin/sleep 30")
	start := time.Now()
	if c.version() == nil || time.Since(start) > 5*time.Second {
		t.Fatal("unbounded CLI")
	}
	catalogOK(t, os.Rename(c.endpoint, c.endpoint+".old"))
	l, err := net.Listen("unix", c.endpoint)
	catalogOK(t, err)
	defer l.Close()
	c.run = func(*exec.Cmd) error { t.Fatal("called replacement server"); return nil }
	if c.version() == nil {
		t.Fatal("lost endpoint pin")
	}
}

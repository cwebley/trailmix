package navigation

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/cwebley/trailmix/internal/settings"
)

// tmuxWorkspace captures the invoking client before recorder startup. Each
// operation takes the current Navigator so While copies use their own guard.
type tmuxWorkspace struct {
	terminal      []string // Launch command with placeholders.
	focusMode     string   // aerospace, macos, or none.
	focusFallback bool     // auto: try app activation when Aerospace cannot.
	aerospace     string
	preferred     *client
}

func (w *tmuxWorkspace) preflight(n *Navigator, terminal settings.Terminal) error {
	if err := terminal.Validate(); err != nil {
		return err
	}
	w.focusMode = terminal.Focus
	if len(filepath.Join(n.home, "e-0123456789abcdef.sock")) >= 104 {
		return errors.New("editor socket path is too long; set TRAILMIX_HOME to a shorter absolute path")
	}
	var err error
	n.tmux, err = executable("tmux")
	if err != nil {
		return err
	}
	// TMUX selects the server for our own commands, but launched terminals drop
	// it to avoid nesting and would attach through the default server. Pin the
	// server in a wrapper, which also works where {tmux} sits in a shell string.
	if socket, _, _ := strings.Cut(os.Getenv("TMUX"), ","); filepath.IsAbs(socket) {
		if n.tmux, err = pinnedTmux(n.home, n.tmux, socket); err != nil {
			return err
		}
	}
	n.nvim, err = executable("nvim")
	if err != nil {
		return err
	}
	clients, err := w.clients(n)
	if err != nil {
		return err
	}
	name := os.Getenv("TRAILMIX_TMUX_CLIENT")
	if name == "" && os.Getenv("TMUX") != "" && os.Getenv("TMUX_PANE") != "" {
		name, _ = n.run(n.tmux, "display-message", "-p", "-t", os.Getenv("TMUX_PANE"), "#{client_name}")
	}
	for _, c := range clients {
		if c.name == name {
			selected := c
			w.preferred = &selected
			break
		}
	}
	w.terminal = terminal.Command
	if len(clients) == 0 {
		if _, err := executable(w.terminal[0]); err != nil {
			return fmt.Errorf("terminal.command: %w", err)
		}
	}
	// Missing focus support must not stop capture; focus reports it later.
	w.aerospace, _ = executable("aerospace")
	if w.focusMode == "auto" {
		w.focusMode, w.focusFallback = "macos", true
		if w.aerospace != "" {
			w.focusMode = "aerospace"
		}
	}
	return nil
}

func pinnedTmux(home, tmux, socket string) (string, error) {
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'" }
	sum := sha256.Sum256([]byte(tmux + "\x00" + socket))
	path := filepath.Join(home, "tmux-"+hex.EncodeToString(sum[:8]))
	temp, err := os.CreateTemp(home, ".tmux-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(temp.Name())
	_, err = temp.WriteString("#!/bin/sh\nexec " + quote(tmux) + " -S " + quote(socket) + " \"$@\"\n")
	if closeErr := temp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Chmod(temp.Name(), 0700)
	}
	if err == nil {
		err = os.Rename(temp.Name(), path)
	}
	return path, err
}

type client struct {
	name     string
	pid      int
	activity int64
	session  string
}

func (w *tmuxWorkspace) clients(n *Navigator) ([]client, error) {
	text, err := n.run(n.tmux, "-N", "list-clients", "-F", "#{client_name}\t#{client_pid}\t#{client_activity}\t#{client_control_mode}\t#{client_readonly}\t#{client_session}")
	if err != nil {
		if strings.Contains(text, "no server running") || strings.Contains(text, "No such file or directory") {
			return nil, nil
		}
		return nil, err
	}
	var clients []client
	for _, line := range strings.Split(text, "\n") {
		fields := strings.Split(line, "\t")
		if len(fields) != 6 || fields[3] != "0" || fields[4] != "0" {
			continue
		}
		pid, err := strconv.Atoi(fields[1])
		if err != nil {
			return nil, err
		}
		activity, err := strconv.ParseInt(fields[2], 10, 64)
		if err != nil {
			return nil, err
		}
		clients = append(clients, client{fields[0], pid, activity, fields[5]})
	}
	sort.SliceStable(clients, func(i, j int) bool { return clients[i].activity > clients[j].activity })
	if w.preferred != nil {
		for i, c := range clients {
			if c.name == w.preferred.name && c.pid == w.preferred.pid {
				copy(clients[1:i+1], clients[:i])
				clients[0] = c
				break
			}
		}
	}
	return clients, nil
}

func (w *tmuxWorkspace) open(n *Navigator, note Target) error {
	clients, err := w.clients(n)
	if err != nil {
		return err
	}
	target, err := w.editor(n, note)
	if err != nil {
		return fmt.Errorf("prepare editor: %w", err)
	}
	return w.selectTarget(n, note, target, clients)
}

func (w *tmuxWorkspace) selectTarget(n *Navigator, note Target, target string, clients []client) error {
	if len(clients) > 0 {
		c := clients[0]
		if _, err := n.run(n.tmux, "switch-client", "-c", c.name, "-t", target); err != nil {
			return fmt.Errorf("editor ready; tmux selection failed: %w", err)
		}
		return w.focus(n, c.pid, false)
	}
	program, err := executable(w.terminal[0])
	if err != nil {
		return fmt.Errorf("terminal.command: %w", err)
	}
	log, err := os.CreateTemp(n.home, "terminal-*.log")
	if err != nil {
		return err
	}
	defer log.Close()
	replacer := strings.NewReplacer("{tmux}", n.tmux, "{target}", target, "{dir}", filepath.Dir(note.Path))
	args := make([]string, len(w.terminal)-1)
	for i, arg := range w.terminal[1:] {
		args[i] = replacer.Replace(arg)
	}
	cmd := exec.Command(program, args...)
	// A terminal launched from a stale tmux environment must attach, not nest.
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, "TMUX=") && !strings.HasPrefix(entry, "TMUX_PANE=") {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Stdout, cmd.Stderr = log, log
	if err := n.check(); err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	// The launched process may only ask another app to open a window, as
	// osascript does for Terminal.app, so focus follows the attached client.
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		clients, err := w.clients(n)
		if err != nil {
			return err
		}
		for _, c := range clients {
			if c.session == note.Session {
				if err := w.focus(n, c.pid, true); err != nil {
					return fmt.Errorf("%w; terminal log: %s", err, log.Name())
				}
				return nil
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("terminal did not attach to %s; check terminal.command; terminal log: %s", note.Session, log.Name())
}

const historicalPanes = "#{session_name}\t#{session_id}:#{window_id}\t#{pane_id}\t#{@trailmix_meeting}\t#{@trailmix_note}\t#{pane_dead}\t#{pane_current_command}\t#{@trailmix_editor}\t#{pane_pid}"

// The Neovim TUI may run the RPC server in a child of the pane process.
// Only the backend can supply this containment evidence.
func paneContains(table map[int]process, pane string, pid int) bool {
	root, err := strconv.Atoi(pane)
	if err != nil || root < 2 || pid < 2 {
		return false
	}
	if _, ok := table[pid]; !ok {
		return false
	}
	for _, parent := range ancestry(table, pid) {
		if parent == root {
			return true
		}
	}
	return false
}

// Install after the user's config so a VimEnter dashboard can be
// recognized even on retry. This is process-local, not durable launch state.
const markStartScreen = "autocmd VimEnter * ++once if &buftype ==# 'nofile' && empty(bufname()) && !&modified | let g:trailmix_pending_screen = [getpid(), bufnr(), b:changedtick] | endif"

// Both launch and rediscovery can wait on startup. Re-read the pane tags
// and inventory after VimEnter, before loading or switching buffers.
func (n *Navigator) confirmPane(note Target, window, pane, socket, pid string) error {
	if n.canonical == "" {
		canonical, err := filepath.EvalSymlinks(note.Path)
		if err != nil {
			return err
		}
		n.canonical = canonical
	}
	if err := n.waitEditor(socket); err != nil {
		return err
	}
	panes, err := n.run(n.tmux, "-N", "list-panes", "-a", "-F", historicalPanes)
	if err != nil {
		return err
	}
	match, err := n.inspectPanes(note, panes, filepath.Base(n.nvim))
	if errors.Is(err, errEditor) {
		return err
	}
	if err != nil || match.socket != socket || match.pid != pid || match.window != window || match.pane != pane {
		return errEditor
	}
	return n.showPinned(note, socket, match.editor)
}

// Even a clear response is useful only if the server still belongs to
// the tagged pane. Otherwise that pane could be hiding a second copy.
func (n *Navigator) paneInventory(note Target, required map[string]string) (RecapEditorState, error) {
	state, err := n.inventory(note, false)
	if err != nil || len(required) == 0 {
		return state, err
	}
	table, err := processes()
	if err != nil {
		return state, err
	}
	for socket, root := range required {
		if !paneContains(table, root, state.endpoints[socket]) {
			return state, errEditor
		}
	}
	return state, nil
}

// A registered copy alone is never a target.
type paneMatch struct {
	sessionExists             bool
	window, pane, socket, pid string
	editor                    RestoreTarget
	required                  map[string]string
}

func (n *Navigator) parsePanes(note Target, panes, command string) (paneMatch, error) {
	var match paneMatch
	required := map[string]string{}
	for _, line := range strings.Split(panes, "\n") {
		if line == "" {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) != 9 || (f[5] != "0" && f[5] != "1") {
			return match, errEditor
		}
		match.sessionExists = match.sessionExists || f[0] == note.Session
		if f[5] == "1" {
			continue
		}
		if f[3] != "" || f[4] != "" || f[7] != "" {
			if !managedSocket(n.home, f[7]) || required[f[7]] != "" || f[8] == "" {
				return match, errEditor
			}
			required[f[7]] = f[8]
		}
		if f[3] != note.ID && f[4] != note.Path {
			continue
		}
		if match.socket != "" || f[0] != note.Session || f[3] != note.ID || f[4] != note.Path || f[6] != command || f[7] == "" {
			return match, errEditor
		}
		match.window, match.pane, match.socket, match.pid = f[1], f[2], f[7], f[8]
	}
	match.required = required
	return match, nil
}

func (n *Navigator) inspectPanes(note Target, panes, command string) (paneMatch, error) {
	match, err := n.parsePanes(note, panes, command)
	if err != nil {
		return match, err
	}
	state, err := n.paneInventory(note, match.required)
	if errors.Is(err, errEditor) {
		return match, err
	}
	if err != nil || state.Conflict || state.unsafe {
		return match, errEditor
	}
	match.editor.evidence = state.editor.evidence
	match.editor.peers = state.editor.peers
	match.editor.pid = state.endpoints[match.socket]
	if state.Loaded != 0 {
		if state.endpoints[match.socket] != state.editor.pid {
			return match, errEditor
		}
		match.editor = state.editor
		match.editor.socket = match.socket
	}
	return match, nil
}

func (w *tmuxWorkspace) editor(n *Navigator, note Target) (string, error) {
	// Rediscover by our pane tags every time. Numeric tmux IDs can be recycled
	// after a server restart; titles and window names can change while editing.
	text, err := n.run(n.tmux, "-N", "list-panes", "-a", "-F", historicalPanes)
	if err != nil && !strings.Contains(text, "no server running") && !strings.Contains(text, "No such file or directory") {
		return "", err
	}
	if err != nil {
		text = ""
	}
	match, err := n.parsePanes(note, text, filepath.Base(n.nvim))
	if err != nil {
		return "", err
	}
	if match.socket != "" {
		if err := n.confirmPane(note, match.window, match.pane, match.socket, match.pid); err != nil {
			return "", err
		}
		if _, err := n.run(n.tmux, "select-pane", "-t", match.pane); err != nil {
			return "", err
		}
		return match.window, nil
	}
	state, err := n.paneInventory(note, match.required)
	if errors.Is(err, errEditor) {
		return "", err
	}
	if err != nil || state.Loaded != 0 || state.unsafe || state.Conflict {
		return "", errEditor
	}
	if err := privateDirectory(n.home); err != nil {
		return "", err
	}
	args := []string{"new-session", "-d", "-s", note.Session}
	if match.sessionExists {
		args = []string{"new-window", "-d", "-t", "=" + note.Session + ":"}
	}
	args = append(args, "-n", note.Window, "-c", filepath.Dir(note.Path), "-P", "-F", "#{session_id}:#{window_id}\t#{pane_id}")
	cli, err := os.Executable()
	if err != nil {
		return "", err
	}
	// Multiple command arguments make tmux exec directly, with no shell parsing.
	editorSocket := filepath.Join(n.home, "e-"+rand.Text()[:16]+".sock")
	args = append(args, "/usr/bin/env")
	if configHome := os.Getenv("XDG_CONFIG_HOME"); configHome != "" {
		args = append(args, "XDG_CONFIG_HOME="+configHome)
	} else {
		// Neovim treats an empty XDG_CONFIG_HOME as a relative config root.
		// Unset it to use ~/.config, also clearing stale tmux server values.
		args = append(args, "-u", "XDG_CONFIG_HOME")
	}
	// Load only after VimEnter so the shared recovery check runs before
	// Neovim can prompt for or otherwise handle a leftover swap.
	args = append(args, "TRAILMIX_CLI="+cli, "TRAILMIX_HOME="+n.home, n.nvim, "--listen", editorSocket, "-c", markStartScreen)
	created, err := n.run(n.tmux, args...)
	if err != nil {
		return "", err
	}
	f := strings.Split(created, "\t")
	if len(f) != 2 {
		return "", errors.New("tmux did not return an editor target")
	}
	for _, tag := range [][2]string{{"@trailmix_editor", editorSocket}, {"@trailmix_note", note.Path}, {"@trailmix_meeting", note.ID}} {
		if _, err := run(n.tmux, "set-option", "-p", "-t", f[1], tag[0], tag[1]); err != nil {
			return "", err
		}
	}
	// Wait for the exec into Neovim, not its configuration or plugin readiness.
	// Recording is already running. A shell/failed editor is not a valid target.
	deadline := time.Now().Add(3 * time.Second)
	for {
		command, err := n.run(n.tmux, "display-message", "-p", "-t", f[1], "#{pane_current_command}\t#{pane_dead}\t#{pane_pid}")
		if err != nil {
			return "", err
		}
		parts := strings.Split(command, "\t")
		if len(parts) == 3 && parts[0] == filepath.Base(n.nvim) && parts[1] == "0" {
			if err := n.confirmPane(note, f[0], f[1], editorSocket, parts[2]); err != nil {
				return "", err
			}
			break
		}
		if time.Now().After(deadline) {
			return "", errors.New("Neovim did not start in the meeting pane")
		}
		time.Sleep(50 * time.Millisecond)
	}
	return f[0], nil
}

type window struct {
	ID     int    `json:"window-id"`
	PID    int    `json:"app-pid"`
	Bundle string `json:"app-bundle-id"`
}

// focus brings forward the terminal that hosts the tmux client with this pid.
// wait allows a just-launched terminal's window time to appear.
func (w *tmuxWorkspace) focus(n *Navigator, pid int, wait bool) (result error) {
	defer func() {
		if result != nil {
			result = fmt.Errorf("tmux target selected; desktop focus failed: %w", result)
		}
	}()
	switch w.focusMode {
	case "none":
		return nil
	case "macos":
		return w.focusApp(n, pid)
	}
	err := w.focusWindow(n, pid, wait)
	if err != nil && w.focusFallback {
		if appErr := w.focusApp(n, pid); appErr == nil {
			return nil
		}
	}
	return err
}

// focusWindow focuses one exact Aerospace window owned by the client's
// terminal process. It never guesses between several windows.
func (w *tmuxWorkspace) focusWindow(n *Navigator, pid int, wait bool) error {
	if w.aerospace == "" {
		return errors.New("notes selected in tmux, but Aerospace is unavailable for exact terminal focus")
	}
	deadline := time.Now().Add(4 * time.Second)
	for {
		text, err := n.run(w.aerospace, "list-windows", "--monitor", "all", "--format", "%{window-id} %{app-pid} %{app-bundle-id} %{workspace}", "--json")
		if err != nil {
			return err
		}
		var windows []window
		if err := json.Unmarshal([]byte(text), &windows); err != nil {
			return err
		}
		table, err := processes()
		if err != nil {
			return err
		}
		ids := map[int]bool{}
		for _, current := range ancestry(table, pid) {
			for _, win := range windows {
				if win.PID == current {
					ids[win.ID] = true
				}
			}
			if len(ids) > 0 {
				break // The nearest windowed ancestor is the terminal.
			}
		}
		if len(ids) > 1 {
			return errors.New("notes selected in tmux, but the terminal process owns multiple Aerospace windows; exact focus is ambiguous")
		}
		for id := range ids {
			_, err := n.run(w.aerospace, "focus", "--window-id", strconv.Itoa(id))
			return err
		}
		if !wait || time.Now().After(deadline) {
			return errors.New("notes selected in tmux, but no exact terminal window could be identified")
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// focusApp activates the nearest app bundle in the client's ancestry. macOS
// raises that app's frontmost window, which may not be the meeting's window.
func (w *tmuxWorkspace) focusApp(n *Navigator, pid int) error {
	table, err := processes()
	if err != nil {
		return err
	}
	for _, current := range ancestry(table, pid) {
		if bundle := appBundle(table[current].command); bundle != "" {
			open, err := executable("open")
			if err != nil {
				return err
			}
			_, err = n.run(open, "-a", bundle)
			return err
		}
	}
	return errors.New("notes selected in tmux, but no terminal app could be identified to focus")
}

// appBundle returns the .app bundle containing an executable, if any.
func appBundle(command string) string {
	if i := strings.Index(command, ".app/Contents/MacOS/"); i >= 0 {
		return command[:i+len(".app")]
	}
	return ""
}

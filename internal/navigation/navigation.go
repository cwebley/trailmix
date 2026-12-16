// Package navigation opens meeting notes through tmux, launches a configured
// terminal when no client is attached, and brings that client's terminal
// forward. Focus follows the tmux client's process ancestry to its terminal.
package navigation

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/cwebley/trailmix/internal/settings"
)

type Target struct {
	ID      string `json:"id"`
	Path    string `json:"path"`
	Date    string `json:"date"`
	Session string `json:"session"`
	Window  string `json:"window"`
}

type Navigator struct {
	current          func() bool
	deadline         time.Time
	historical       bool
	tmux, nvim, home string
	workspace        tmuxWorkspace
}

// Hotkeys need not inherit an interactive shell's Homebrew PATH.
// Find resolves an executable the way navigation launches it, including
// Homebrew locations that hotkey launches may lack in PATH.
func Find(name string) (string, error) { return executable(name) }

func executable(name string) (string, error) {
	if path, err := exec.LookPath(name); err == nil {
		return filepath.Abs(path)
	}
	for _, dir := range []string{"/opt/homebrew/bin", "/usr/local/bin", "/Applications/Alacritty.app/Contents/MacOS"} {
		path := filepath.Join(dir, name)
		if info, err := os.Stat(path); err == nil && !info.IsDir() && info.Mode()&0111 != 0 {
			return path, nil
		}
	}
	return "", fmt.Errorf("%s is required and could not be found", name)
}

func run(program string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.WaitDelay = time.Second
	data, err := cmd.CombinedOutput()
	if err != nil {
		return string(data), fmt.Errorf("%s: %w: %s", filepath.Base(program), err, strings.TrimSpace(string(data)))
	}
	return strings.TrimSpace(string(data)), nil
}

func Preflight(home string, terminal settings.Terminal) (*Navigator, error) {
	n := &Navigator{home: home}
	if err := n.workspace.preflight(n, terminal); err != nil {
		return nil, err
	}
	return n, nil
}

// While scopes navigation to a live recording. Already-created panes must
// still be tagged for reuse, even when the request expires.
func (n Navigator) While(current func() bool) *Navigator { n.current = current; return &n }

func (n *Navigator) check() error {
	if !n.deadline.IsZero() && time.Now().After(n.deadline) {
		return errors.New("navigation deadline exceeded")
	}
	if n.current != nil && !n.current() {
		return errors.New("recording changed; check trailmix status")
	}
	return nil
}

func (n *Navigator) run(program string, args ...string) (string, error) {
	if err := n.check(); err != nil {
		return "", err
	}
	return run(program, args...)
}

func (n Navigator) Open(note Target) error {
	n.deadline = time.Now().Add(30 * time.Second)
	if err := n.workspace.open(&n, note); err != nil {
		return err
	}
	return n.check()
}

// A tmux pane can report nvim before its socket is reachable or its config
// has finished loading. RPC can also answer during early startup, so require
// VimEnter before loading/restoring the note or choosing its window.
func (n *Navigator) waitEditor(socket string) error {
	deadline := time.Now().Add(10 * time.Second)
	var lastErr error
	for {
		ready, err := n.run(n.nvim, "--server", socket, "--remote-expr", "v:vim_did_enter")
		if err == nil && ready == "1" {
			return nil
		}
		lastErr = err
		if err != nil {
			if stale := n.check(); stale != nil {
				return stale
			}
		}
		if time.Now().After(deadline) {
			if lastErr != nil {
				return fmt.Errorf("Neovim did not become ready: %w", lastErr)
			}
			return errors.New("Neovim has not finished startup; retry trailmix open after its configuration loads")
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func (n *Navigator) showNote(note Target, socket, pid string) error {
	if socket == "" {
		return errors.New("meeting editor has no control socket; close its pane and retry trailmix open")
	}
	if err := n.waitEditor(socket); err != nil {
		return fmt.Errorf("reach meeting editor: %w", err)
	}
	editorPID, err := n.run(n.nvim, "--server", socket, "--remote-expr", "getpid()")
	if err != nil {
		return fmt.Errorf("reach meeting editor: %w", err)
	}
	actual, err := strconv.Atoi(editorPID)
	if err != nil {
		return err
	}
	panePID, err := strconv.Atoi(pid)
	if err != nil {
		return err
	}
	table, err := processes()
	if err != nil {
		return err
	}
	belongs := false
	for _, current := range ancestry(table, actual) {
		if current == panePID {
			belongs = true
			break
		}
	}
	if !belongs {
		return errors.New("meeting editor no longer belongs to its tmux pane")
	}
	// Quote as Vim string literals, then pass argv directly. No path is evaluated
	// as shell or Ex code. The PID check rejects stale/recycled editor endpoints.
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
	code := `(function()
  if vim.fn.getpid() ~= tonumber(_A[3]) then error("meeting editor identity changed") end
  local buf = vim.fn.bufadd(_A[1])
  vim.fn.bufload(buf)
  local marker = "<!-- trailmix: meeting " .. _A[2] .. " -->"
  local found, count = false, 0
  for _, line in ipairs(vim.api.nvim_buf_get_lines(buf, 0, -1, false)) do
    if line == marker then found = true end
    for _ in line:gmatch("<!%-%- trailmix: meeting ") do count = count + 1 end
  end
  if not found or (_A[4] == "true" and (count ~= 1 or vim.b[buf].trailmix_recap_swap_pending)) then
    error("meeting buffer identity or recovery state changed")
  end
  -- Never restore into the answers/transcript panel: its next update would
  -- replace the note. Prefer a window already showing it, then an editing one.
  local windows, target = vim.fn.win_findbuf(buf), nil
  for _, win in ipairs(windows) do
    if vim.api.nvim_win_get_tabpage(win) == vim.api.nvim_get_current_tabpage() then target = win; break end
  end
  target = target or windows[1]
  if not target then
    local editing = function(win) return not vim.w[win].trailmix_panel and vim.api.nvim_win_get_config(win).relative == "" end
    if editing(vim.api.nvim_get_current_win()) then target = vim.api.nvim_get_current_win() end
    for _, win in ipairs(vim.api.nvim_tabpage_list_wins(0)) do
      if not target and editing(win) then target = win end
    end
  end
  if target then vim.api.nvim_set_current_win(target) end
  vim.cmd("hide buffer " .. buf)
  return "ok"
end)()`
	expression := "luaeval(" + quote(code) + ", [" + quote(note.Path) + ", " + quote(note.ID) + ", " + quote(editorPID) + ", " + quote(strconv.FormatBool(n.historical)) + "])"
	result, err := n.run(n.nvim, "--server", socket, "--remote-expr", expression)
	if err != nil {
		return fmt.Errorf("show meeting note: %w", err)
	}
	if result != "ok" {
		return fmt.Errorf("meeting editor could not display its note: %s", result)
	}
	return nil
}

type process struct {
	parent  int
	command string // Full executable path on macOS.
}

func processes() (map[int]process, error) {
	text, err := run("/bin/ps", "-axo", "pid=,ppid=,comm=")
	if err != nil {
		return nil, err
	}
	table := map[int]process{}
	for _, line := range strings.Split(text, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		child, _ := strconv.Atoi(fields[0])
		parent, _ := strconv.Atoi(fields[1])
		// Executable paths can contain spaces; keep everything after the PIDs.
		command := strings.TrimSpace(line)
		for _, field := range fields[:2] {
			command = strings.TrimSpace(strings.TrimPrefix(command, field))
		}
		table[child] = process{parent, command}
	}
	return table, nil
}

// ancestry lists pid and its parents, nearest first.
func ancestry(table map[int]process, pid int) []int {
	var chain []int
	for current, depth := pid, 0; current > 1 && depth < 64; current, depth = table[current].parent, depth+1 {
		chain = append(chain, current)
	}
	return chain
}

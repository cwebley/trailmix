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
	tmux, nvim, home string
	canonical        string
	strictPath       bool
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

// WithValidatedNote preserves the historical reader's no-link selection
// while the navigation guard, editor startup and RPCs are pending.
func (n Navigator) WithValidatedNote(path string) *Navigator {
	n.canonical, n.strictPath = historicalPath(path), true
	return &n
}

func (n Navigator) Open(note Target) error {
	if !n.strictPath {
		path, err := filepath.EvalSymlinks(note.Path)
		if err != nil {
			return err
		}
		n.canonical = path
	}
	n.deadline = time.Now().Add(30 * time.Second)
	if err := n.workspace.open(&n, note); err != nil {
		return err
	}
	return n.check()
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

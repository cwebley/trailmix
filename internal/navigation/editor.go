package navigation

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/cwebley/trailmix/lua"
)

// The plugin is optional for navigation. Run the same inventory in a clean
// editor and immediately before displaying a buffer, without loading plugins.
//
//go:embed editor.lua
var editorLua string

func editorExpr(note Target, action string, pid, buffer int, pin string) string {
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
	extra := ""
	if (action == "show" || action == "restore") && pin != "" {
		extra = "," + quote(lua.Peers)
	}
	return "luaeval(" + quote(editorLua) + ", [" + quote(note.Path) + "," + quote(note.ID) + "," + quote(action) + "," + strconv.Itoa(pid) + "," + strconv.Itoa(buffer) + "," + quote(pin) + "," + strconv.Itoa(syscall.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW) + extra + "])"
}

func managedSocket(home, socket string) bool {
	name := filepath.Base(socket)
	return filepath.IsAbs(socket) && filepath.Join(home, name) == socket && strings.HasPrefix(name, "e-") && strings.HasSuffix(name, ".sock")
}

// Neovim may create a socket with permissive mode bits. Require a private
// directory and an owned Unix socket, never a link or a TCP server name.
func checkSocket(socket string) error {
	if !filepath.IsAbs(socket) || filepath.Clean(socket) != socket {
		return errEditor
	}
	if err := privateDirectory(filepath.Dir(socket)); err != nil {
		return err
	}
	info, err := os.Lstat(socket)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSocket == 0 || !owned(info) {
		return errEditor
	}
	return nil
}

func owned(info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(stat.Uid) == os.Geteuid()
}

func privateDirectory(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() || !owned(info) || info.Mode().Perm()&0077 != 0 {
		return errors.New("editor socket directory must be private and owned by the current user")
	}
	return nil
}

// An early RPC can succeed while the configuration is still loading.
func (n *Navigator) waitEditor(socket string) error {
	deadline := time.Now().Add(10 * time.Second)
	for {
		if err := n.check(); err != nil {
			return err
		}
		err := checkSocket(socket)
		if err == nil {
			var ready string
			ready, err = n.run(n.nvim, "--server", socket, "--remote-expr", "v:vim_did_enter && empty(state('x'))")
			if err == nil && ready == "1" {
				return nil
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if time.Now().After(deadline) {
			if err != nil {
				return fmt.Errorf("Neovim did not become ready: %w", err)
			}
			return errors.New("Neovim has not finished startup; retry trailmix open after its configuration loads")
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func (n *Navigator) showPinned(note Target, socket string, target RestoreTarget) error {
	pin, err := json.Marshal(map[string]any{"canonical": n.canonical, "strict": n.strictPath, "home": n.home, "discovery": target.evidence, "peers": target.peers})
	if err != nil || target.pid < 2 || checkSocket(socket) != nil {
		return errEditor
	}
	result, err := n.run(n.nvim, "--server", socket, "--remote-expr", editorExpr(note, "show", target.pid, target.buffer, string(pin)))
	if err != nil || result != "ok" {
		return errEditor
	}
	return nil
}

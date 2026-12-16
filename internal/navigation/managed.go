package navigation

import (
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// ManagedEditor uses the same private socket, readiness and mutation checks
// as tmux without requiring a tmux executable or selecting a terminal.
type ManagedEditor struct {
	Home, Nvim, Socket string
	Note               Target
}

func (m ManagedEditor) navigator() *Navigator {
	return Navigator{home: m.Home, nvim: m.Nvim}.WithValidatedNote(m.Note.Path)
}

// Launch an empty editor. Pass only the companion's path context, never
// the invoking environment or a note argument that bypasses showPinned.
func (m ManagedEditor) StartArgs() ([]string, error) {
	cli, err := os.Executable()
	if err != nil || !filepath.IsAbs(cli) || !filepath.IsAbs(m.Nvim) || strings.Contains(m.Nvim, "=") || strings.IndexFunc(m.Nvim, unicode.IsControl) >= 0 || !managedSocket(m.Home, m.Socket) || len(m.Socket) >= 104 {
		return nil, errEditor
	}
	args := []string{"/usr/bin/env"}
	if root := os.Getenv("XDG_CONFIG_HOME"); root != "" {
		if !filepath.IsAbs(root) {
			return nil, errEditor
		}
		args = append(args, "XDG_CONFIG_HOME="+root)
	} else {
		args = append(args, "-u", "XDG_CONFIG_HOME")
	}
	return append(args, "TRAILMIX_CLI="+cli, "TRAILMIX_HOME="+m.Home, m.Nvim, "--listen", m.Socket, "-c", markStartScreen), nil
}

// Startup is only for a new dispatch. Never treat an empty server as
// evidence of a loaded note or reuse it to recover an earlier attempt.
func (m ManagedEditor) Startup() (int, error) {
	s, err := m.navigator().inventory(m.Note, false)
	if err != nil || s.unsafe || s.Conflict || s.related || s.Loaded != 0 || s.endpoints[m.Socket] < 2 {
		return 0, errEditor
	}
	return s.endpoints[m.Socket], nil
}

func (m ManagedEditor) Load(pid int, current func() bool) error {
	n := m.navigator()
	s, err := n.inventory(m.Note, false)
	if err != nil || s.unsafe || s.Conflict || s.related || s.Loaded != 0 || s.endpoints[m.Socket] != pid {
		return errEditor
	}
	s.editor.pid = pid
	return n.While(current).showPinned(m.Note, m.Socket, s.editor)
}

func (m ManagedEditor) Wait(current func() bool) error {
	return m.navigator().While(current).waitEditor(m.Socket)
}

// Inspect returns zero only for positive clearance, including sidecars.
func (m ManagedEditor) Inspect() (int, error) {
	s, err := m.navigator().inventory(m.Note, false)
	if err != nil || s.unsafe || s.Conflict {
		return 0, errEditor
	}
	if s.Loaded == 0 && !s.related && s.endpoints[m.Socket] == 0 {
		return 0, nil
	}
	pid := s.endpoints[m.Socket]
	if pid < 2 || s.Loaded != 1 || s.editor.pid != pid || s.editor.buffer <= 0 || s.editor.tick <= 0 {
		return 0, errEditor
	}
	return pid, nil
}

func (m ManagedEditor) Show(pid int, current func() bool) error {
	n := m.navigator()
	s, err := n.inventory(m.Note, false)
	if err != nil || s.unsafe || s.Conflict || s.Loaded != 1 || s.endpoints[m.Socket] != pid || s.editor.pid != pid || s.editor.buffer <= 0 || s.editor.tick <= 0 {
		return errEditor
	}
	return n.While(current).showPinned(m.Note, m.Socket, s.editor)
}

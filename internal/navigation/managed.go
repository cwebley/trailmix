package navigation

// ManagedEditor uses the same private socket, readiness and mutation checks
// as tmux without requiring a tmux executable or selecting a terminal.
type ManagedEditor struct {
	Home, Nvim, Socket string
	Note               Target
}

func (m ManagedEditor) navigator() *Navigator {
	return Navigator{home: m.Home, nvim: m.Nvim}.WithValidatedNote(m.Note.Path)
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

package navigation

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// TmuxOwner never creates a pane, launches a terminal or changes focus.
// Even without tmux, require clearance from managed and registered editors.
func TmuxOwner(home string, note Target, current func() bool) (func() error, error) {
	return tmuxOwner(home, note, current, titleNavigator)
}

func tmuxOwner(home string, note Target, current func() bool, resolve func(string) (*Navigator, error)) (func() error, error) {
	socket, _, _ := strings.Cut(os.Getenv("TMUX"), ",")
	if os.Getenv("TMUX") != "" && !filepath.IsAbs(socket) {
		return nil, errEditor
	}
	nav, err := resolve(home)
	if err != nil {
		return nil, err
	}
	if nav == nil {
		if socket != "" || os.Getenv("TMUX_PANE") != "" || os.Getenv("TRAILMIX_TMUX_CLIENT") != "" {
			return nil, errEditor
		}
		return nil, (&Navigator{home: home}).clearForRex(note, nil)
	}
	nav = nav.WithValidatedNote(note.Path).While(current)
	text, err := nav.run(nav.tmux, "-N", "list-panes", "-a", "-F", historicalPanes)
	if err != nil {
		message := strings.TrimSpace(text)
		absent := !strings.Contains(message, "\n") && (strings.HasPrefix(message, "no server running on ") || strings.HasPrefix(message, "error connecting to ") && strings.HasSuffix(message, " (No such file or directory)"))
		if socket != "" || os.Getenv("TMUX_PANE") != "" || os.Getenv("TRAILMIX_TMUX_CLIENT") != "" || !absent {
			return nil, errEditor
		}
		text = ""
	}
	match, err := nav.parsePanes(note, text, "nvim")
	if err != nil {
		return nil, err
	}
	if match.socket == "" {
		return nil, nav.clearForRex(note, match.required)
	}
	if note.Session != "trailmix-"+note.Date {
		return nil, errEditor
	}
	nav.nvim, err = executable("nvim")
	if err != nil {
		return nil, err
	}
	match, err = nav.inspectPanes(note, text, filepath.Base(nav.nvim))
	if err != nil || match.editor.buffer <= 0 {
		return nil, errEditor
	}
	return func() error {
		panes, err := nav.run(nav.tmux, "-N", "list-panes", "-a", "-F", historicalPanes)
		if err != nil {
			return errEditor
		}
		fresh, err := nav.inspectPanes(note, panes, filepath.Base(nav.nvim))
		if err != nil || fresh.window != match.window || fresh.pane != match.pane || fresh.socket != match.socket || fresh.pid != match.pid || fresh.editor != match.editor {
			return errEditor
		}
		if err := nav.showPinned(note, match.socket, fresh.editor); err != nil {
			return err
		}
		if err := nav.check(); err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "Existing tmux editor ready for %q; select %s window %s pane %s manually\n", note.Path, note.Session, match.window, match.pane)
		return nil
	}, nil
}

func (n *Navigator) clearForRex(note Target, required map[string]string) error {
	state, err := n.paneInventory(note, required)
	if err != nil || state.related || state.Loaded != 0 || state.unsafe || state.Conflict {
		return errEditor
	}
	return nil
}

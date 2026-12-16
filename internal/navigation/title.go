package navigation

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// CheckTitleSafety refuses even clean buffers in managed or registered editors.
// A later save could recreate the old filename. Users must close copies in
// unregistered external editors themselves; those cannot be reliably inspected.
func CheckTitleSafety(home string, note Target) error {
	n, err := titleNavigator(home)
	if err != nil {
		return err
	}
	if n == nil {
		return (&Navigator{home: home}).checkManagedTitleSockets(note, nil)
	}
	return n.checkTitlePanes(note)
}

func (n *Navigator) checkTitlePanes(note Target) error {
	panes, err := n.titlePanes()
	if err != nil {
		return err
	}
	for _, p := range panes {
		if p.dead == "0" && (p.id == note.ID || p.path == note.Path) {
			return errors.New("close the meeting's editor pane before changing its title, then retry trailmix title")
		}
	}
	return n.checkManagedTitleSockets(note, panes)
}

func (n *Navigator) checkManagedTitleSockets(note Target, panes []titlePane) error {
	required := map[string]string{}
	for _, pane := range panes {
		if pane.dead == "0" && (pane.id != "" || pane.path != "" || pane.socket != "") {
			if !managedSocket(n.home, pane.socket) || pane.pid == "" || required[pane.socket] != "" {
				return errEditor
			}
			required[pane.socket] = pane.pid
		}
	}
	state, err := n.paneInventory(note, required)
	if err != nil {
		return err
	}
	if state.related {
		return errors.New("close loaded meeting note and sidecar buffers, including hidden or clean buffers, then retry title")
	}
	return nil
}

func titleNavigator(home string) (*Navigator, error) {
	tmux, err := executable("tmux")
	if err != nil {
		return nil, nil
	} // No tmux executable means no managed panes to update.
	if socket, _, _ := strings.Cut(os.Getenv("TMUX"), ","); filepath.IsAbs(socket) {
		tmux, err = pinnedTmux(home, tmux, socket)
		if err != nil {
			return nil, err
		}
	}
	return &Navigator{tmux: tmux, home: home}, nil
}

type titlePane struct{ window, pane, id, path, dead, socket, pid string }

func (n *Navigator) titlePanes() ([]titlePane, error) {
	text, err := run(n.tmux, "-N", "list-panes", "-a", "-F", "#{session_id}:#{window_id}\t#{pane_id}\t#{@trailmix_meeting}\t#{@trailmix_note}\t#{pane_dead}\t#{@trailmix_editor}\t#{pane_pid}")
	if err != nil {
		if strings.Contains(text, "no server running") || strings.Contains(text, "No such file or directory") {
			return nil, nil
		}
		return nil, fmt.Errorf("cannot inspect meeting panes: %w", err)
	}
	var result []titlePane
	if text == "" {
		return result, nil
	}
	for _, line := range strings.Split(text, "\n") {
		f := strings.Split(line, "\t")
		if len(f) != 7 || (f[4] != "0" && f[4] != "1") {
			return nil, errors.New("cannot inspect meeting panes: unexpected tmux response")
		}
		result = append(result, titlePane{f[0], f[1], f[2], f[3], f[4], f[5], f[6]})
	}
	return result, nil
}

// Retitle updates stale pane tags and window names without opening a buffer or
// launching an editor. The caller can call it in reverse when rolling back.
func Retitle(home string, before, after Target) error {
	n, err := titleNavigator(home)
	if err != nil || n == nil {
		return err
	}
	return n.retitle(before, after)
}

func (n *Navigator) retitle(before, after Target) error {
	panes, err := n.titlePanes()
	if err != nil {
		return err
	}
	for _, p := range panes {
		if p.id != before.ID {
			continue
		}
		if p.path != before.Path && p.path != after.Path {
			return errors.New("meeting pane path changed; close its pane and retry")
		}
		if _, err := run(n.tmux, "set-option", "-p", "-t", p.pane, "@trailmix_note", after.Path); err != nil {
			return err
		}
		if _, err := run(n.tmux, "rename-window", "-t", p.window, after.Window); err != nil {
			return err
		}
	}
	return nil
}

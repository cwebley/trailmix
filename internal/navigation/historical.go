package navigation

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Match the only directory aliases accepted by the historical file reader.
func historicalPath(path string) string {
	if runtime.GOOS == "darwin" && (strings.HasPrefix(path, "/tmp/") || strings.HasPrefix(path, "/var/")) {
		return "/private" + path
	}
	return path
}

// RestoreTarget pins one loaded buffer, not the current window or a tmux ID.
type RestoreTarget struct {
	socket, evidence, peers string
	pid, buffer, tick       int
}

var errEditor = errors.New("editor_conflict: need one matching managed note without unresolved recovery")

func SelectRestore(home string, note Target) (RestoreTarget, error) {
	n, err := titleNavigator(home)
	if err != nil || n == nil {
		return RestoreTarget{}, errEditor
	}
	panes, err := run(n.tmux, "-N", "list-panes", "-a", "-F", historicalPanes)
	if err != nil {
		return RestoreTarget{}, errEditor
	}
	match, err := n.inspectPanes(note, panes, "nvim")
	target := match.editor
	if errors.Is(err, errEditor) {
		return RestoreTarget{}, err
	}
	if err != nil || target.buffer <= 0 || target.tick <= 0 {
		return RestoreTarget{}, errEditor
	}
	return target, nil
}

// SelectManagedRestore requires an independently verified workspace owner.
// Inventory still has to identify that same listener and loaded buffer.
func SelectManagedRestore(home string, note Target, socket string, pid int) (RestoreTarget, error) {
	s, err := (&Navigator{home: home}).inventory(note, false)
	if err != nil || s.unsafe || s.Conflict || s.Loaded != 1 || s.endpoints[socket] != pid || s.editor.pid != pid || s.editor.buffer <= 0 || s.editor.tick <= 0 {
		return RestoreTarget{}, errEditor
	}
	s.editor.socket = socket
	return s.editor, nil
}

// Send only selectors and hashes over argv. Neovim verifies the exact saved
// bytes and the changedtick in the same callback as the undoable edit.
func (t RestoreTarget) Restore(note Target, latest, digest, noteDigest string) error {
	nvim, err := executable("nvim")
	if err != nil || checkSocket(t.socket) != nil {
		return errEditor
	}
	data, err := json.Marshal(map[string]any{
		"canonical": historicalPath(note.Path), "canonical_latest": historicalPath(latest), "strict": true,
		"home": filepath.Dir(t.socket), "discovery": t.evidence, "peers": t.peers, "pid": t.pid, "buffer": t.buffer, "tick": t.tick,
		"id": note.ID, "path": note.Path, "latest": latest, "digest": digest, "note_digest": noteDigest,
		"expires": time.Now().UnixMilli() + 2500,
	})
	if err != nil {
		return errEditor
	}
	expr := editorExpr(note, "restore", t.pid, t.buffer, string(data))
	out, err := run(nvim, "--server", t.socket, "--remote-expr", expr)
	if err != nil {
		return errors.New("restore_unconfirmed: inspect the matching buffer before retrying")
	}
	if out != "applied" {
		return errors.New("restore_refused: check the matching buffer, plugin and saved result")
	}
	return nil
}

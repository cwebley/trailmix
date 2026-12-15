package navigation

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// RestoreTarget pins one loaded buffer, not the current window or a tmux ID.
type RestoreTarget struct {
	socket            string
	pid, buffer, tick int
}

var errEditor = errors.New("editor_conflict: need one matching managed note without unresolved recovery")

// WithHistoricalChecks keeps the usual workspace navigation and adds a
// conflict scan before the editor is selected or created.
func (n Navigator) WithHistoricalChecks() *Navigator {
	n.historical = true
	return &n
}

const historicalPanes = "#{session_name}\t#{session_id}:#{window_id}\t#{pane_id}\t#{@trailmix_meeting}\t#{@trailmix_note}\t#{pane_dead}\t#{pane_current_command}\t#{@trailmix_editor}\t#{pane_pid}"

// The managed tmux launcher execs Neovim directly. Don't target a registered
// copy in an unrelated editor, or launch over a stale or ambiguous pane.
func inspectHistorical(home string, note Target, panes, command string) (RestoreTarget, error) {
	var none RestoreTarget
	state, err := RecapEditors(home, note)
	if err != nil || state.Conflict {
		return none, errEditor
	}
	found := false
	for _, line := range strings.Split(panes, "\n") {
		if line == "" {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) != 9 {
			return none, errEditor
		}
		if f[5] == "1" || f[3] != note.ID && f[4] != note.Path {
			continue
		}
		if found || f[0] != note.Session || f[3] != note.ID || f[4] != note.Path || f[5] != "0" || f[6] != command || filepath.Dir(f[7]) != home || !strings.HasPrefix(filepath.Base(f[7]), "e-") || !strings.HasSuffix(f[7], ".sock") {
			return none, errEditor
		}
		found = true
		if state.Loaded != 0 && (state.editor.socket != f[7] || strconv.Itoa(state.editor.pid) != f[8]) {
			return none, errEditor
		}
	}
	if !found && state.Loaded != 0 {
		return none, errEditor
	}
	return state.editor, nil
}

func SelectRestore(home string, note Target) (RestoreTarget, error) {
	n, err := titleNavigator(home)
	if err != nil || n == nil {
		return RestoreTarget{}, errEditor
	}
	panes, err := run(n.tmux, "-N", "list-panes", "-a", "-F", historicalPanes)
	if err != nil {
		return RestoreTarget{}, errEditor
	}
	target, err := inspectHistorical(home, note, panes, "nvim")
	if err != nil || target.buffer <= 0 || target.tick <= 0 {
		return RestoreTarget{}, errEditor
	}
	return target, nil
}

// Send only selectors and hashes over argv. Neovim verifies the exact saved
// bytes and the changedtick in the same callback as the undoable edit.
func (t RestoreTarget) Restore(note Target, latest, digest, noteDigest string) error {
	nvim, err := executable("nvim")
	if err != nil {
		return errEditor
	}
	data, err := json.Marshal(map[string]any{"pid": t.pid, "buffer": t.buffer, "tick": t.tick, "id": note.ID, "path": note.Path, "latest": latest, "digest": digest, "note_digest": noteDigest, "expires": time.Now().UnixMilli() + 2500})
	if err != nil {
		return errEditor
	}
	expr := `luaeval('require("trailmix.recap").restore_saved(vim.json.decode(_A))', '` + strings.ReplaceAll(string(data), "'", "''") + `')`
	out, err := run(nvim, "--server", t.socket, "--remote-expr", expr)
	if err != nil {
		return errors.New("restore_unconfirmed: inspect the matching buffer before retrying")
	}
	if out != "applied" {
		return errors.New("restore_refused: check the matching buffer, plugin and saved result")
	}
	return nil
}

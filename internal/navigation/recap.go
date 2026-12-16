package navigation

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// RecapEditorState describes known editor copies without changing any buffer.
// Notes is present only for one unambiguous, associated main-note buffer.
// Arbitrary external editors cannot be discovered reliably. Recap generation
// never writes the main note. Automatic naming also uses CheckTitleSafety.
type RecapEditorState struct {
	endpoints       map[string]int
	related, unsafe bool
	editor          RestoreTarget
	Notes           *string
	Loaded          int
	Conflict        bool
	Reason          string
	// SwapPaths includes current and known recovery files for the main note,
	// its sidecars, and copies with the same meeting identity.
	SwapPaths []string
}

type recapEditorRegistration struct {
	PID    int    `json:"pid"`
	Socket string `json:"socket"`
}

func readRegistration(path string) ([]byte, error) {
	const limit = 65536
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errEditor
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(data) > limit {
		return nil, errEditor
	}
	return data, nil
}

// recapEditorSockets returns managed and registered endpoints. A nonzero PID
// makes the endpoint required and lets callers verify its process identity.
func recapEditorSockets(home string) (map[string]int, string, error) {
	sockets := map[string]int{}
	// Pin names and registration bytes (including stale records) so the
	// restore callback can detect changes without querying peer editors.
	var evidence []string
	// Enumerate literal directories: TRAILMIX_HOME may itself contain glob
	// characters, which must not broaden or hide editor discovery.
	entries, err := os.ReadDir(home)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, "", err
	}
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasPrefix(entry.Name(), "e-") && strings.HasSuffix(entry.Name(), ".sock") {
			sockets[filepath.Join(home, entry.Name())] = 0
			evidence = append(evidence, entry.Name())
		}
	}
	root := filepath.Join(home, "recap-editors")
	if info, err := os.Lstat(root); err == nil && !info.IsDir() {
		return nil, "", errEditor
	}
	registrations, err := os.ReadDir(root)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, "", err
	}
	for _, entry := range registrations {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		path := filepath.Join(root, entry.Name())
		data, err := readRegistration(path)
		if err != nil {
			return nil, "", fmt.Errorf("read editor registration: %w", err)
		}
		evidence = append(evidence, fmt.Sprintf("%s:%x", entry.Name(), sha256.Sum256(data)))
		var editor recapEditorRegistration
		if json.Unmarshal(data, &editor) != nil || editor.PID < 2 || !filepath.IsAbs(editor.Socket) || filepath.Base(path) != strconv.Itoa(editor.PID)+".json" {
			return nil, "", fmt.Errorf("invalid recap editor registration: %s", path)
		}
		if err := syscall.Kill(editor.PID, 0); errors.Is(err, syscall.ESRCH) {
			continue // A crashed editor can leave a registration behind.
		} else if err != nil {
			return nil, "", fmt.Errorf("inspect registered editor: %w", err)
		}
		if other := sockets[editor.Socket]; other != 0 && other != editor.PID {
			return nil, "", errEditor
		}
		sockets[editor.Socket] = editor.PID
	}
	slices.Sort(evidence)
	return sockets, fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(evidence, "\n")))), nil
}

func RecapEditors(home string, note Target) (RecapEditorState, error) {
	return (&Navigator{home: home}).inventory(note, true)
}

// Match libuv's numeric stat representation, including on 64-bit inodes.
func listenerIdentity(socket string) (string, error) {
	var stat unix.Stat_t
	if err := unix.Lstat(socket, &stat); err != nil {
		return "", err
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFSOCK || stat.Uid != uint32(os.Geteuid()) {
		return "", errEditor
	}
	return fmt.Sprintf("%.0f:%.0f:%d:%d", float64(stat.Dev), float64(stat.Ino), stat.Ctim.Sec, stat.Ctim.Nsec), nil
}

type peerPin struct {
	Identity   string `json:"identity"`
	PID        int    `json:"pid"`
	Generation int    `json:"generation"`
}

type editorInventory struct {
	Generation      int `json:"generation"`
	Related, Unsafe *bool
	PID             int      `json:"pid"`
	Swaps           []string `json:"swaps"`
	Matches         []struct {
		Buffer, Tick int
		Associated   bool   `json:"associated"`
		Notes        string `json:"notes"`
		Reason       string `json:"reason"`
	} `json:"matches"`
}

func (n *Navigator) inventory(note Target, snapshot bool) (RecapEditorState, error) {
	var state RecapEditorState
	if !filepath.IsAbs(note.Path) || note.ID == "" {
		return state, errors.New("invalid meeting editor association")
	}
	sockets, evidence, err := recapEditorSockets(n.home)
	if err != nil {
		return state, err
	}
	state.editor.evidence = evidence
	state.endpoints = map[string]int{}
	nvim := n.nvim
	if len(sockets) > 0 && nvim == "" {
		nvim, err = executable("nvim")
	}
	if err != nil {
		return state, err
	}
	seen := map[int]editorInventory{}
	peers := map[string]peerPin{}
	// Compare two bounded observations for mutation. Reverse the order so
	// that an early clear reply is rechecked after slower peers respond.
	order := slices.Sorted(maps.Keys(sockets))
	if !snapshot && len(order) > 1 {
		reverse := slices.Clone(order)
		slices.Reverse(reverse)
		order = append(order, reverse...)
	}
	for _, socket := range order {
		expectedPID := sockets[socket]
		if previous := state.endpoints[socket]; previous != 0 {
			expectedPID = previous
		}
		// An optional editor can exit after discovery, before either stat.
		optional := snapshot && expectedPID == 0
		if err := checkSocket(socket); err != nil {
			if optional && errors.Is(err, os.ErrNotExist) {
				continue
			}
			return state, err
		}
		identity, err := listenerIdentity(socket)
		if err != nil {
			if optional && errors.Is(err, os.ErrNotExist) {
				continue
			}
			return state, err
		}
		connection, err := net.DialTimeout("unix", socket, 150*time.Millisecond)
		if err != nil {
			// A stale, unregistered socket can be ignored for a read-only
			// snapshot, but cannot establish closure for an open or rename.
			if optional && (errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, os.ErrNotExist)) {
				continue
			}
			if errors.Is(err, syscall.ECONNREFUSED) {
				return state, fmt.Errorf("%w; cannot reach editor socket %q; retry after startup or remove the stale socket only after confirming its editor has exited", errEditor, socket)
			}
			return state, fmt.Errorf("cannot inspect editor %s: %w", socket, err)
		}
		connection.Close()
		action := "inspect"
		if snapshot {
			action = "snapshot"
		}
		out, err := n.run(nvim, "--server", socket, "--remote-expr", editorExpr(note, action, expectedPID, 0, ""))
		if err != nil {
			return state, errors.New("cannot inspect editor")
		}
		var response editorInventory
		if json.Unmarshal([]byte(out), &response) != nil || response.PID < 2 || response.Related == nil || response.Unsafe == nil || response.Matches == nil || response.Swaps == nil || (expectedPID != 0 && response.PID != expectedPID) {
			return state, errors.New("recap editor identity changed or returned invalid state")
		}
		if old, ok := peers[socket]; ok && old.Identity != identity {
			return state, errEditor
		}
		peers[socket] = peerPin{identity, response.PID, response.Generation}
		state.endpoints[socket] = response.PID
		state.related = state.related || *response.Related
		state.unsafe = state.unsafe || *response.Unsafe
		if first, ok := seen[response.PID]; ok {
			if !reflect.DeepEqual(first, response) {
				return state, errEditor
			}
			continue
		}
		seen[response.PID] = response
		for _, path := range response.Swaps {
			if !filepath.IsAbs(path) {
				return state, errors.New("editor returned a non-absolute swap path")
			}
			state.SwapPaths = append(state.SwapPaths, path)
		}
		for _, match := range response.Matches {
			state.Loaded++
			if !match.Associated {
				state.Conflict, state.Reason = true, "a loaded meeting copy does not match the associated main note"
				if match.Reason != "" {
					state.Reason = match.Reason
				}
			} else {
				state.editor = RestoreTarget{socket: socket, pid: response.PID, buffer: match.Buffer, tick: match.Tick, evidence: evidence}
				if snapshot {
					state.Notes = &match.Notes
				}
			}
		}
	}
	if !snapshot {
		// Registration can change while an earlier editor services RPC.
		// Never authorize a mutation from an incomplete round.
		for socket, peer := range peers {
			if identity, err := listenerIdentity(socket); err != nil || identity != peer.Identity {
				return state, errEditor
			}
		}
		// Keep RestoreTarget comparable across both selection passes.
		data, err := json.Marshal(peers)
		if err != nil {
			return state, err
		}
		state.editor.peers = string(data)
		after, again, err := recapEditorSockets(n.home)
		if err != nil || evidence != again || !maps.Equal(sockets, after) {
			return state, errEditor
		}
	}
	if state.Loaded > 1 {
		state.Conflict, state.Reason = true, "more than one editor buffer has this meeting identity"
	}
	if state.Conflict {
		state.Notes = nil
	}
	return state, nil
}

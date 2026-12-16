package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Workspace is optional so unrelated config updates don't introduce a key
// that older strict readers reject. Read validates every explicit choice.
type Workspace struct {
	Version   int     `json:"version"`
	Backend   string  `json:"backend"`
	RexSocket *string `json:"rex_socket,omitempty"`
}

func (s Settings) RexSocket() *string {
	if s.Workspace == nil {
		return nil
	}
	return s.Workspace.RexSocket
}

func (w Workspace) validate() error {
	if w.Version != 1 || (w.Backend != "tmux" && w.Backend != "rex") {
		return errors.New("workspace requires version 1 and backend tmux or rex")
	}
	if p := w.RexSocket; p != nil && (!filepath.IsAbs(*p) || filepath.Clean(*p) != *p || *p == "/" || len(*p) >= 104 || strings.IndexFunc(*p, unicode.IsControl) >= 0) {
		return errors.New("workspace.rex_socket must be a clean absolute local socket path under 104 bytes")
	}
	return nil
}

func (s Settings) WorkspaceBackend() string {
	if s.Workspace == nil {
		return "tmux"
	}
	return s.Workspace.Backend
}

// A dangling file or directory link is not a missing preference. Walk up
// through absent components until we find an existing, resolvable parent.
func checkMissing(path string) error {
	if _, err := os.Lstat(path); err == nil {
		return errors.New("settings file changed or symbolic link is broken")
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for {
		path = filepath.Dir(path)
		_, err := os.Lstat(path)
		if !errors.Is(err, os.ErrNotExist) {
			if err != nil {
				return err
			}
			if _, err := os.Stat(path); err != nil {
				return err
			}
			return nil
		}
		if filepath.Dir(path) == path {
			return err
		}
	}
}

// encoding/json merges duplicate fields and treats null as a no-op for
// defaulted scalars. Check the shape before decoding over legacy defaults.
func validSettingsJSON(data []byte) bool {
	if !utf8.Valid(data) || !pairedEscapes(data) {
		return false
	}
	d := json.NewDecoder(bytes.NewReader(data))
	if first, err := d.Token(); err != nil || first != json.Delim('{') || !settingsObject(d) {
		return false
	}
	_, err := d.Token()
	return err == io.EOF
}

// encoding/json silently replaces unpaired UTF-16 escapes with U+FFFD.
// Skip escaped backslashes. The decoder checks the rest of the syntax.
func pairedEscapes(data []byte) bool {
	for i := 0; i+5 < len(data); i++ {
		if data[i] != '\\' {
			continue
		}
		i++
		if data[i] != 'u' {
			continue
		}
		code, _ := strconv.ParseUint(string(data[i+1:i+5]), 16, 16)
		if code < 0xd800 || code > 0xdfff {
			continue
		}
		if code >= 0xdc00 || i+11 > len(data) || string(data[i+5:i+7]) != `\u` {
			return false
		}
		low, _ := strconv.ParseUint(string(data[i+7:i+11]), 16, 16)
		if low < 0xdc00 || low > 0xdfff {
			return false
		}
		i += 10
	}
	return true
}

func settingsObject(d *json.Decoder) bool {
	seen := map[string]bool{}
	for d.More() {
		key, err := d.Token()
		name, ok := key.(string)
		if err != nil || !ok || len(name) != utf8.RuneCountInString(name) {
			return false
		}
		name = strings.ToLower(name)
		if seen[name] {
			return false
		}
		seen[name] = true
		value, err := d.Token()
		if err != nil || value == nil {
			return false
		}
		switch value {
		case json.Delim('{'):
			if !settingsObject(d) {
				return false
			}
		case json.Delim('['): // The only arrays in settings are argv.
			for d.More() {
				arg, err := d.Token()
				if _, ok := arg.(string); err != nil || !ok {
					return false
				}
			}
			if end, err := d.Token(); err != nil || end != json.Delim(']') {
				return false
			}
		}
	}
	end, err := d.Token()
	return err == nil && end == json.Delim('}')
}

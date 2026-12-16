package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
)

// Proposal is a read-only preview until Apply. Discard it to cancel.
type Proposal struct {
	path    string
	home    string
	before  snapshot
	next    []byte
	changes []Change
}

// Change values are JSON literals except for redacted command arrays.
type Change struct{ Key, Before, After string }

func (p *Proposal) Preview() []Change { return slices.Clone(p.changes) }
func (p Proposal) String() string     { return fmt.Sprint(p.changes) }
func (p Proposal) GoString() string   { return p.String() }

// Propose validates the whole document before and after editing. Patch only
// requested leaves: don't pin implicit defaults or introduce new sections.
func Propose(edits ...Edit) (*Proposal, error) {
	home := os.Getenv("HOME") // also supplies the implicit notes_root under absolute XDG
	path, err := Path()
	if err != nil {
		return nil, err
	}
	dir, err := walk(path, nil)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	before, err := dir.read()
	if err != nil {
		return nil, err
	}
	current, err := decode(path, before.data)
	if err != nil {
		return nil, err
	}
	effective, err := json.Marshal(current)
	if err != nil {
		return nil, err
	}
	var defaults map[string]any
	if err := json.Unmarshal(effective, &defaults); err != nil {
		return nil, err
	}
	stored := map[string]any{}
	if before.data != nil {
		d := json.NewDecoder(bytes.NewReader(before.data))
		d.UseNumber()
		if err := d.Decode(&stored); err != nil {
			return nil, err
		}
	}
	p := &Proposal{path: path, home: home, before: before}
	seen := map[string]bool{}
	for _, edit := range edits {
		if seen[edit.Key] {
			return nil, errors.New("duplicate setting")
		}
		seen[edit.Key] = true
		value, err := edit.parse()
		if err != nil {
			return nil, err
		}
		old, key := leaf(defaults, edit.Key)
		prior := old[key]
		if edit.Key == "workspace.backend" {
			prior = current.WorkspaceBackend()
		}
		if prior == nil {
			prior = ""
		} // omitted template and microphone
		from, err := json.Marshal(prior)
		if err != nil {
			return nil, err
		}
		to, err := json.Marshal(value)
		if err != nil {
			return nil, err
		}
		if bytes.Equal(from, to) {
			continue
		}
		object, name := leaf(stored, edit.Key)
		if strings.HasPrefix(edit.Key, "workspace.") && len(object) == 0 {
			object["version"] = 1
			object["backend"] = current.WorkspaceBackend()
		}
		if edit.Key == "workspace.rex_socket" && value == "" {
			delete(object, name)
		} else {
			object[name] = value
		}
		change := Change{edit.Key, string(from), string(to)}
		if strings.HasSuffix(edit.Key, ".command") {
			change.Before, change.After = "[redacted]", "[redacted]"
		}
		p.changes = append(p.changes, change)
	}
	data, err := json.MarshalIndent(stored, "", "  ")
	if err != nil {
		return nil, err
	}
	p.next = append(data, '\n')
	if _, err := decode(path, p.next); err != nil {
		return nil, err
	}
	return p, nil
}

// Match encoding/json's case-insensitive field lookup without renaming keys.
func leaf(object map[string]any, key string) (map[string]any, string) {
	name, rest, nested := strings.Cut(key, ".")
	for k := range object {
		if strings.EqualFold(k, name) {
			name = k
			break
		}
	}
	if !nested {
		return object, name
	}
	if object[name] == nil {
		object[name] = map[string]any{}
	}
	return leaf(object[name].(map[string]any), rest)
}

type snapshot struct {
	parent  os.FileInfo
	missing int
	file    os.FileInfo
	data    []byte
}

func (s snapshot) matches(other snapshot) bool {
	if s.file == nil || other.file == nil {
		return s.file == other.file
	}
	return os.SameFile(s.file, other.file) && s.file.ModTime() == other.file.ModTime() && bytes.Equal(s.data, other.data)
}

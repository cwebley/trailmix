package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

func TestWorkspacePreference(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "relative")
	path, err := Path()
	if err != nil || path != home+"/.config/trailmix/settings.json" {
		t.Fatal(path, err)
	}
	s, err := Read()
	if err != nil || s.WorkspaceBackend() != "tmux" || s.Terminal.Focus != "auto" || !slices.Equal(s.Terminal.Command, DefaultTerminalCommand) {
		t.Fatal(s, err)
	}
	if entries, err := os.ReadDir(home); err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.Mkdir(home+"/.config", 0700))
	must(os.Symlink("../managed", filepath.Dir(path)))
	if _, err := Read(); err == nil {
		t.Fatal("dangling directory link")
	}
	must(os.Mkdir(home+"/managed", 0700))
	must(os.Symlink("../preferences", path))
	if _, err := Read(); err == nil {
		t.Fatal("dangling file link")
	}
	for _, explicit := range []bool{false, true} {
		body := `{"terminal":{"command":["term","two words","{target}"],"focus":"none"}`
		if explicit {
			body += `,"workspace":{"version":1,"backend":"tmux"}`
		}
		body += "}"
		must(os.WriteFile(home+"/preferences", []byte(body), 0600))
		before, err := os.Stat(path)
		must(err)
		s, err := Read()
		must(err)
		if s.WorkspaceBackend() != "tmux" || s.Terminal.Focus != "none" || !slices.Equal(s.Terminal.Command, []string{"term", "two words", "{target}"}) {
			t.Fatal(s)
		}
		encoded, err := json.Marshal(s)
		must(err)
		if strings.Contains(string(encoded), `"workspace"`) != explicit {
			t.Fatal(string(encoded))
		}
		after, err := os.Stat(path)
		must(err)
		data, err := os.ReadFile(path)
		must(err)
		if !os.SameFile(before, after) || before.ModTime() != after.ModTime() || string(data) != body {
			t.Fatal("changed preferences")
		}
		for _, link := range []string{path, filepath.Dir(path)} {
			if _, err := os.Readlink(link); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestTerminalDefaultsSurviveReads(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("XDG_CONFIG_HOME", root)
	if err := os.Mkdir(root+"/trailmix", 0700); err != nil {
		t.Fatal(err)
	}
	path := root + "/trailmix/settings.json"
	write := func(body string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	want := slices.Clone(DefaultTerminalCommand)
	original, err := Read()
	if err != nil {
		t.Fatal(err)
	}
	write(`{"terminal":{"command":["custom"]}}`)
	custom, err := Read()
	if err != nil {
		t.Fatal(err)
	}
	var readers sync.WaitGroup
	for range 8 {
		readers.Go(func() {
			s, err := Read()
			if err != nil || !slices.Equal(s.Terminal.Command, []string{"custom"}) {
				t.Error(s, err)
			}
		})
	}
	readers.Wait()
	write(`{"terminal":{"command":["rejected"]},"workspace":{"version":2,"backend":"tmux"}}`)
	if _, err := Read(); err == nil {
		t.Fatal("accepted unsupported version")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	missing, err := Read()
	if err != nil {
		t.Fatal(err)
	}
	write(`{"terminal":{"focus":"none"}}`)
	partial, err := Read()
	if err != nil {
		t.Fatal(err)
	}
	for _, got := range [][]string{DefaultTerminalCommand, original.Terminal.Command, missing.Terminal.Command, partial.Terminal.Command} {
		if !slices.Equal(got, want) {
			t.Fatalf("default argv changed: %q", got)
		}
	}
	if !slices.Equal(custom.Terminal.Command, []string{"custom"}) {
		t.Fatal(custom.Terminal.Command)
	}
}

func TestWorkspaceRejectsAmbiguousSettings(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("XDG_CONFIG_HOME", root)
	if err := os.Mkdir(root+"/trailmix", 0700); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{
		``, `null`, `[]`, `{} {}`, `{}x`, `{"required":true}`, `{"workspace":null}`, `{"workspace":{}}`,
		`{"workspace":{"version":1}}`, `{"workspace":{"backend":"tmux"}}`, `{"workspace":{"version":2,"backend":"tmux"}}`,
		`{"workspace":{"version":1,"backend":"rex","rex_socket":""}}`, `{"workspace":{"version":1,"backend":"other"}}`, `{"workspace":{"version":1,"backend":"tmux","future":true}}`,
		`{"workspace":{"version":2,"Version":1,"backend":"tmux"}}`, `{"workspace":{},"WORKSPACE":{"version":1,"backend":"tmux"}}`,
		`{"terminal":{"focus":null}}`, `{"terminal":{"command":["term",null]}}`, `{"terminal":{"focus":"none","focus":"auto"}}`,
	} {
		if err := os.WriteFile(root+"/trailmix/settings.json", []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Read(); err == nil {
			t.Errorf("accepted %q", body)
		}
	}
}

package settings

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func fixture(t *testing.T, body string) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home+"/xdg")
	path, err := Path()
	must(t, err)
	if body != "" {
		must(t, os.MkdirAll(filepath.Dir(path), 0700))
		must(t, os.WriteFile(path, []byte(body), 0600))
	}
	return path
}

func content(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	must(t, err)
	return string(data)
}

func TestCancelAndNoChanges(t *testing.T) {
	path := fixture(t, "")
	edit := Edit{"notes_root", "~/new notes"}
	p, err := Propose(edit, Edit{"terminal.focus", "auto"})
	must(t, err)
	changes := p.Preview()
	if len(changes) != 1 || changes[0].Key != edit.Key || changes[0].After != fmt.Sprintf("%q", os.Getenv("HOME")+"/new notes") {
		t.Fatal(changes)
	}
	noop, err := Propose(Edit{"recap.auto_name", "true"})
	must(t, err)
	must(t, noop.Apply())
	if _, err := Propose(edit, edit); err == nil {
		t.Fatal("duplicate edit")
	}
	for _, value := range []string{`["SECRET",null]`, `["SECRET","\ud800"]`, `["SECRET",{}]`, `["SECRET"] true`, `[]`, "[\"\xff\"]"} {
		if err := Run([]string{"set", "assistant.command", value}); err == nil || strings.Contains(err.Error(), "SECRET") {
			t.Fatal(value, err)
		}
	}
	if entries, err := os.ReadDir(os.Getenv("HOME")); err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
	must(t, p.Apply())
	for _, name := range []string{path, path + ".lock", filepath.Dir(path), os.Getenv("XDG_CONFIG_HOME")} {
		info, err := os.Stat(name)
		must(t, err)
		if info.Mode().Perm()&0077 != 0 {
			t.Fatal(name, info.Mode())
		}
	}
	if strings.Contains(content(t, path), "terminal") || strings.Contains(content(t, path), "workspace") {
		t.Fatal("pinned implicit default")
	}
}

func TestNoOpChecksSnapshot(t *testing.T) {
	for _, body := range []string{"", "{}", `{"recap":{"enabled":false}}`} {
		path := fixture(t, body)
		value, other := "true", "false"
		if strings.Contains(body, "false") {
			value, other = other, value
		}
		p, err := Propose(Edit{"recap.enabled", value})
		must(t, err)
		if len(p.Preview()) != 0 {
			t.Fatal(p.Preview())
		}
		must(t, p.Apply())
		if _, err := os.Stat(path + ".lock"); !os.IsNotExist(err) {
			t.Fatal("created lock", err)
		}
		must(t, Run([]string{"set", "recap.enabled", other}))
		if err := p.Apply(); !errors.Is(err, stale) {
			t.Fatal("confirmed stale value", err)
		}
	}
}

func TestChangedHomeInvalidatesDefault(t *testing.T) {
	fixture(t, "")
	home := os.Getenv("HOME")
	root := Edit{"notes_root", filepath.Join(home, "Documents", "TrailMix")}
	noop, err := Propose(root)
	must(t, err)
	mixed, err := Propose(root, Edit{"microphone", "mic"})
	must(t, err)
	t.Setenv("HOME", t.TempDir()) // XDG_CONFIG_HOME is still absolute and unchanged.
	for _, p := range []*Proposal{noop, mixed} {
		if !errors.Is(p.Apply(), stale) {
			t.Fatal("confirmed changed default", p)
		}
	}
	if entries, err := os.ReadDir(home); err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
}

func TestInvalidExpandedPath(t *testing.T) {
	const body = `{"notes_root":"/notes"}`
	path := fixture(t, body)
	t.Setenv("HOME", "/invalid-\xff")
	if err := Run([]string{"set", "template", "~/template"}); err == nil || content(t, path) != body {
		t.Fatal("accepted malformed expansion", err)
	}
	if _, err := os.Stat(path + ".lock"); !os.IsNotExist(err) {
		t.Fatal("created lock", err)
	}
}

func TestAssistantExecutablePaths(t *testing.T) {
	path := fixture(t, "{}")
	for _, value := range []string{`["./SECRET"]`, `["bin/SECRET","arg"]`} {
		err := Run([]string{"set", "assistant.command", value})
		if err == nil || strings.Contains(err.Error(), "SECRET") || content(t, path) != "{}" {
			t.Fatal(err)
		}
	}
	for _, value := range []string{`["runner"]`, `["/absolute/runner"]`} {
		must(t, Run([]string{"set", "assistant.command", value}))
	}
	const bad = `{"assistant":{"command":["bin/SECRET"]}}`
	must(t, os.WriteFile(path, []byte(bad), 0600))
	err := Run([]string{"set", "microphone", "mic"})
	if err == nil || strings.Contains(err.Error(), "SECRET") || content(t, path) != bad {
		t.Fatal(err)
	}
}

func TestPreviewAndSparseUpdate(t *testing.T) {
	const body = `{"Terminal":{"Command":["term","two words","{target}","SECRET","\ud83d\ude00","\\ud800"]},"workspace":{"version":1,"backend":"tmux"},"assistant":{"command":["SECRET-old"],"timeout_seconds":7},"recap":{"enabled":false}}`
	path := fixture(t, body)
	p, err := Propose(Edit{"terminal.focus", "none"}, Edit{"assistant.command", `["SECRET-new","a b"]`}, Edit{"recap.enabled", "false"})
	must(t, err)
	want := []Change{{"terminal.focus", `"auto"`, `"none"`}, {"assistant.command", "[redacted]", "[redacted]"}}
	if !slices.Equal(p.Preview(), want) || strings.Contains(fmt.Sprintf("%v %#v", p, p), "SECRET") {
		t.Fatal(p.Preview())
	}
	if content(t, path) != body {
		t.Fatal("preview wrote")
	}
	if _, err := os.Stat(path + ".lock"); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	must(t, p.Apply())
	must(t, Run([]string{"set", "recap.auto_name", "false"}))
	s, err := Read()
	must(t, err)
	if !slices.Equal(s.Terminal.Command, []string{"term", "two words", "{target}", "SECRET", "😀", `\ud800`}) || s.Terminal.Focus != "none" || s.Workspace == nil || !slices.Equal(s.Assistant.Command, []string{"SECRET-new", "a b"}) || s.Assistant.TimeoutSeconds != 7 || s.Recap.Enabled || s.Recap.AutoName {
		t.Fatal(s)
	}
	if strings.Contains(content(t, path), "transcription") {
		t.Fatal("added unrelated key")
	}
	p, err = Propose(Edit{"terminal.command", `["SECRET-other"]`})
	must(t, err)
	if strings.Contains(fmt.Sprint(p.Preview()), "SECRET") {
		t.Fatal("terminal argv exposed")
	}
}

func TestRexWorkspaceEdits(t *testing.T) {
	path := fixture(t, "")
	set := func(key, value string) error { return Run([]string{"set", "workspace." + key, value}) }
	must(t, set("rex_socket", "/private/test naïve.sock"))
	s, err := Read()
	must(t, err)
	if s.WorkspaceBackend() != "tmux" || *s.RexSocket() != "/private/test naïve.sock" {
		t.Fatal(s.Workspace)
	}
	pending, err := Propose(Edit{"workspace.backend", "rex"})
	must(t, err)
	must(t, set("rex_socket", ""))
	if pending.Apply() == nil {
		t.Fatal("stale switch")
	}
	must(t, set("backend", "rex"))
	s, err = Read()
	must(t, err)
	if s.WorkspaceBackend() != "rex" || s.RexSocket() != nil {
		t.Fatal(s.Workspace)
	}
	before := content(t, path)
	for _, bad := range []string{"relative", "unix:///remote", "/", "/a/../b", "/a\nb", "/" + strings.Repeat("a", 103)} {
		if set("rex_socket", bad) == nil || content(t, path) != before {
			t.Fatal("bad override", bad)
		}
	}
	if set("backend", "") == nil {
		t.Fatal("cleared backend")
	}
	must(t, os.Rename(path, path+".source"))
	must(t, os.Symlink(path+".source", path))
	if set("backend", "tmux") == nil || content(t, path) != before {
		t.Fatal("overwrote linked settings")
	}
}

func TestInvalidFileBlocksSet(t *testing.T) {
	path := fixture(t, "{}")
	for _, body := range []string{"", `{} {}`, `{"terminal":{"focus":"none","Focus":"auto"}}`, `{"assistant":{"SECRET":1}}`, `{"recap":null}`, `{"template":"\udc00"}`, `{"workspace":{"backend":"rex","version":2}}`, `{"terminal":{"command":["SECRET",null]}}`} {
		must(t, os.WriteFile(path, []byte(body), 0600))
		err := Run([]string{"set", "microphone", "mic"})
		if err == nil || strings.Contains(err.Error(), "SECRET") || content(t, path) != body {
			t.Fatal(body, err)
		}
		if _, err := os.Stat(path + ".lock"); !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
}

func TestManagedSettings(t *testing.T) {
	for _, kind := range []string{"file", "broken", "dir", "root", "broken root", "lock", "hardlink", "read only", "denied directory", "shared directory", "fifo"} {
		t.Run(kind, func(t *testing.T) {
			path := fixture(t, "{}")
			p, err := Propose(Edit{"microphone", "mic"})
			must(t, err)
			dir := filepath.Dir(path)
			source := os.Getenv("HOME") + "/managed"
			switch kind {
			case "file", "broken", "dir", "root", "broken root":
				link := path
				if kind == "dir" {
					link = dir
				}
				if strings.Contains(kind, "root") {
					link = filepath.Dir(dir)
				}
				must(t, os.Rename(link, source))
				target := source
				if strings.Contains(kind, "broken") {
					target += "-missing"
				}
				must(t, os.Symlink(target, link))
				defer func() {
					if got, err := os.Readlink(link); err != nil || got != target {
						t.Fatal(got, err)
					}
				}()
				source += strings.TrimPrefix(path, link)
			case "lock":
				must(t, os.Symlink(path, path+".lock"))
				source = path
			case "hardlink":
				must(t, os.Link(path, source))
			case "read only":
				must(t, os.Chmod(path, 0400))
				source = path
			case "denied directory", "shared directory":
				mode := os.FileMode(0500)
				if kind == "shared directory" {
					mode = 0777
				}
				must(t, os.Chmod(dir, mode))
				defer os.Chmod(dir, 0700)
				source = path
			case "fifo":
				must(t, os.Rename(path, source))
				must(t, unix.Mkfifo(path, 0600))
			}
			if kind != "fifo" && !strings.Contains(kind, "broken") {
				_, err := Read()
				must(t, err)
			}
			if err := p.Apply(); err == nil {
				t.Fatal("applied stale preview")
			}
			if err := Run([]string{"set", "microphone", "mic"}); err == nil || !strings.Contains(err.Error(), "manually") {
				t.Fatal(err)
			}
			if content(t, source) != "{}" {
				t.Fatal("edited managed file")
			}
		})
	}
}

func TestCompetingEdits(t *testing.T) {
	for _, body := range []string{"", "{}"} {
		path := fixture(t, body)
		a, err := Propose(Edit{"microphone", "one"})
		must(t, err)
		b, err := Propose(Edit{"microphone", "two"})
		must(t, err)
		results := make(chan error, 2)
		go func() { results <- a.Apply() }()
		go func() { results <- b.Apply() }()
		if x, y := <-results, <-results; (x == nil) == (y == nil) {
			t.Fatal(x, y)
		}
		s, err := Read()
		must(t, err)
		if s.Microphone != "one" && s.Microphone != "two" {
			t.Fatal(s)
		}
		p, err := Propose(Edit{"template", "/new"})
		must(t, err)
		data := content(t, path)
		must(t, os.WriteFile(path+".other", []byte(data), 0600))
		must(t, os.Rename(path+".other", path))
		if !errors.Is(p.Apply(), stale) {
			t.Fatal("missed new inode")
		}
		p, err = Propose(Edit{"template", "/new"})
		must(t, err)
		must(t, os.WriteFile(path, []byte("{}"), 0600))
		if !errors.Is(p.Apply(), stale) || content(t, path) != "{}" {
			t.Fatal("missed in-place edit")
		}
	}
}

func TestRestrictiveUmask(t *testing.T) {
	if os.Getenv("TRAILMIX_TEST_UMASK") == "child" {
		for _, kind := range []string{"existing lock", "missing lock", "missing roots"} {
			t.Run(kind, func(t *testing.T) {
				body := "{}"
				if kind == "missing roots" {
					body = ""
				}
				path := fixture(t, body)
				if kind == "existing lock" {
					must(t, os.WriteFile(path+".lock", nil, 0600))
				}
				p, err := Propose(Edit{"assistant.command", `["SECRET"]`})
				must(t, err)
				old := unix.Umask(0277)
				err = p.Apply()
				unix.Umask(old)
				if err == nil || !strings.Contains(err.Error(), "umask") || strings.Contains(err.Error(), "SECRET") {
					t.Fatal(err)
				}
				if body == "" {
					if _, err := os.Stat(os.Getenv("XDG_CONFIG_HOME")); !os.IsNotExist(err) {
						t.Fatal("left unusable directory", err)
					}
				} else {
					entries, err := os.ReadDir(filepath.Dir(path))
					must(t, err)
					if len(entries) != 2 || content(t, path) != body || content(t, path+".lock") != "" {
						t.Fatal("unexpected settings files", entries)
					}
				}
				must(t, Run([]string{"set", "microphone", "mic"}))
			})
		}
		return
	}
	exe, err := os.Executable()
	must(t, err)
	cmd := exec.Command(exe, "-test.run=^TestRestrictiveUmask$")
	cmd.Env = append(os.Environ(), "TRAILMIX_TEST_UMASK=child")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("umask fixture: %v: %s", err, out)
	}
}

func TestLateLinkDoesNotReplaceManagedSource(t *testing.T) {
	path := fixture(t, "")
	p, err := Propose(Edit{"microphone", "new"})
	must(t, err)
	target := os.Getenv("HOME") + "/dotfile"
	must(t, os.WriteFile(target, []byte("{}"), 0600))
	err = p.apply(func(fd int, tmp string, dir int, name string) error {
		must(t, os.Symlink(target, path))
		return publishNew(fd, tmp, dir, name)
	}, (*os.File).Sync)
	if err == nil {
		t.Fatal("ignored link")
	}
	got, err := os.Readlink(path)
	must(t, err)
	if got != target || content(t, target) != "{}" {
		t.Fatal("changed managed settings")
	}
}

func TestPublicationInterruption(t *testing.T) {
	for _, stage := range []string{"before", "after", "sync", "intervening"} {
		t.Run(stage, func(t *testing.T) {
			path := fixture(t, "{}")
			p, err := Propose(Edit{"microphone", "new"})
			must(t, err)
			rename := func(fd int, src string, to int, dst string) error {
				if stage == "before" {
					return unix.EIO
				}
				must(t, unix.Renameat(fd, src, to, dst))
				if stage == "after" {
					return unix.EIO
				}
				return nil
			}
			err = p.apply(rename, func(*os.File) error {
				if stage == "intervening" {
					must(t, os.WriteFile(path, []byte(`{"microphone":"other"}`), 0600))
				}
				return unix.EIO
			})
			msg, mic := "new settings visible", "new"
			if stage == "before" {
				msg, mic = "previous settings unchanged", ""
			}
			if stage == "intervening" {
				msg, mic = "publication uncertain", "other"
			}
			if !errors.Is(err, unix.EIO) || !strings.Contains(err.Error(), msg) {
				t.Fatal(err)
			}
			s, err := Read()
			must(t, err)
			files, err := os.ReadDir(filepath.Dir(path))
			must(t, err)
			if len(files) != 2 || s.Microphone != mic {
				t.Fatal(files, s)
			}
		})
	}
}

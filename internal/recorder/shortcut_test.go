package recorder

import (
	"encoding/json"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
)

// Model the external launcher's responsibilities, not a new TrailMix API.
// The fixture has no process, filesystem resolver or desktop implementation.
type shortcutProfile struct {
	Executable, Cwd string
	Arguments       []string
	Env             map[string]string
}

func (approved shortcutProfile) dispatch(actual shortcutProfile, visible bool, run func([]string, string, map[string]string) error) string {
	if !visible {
		return "Result window unavailable"
	}
	if actual.Executable != approved.Executable || actual.Cwd != approved.Cwd || !maps.Equal(actual.Env, approved.Env) || len(actual.Arguments) != 1 || !slices.Contains([]string{"launcher", "quick"}, actual.Arguments[0]) {
		return "Shortcut context mismatch"
	}
	action := actual.Arguments[0]
	if run([]string{approved.Executable, action}, approved.Cwd, maps.Clone(approved.Env)) != nil {
		if action == "quick" {
			return "Check trailmix status before retrying"
		}
		return "Check the panel"
	}
	return ""
}

func TestExternalShortcutExamples(t *testing.T) {
	data, err := os.ReadFile("../../docs/macos.md")
	catalogOK(t, err)
	_, section, _ := strings.Cut(string(data), "## Optional external shortcuts\n")
	section, _, _ = strings.Cut(section, "## Optional macOS menu bar observer")
	_, block, _ := strings.Cut(section, "```json\n")
	raw, _, _ := strings.Cut(block, "\n```")
	var profile shortcutProfile
	catalogOK(t, json.Unmarshal([]byte(raw), &profile))
	const dir = "/Users/demo/Meeting Tools/bin"
	env := map[string]string{"HOME": "/Users/demo", "PATH": dir + ":/opt/homebrew/bin:/usr/bin:/bin", "TRAILMIX_HOME": "/Users/demo/Meeting Data", "XDG_CONFIG_HOME": "/Users/demo/.config", "XDG_DATA_HOME": "/Users/demo/.local/share", "XDG_STATE_HOME": "/Users/demo/.local/state", "XDG_CACHE_HOME": "/Users/demo/.cache", "XDG_RUNTIME_DIR": "/Users/demo/.run"}
	if !slices.Equal(profile.Arguments, []string{"launcher"}) || !maps.Equal(profile.Env, env) {
		t.Fatal("unexpected launcher profile")
	}
	for _, binding := range []struct{ key, action string }{{"alt-r", "launcher"}, {"alt-shift-r", "quick"}} {
		if !strings.Contains(section, binding.key+` = 'exec-and-forget "/Users/demo/Meeting Tools/shortcut" `+binding.action+`'`) {
			t.Fatal(binding.key)
		}
		actual := profile
		actual.Arguments = []string{binding.action}
		calls := 0
		run := func(argv []string, cwd string, child map[string]string) error {
			calls++
			if !slices.Equal(argv, []string{dir + "/trailmix", binding.action}) || cwd != dir || !maps.Equal(child, env) {
				t.Fatal("unexpected dispatch")
			}
			if calls == 1 {
				return os.NewSyscallError("PRIVATE", os.ErrNotExist)
			}
			return nil
		}
		want := "Check the panel"
		if binding.action == "quick" {
			want = "Check trailmix status before retrying"
		}
		if got := profile.dispatch(actual, true, run); got != want || calls != 1 {
			t.Fatal(got, calls)
		}
		if binding.action == "launcher" {
			for range 2 {
				if msg := profile.dispatch(actual, true, run); msg != "" {
					t.Fatal(msg)
				}
			}
			if calls != 3 {
				t.Fatal(calls)
			}
		}
	}
	never := func([]string, string, map[string]string) error { t.Fatal("unsafe dispatch"); return nil }
	if profile.dispatch(profile, false, never) != "Result window unavailable" {
		t.Fatal("missing refusal")
	}
	reject := func(change func(*shortcutProfile)) {
		t.Helper()
		actual := profile
		actual.Env = maps.Clone(profile.Env)
		change(&actual)
		if profile.dispatch(actual, true, never) != "Shortcut context mismatch" {
			t.Fatal("missing context error")
		}
	}
	reject(func(p *shortcutProfile) { p.Executable = "/other/trailmix" })
	reject(func(p *shortcutProfile) { p.Cwd = "/tmp" })
	reject(func(p *shortcutProfile) { p.Arguments = []string{"toggle"} })
	reject(func(p *shortcutProfile) { p.Arguments = []string{"launcher", "quick"} })
	for key := range env {
		reject(func(p *shortcutProfile) { delete(p.Env, key) })
	}
	for _, key := range []string{"HOME", "TRAILMIX_HOME", "PATH", "TMUX", "TMUX_TMPDIR", "TMUX_PANE", "TRAILMIX_TMUX_CLIENT", "PRIVATE_TOKEN"} {
		reject(func(p *shortcutProfile) { p.Env[key] = "/other/context" })
	}
}

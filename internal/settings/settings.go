// Package settings stores workspace preferences separately from credentials.
package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/cwebley/trailmix/internal/cliout"
)

type Settings struct {
	Workspace     *Workspace    `json:"workspace,omitempty"`
	NotesRoot     string        `json:"notes_root"`
	Template      string        `json:"template,omitempty"`
	Microphone    string        `json:"microphone,omitempty"`
	Assistant     Assistant     `json:"assistant"`
	Terminal      Terminal      `json:"terminal"`
	Recap         Recap         `json:"recap"`
	Transcription Transcription `json:"transcription"`
}

const (
	BackendOpenAI   = "openai"
	BackendDeepgram = "deepgram"
)

// Transcription selects the backend for future transcribed recordings. It
// does not enable transcription for capture-only recordings.
type Transcription struct {
	Backend string `json:"backend"`
}

func (t *Transcription) UnmarshalJSON(data []byte) error {
	// An absent section keeps the legacy default. A present but empty/null
	// section is a configuration error, not permission to switch providers.
	var wire struct {
		Backend string `json:"backend"`
	}
	d := json.NewDecoder(strings.NewReader(string(data)))
	d.DisallowUnknownFields()
	if err := d.Decode(&wire); err != nil {
		return err
	}
	*t = Transcription{Backend: wire.Backend}
	return t.Validate()
}

func (t Transcription) Validate() error {
	switch t.Backend {
	case BackendOpenAI, BackendDeepgram:
		return nil
	default:
		return errors.New("transcription.backend must be openai or deepgram")
	}
}

// Recap controls automatic jobs for newly captured workspace meetings.
// Explicit recap requests remain available when automatic jobs are disabled.
type Recap struct {
	Enabled  bool `json:"enabled"`
	AutoName bool `json:"auto_name"`
}

// Terminal chooses how a meeting's tmux session reaches the screen when no
// tmux client is attached, and how its window is brought forward.
type Terminal struct {
	// Command launches a terminal attached to tmux. {tmux}, {target}, and {dir}
	// are replaced with the tmux executable, attach target, and note directory.
	Command []string `json:"command"`
	// Focus is auto, aerospace, macos, or none.
	Focus string `json:"focus"`
}

// DefaultTerminalCommand uses Terminal.app, which every Mac has.
var DefaultTerminalCommand = []string{
	"osascript",
	"-e", `tell application "Terminal" to do script "exec '{tmux}' attach-session -t '{target}'"`,
	"-e", `tell application "Terminal" to activate`,
}

func (t Terminal) Validate() error {
	if len(t.Command) == 0 || strings.TrimSpace(t.Command[0]) == "" {
		return errors.New("terminal.command must be a nonempty executable/argument array")
	}
	for _, arg := range t.Command {
		if strings.ContainsRune(arg, 0) {
			return errors.New("terminal.command contains a NUL byte")
		}
	}
	if program := t.Command[0]; strings.ContainsRune(program, filepath.Separator) && !filepath.IsAbs(program) {
		return errors.New("terminal.command executable must be an absolute path or a PATH command")
	}
	switch t.Focus {
	case "auto", "aerospace", "macos", "none":
		return nil
	}
	return errors.New("terminal.focus must be auto, aerospace, macos, or none")
}

type Assistant struct {
	Command        []string `json:"command"`
	Format         string   `json:"format"`
	TimeoutSeconds int      `json:"timeout_seconds"`
}

func (a Assistant) Validate() error {
	if len(a.Command) == 0 || strings.TrimSpace(a.Command[0]) == "" {
		return errors.New("assistant.command must be a nonempty executable/argument array")
	}
	for _, arg := range a.Command {
		if strings.ContainsRune(arg, 0) {
			return errors.New("assistant.command contains a NUL byte")
		}
	}
	if program := a.Command[0]; strings.ContainsRune(program, filepath.Separator) && !filepath.IsAbs(program) {
		return errors.New("assistant.command executable must be an absolute path or a PATH command")
	}
	if a.Format != "markdown" && a.Format != "opencode-json" {
		return errors.New("assistant.format must be markdown or opencode-json")
	}
	if a.TimeoutSeconds < 1 || a.TimeoutSeconds > 1800 {
		return errors.New("assistant.timeout_seconds must be between 1 and 1800")
	}
	return nil
}

func Path() (string, error) {
	base := os.Getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(base) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		if !filepath.IsAbs(home) {
			return "", errors.New("cannot locate an absolute home directory for settings")
		}
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "trailmix", "settings.json"), nil
}

func absolute(path string) (string, error) {
	if strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		path = filepath.Join(home, path[2:])
	}
	return filepath.Abs(path)
}

func Read() (Settings, error) {
	path, err := Path()
	if err != nil {
		return Settings{}, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		err = checkMissing(path)
		data = nil
	}
	if err != nil {
		return Settings{}, err
	}
	return decode(path, data)
}

func decode(path string, data []byte) (Settings, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Settings{}, err
	}
	s := Settings{NotesRoot: filepath.Join(home, "Documents", "TrailMix"), Assistant: Assistant{
		Command: []string{"opencode", "run", "--format", "json", "--agent", "trailmix-ask"},
		Format:  "opencode-json", TimeoutSeconds: 180,
	}, Terminal: Terminal{Command: slices.Clone(DefaultTerminalCommand), Focus: "auto"}, Recap: Recap{Enabled: true, AutoName: true},
		Transcription: Transcription{Backend: BackendOpenAI}}
	if data != nil {
		if !validSettingsJSON(data) {
			return Settings{}, fmt.Errorf("invalid settings in %s: expected one object without duplicate keys or null values", path)
		}
		decoder := json.NewDecoder(strings.NewReader(string(data)))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&s); err != nil {
			return Settings{}, fmt.Errorf("invalid settings in %s: unknown field or invalid value", path)
		}
		if w := s.Workspace; w != nil {
			if err := w.validate(); err != nil {
				return Settings{}, err
			}
		}
	}
	for _, value := range []string{s.NotesRoot, s.Template, s.Microphone} {
		if !utf8.ValidString(value) || strings.ContainsRune(value, 0) {
			return Settings{}, errors.New("invalid settings text")
		}
	}
	if !filepath.IsAbs(s.NotesRoot) || (s.Template != "" && !filepath.IsAbs(s.Template)) {
		return s, errors.New("settings paths must be absolute; use trailmix config set")
	}
	if err := s.Assistant.Validate(); err != nil {
		return s, err
	}
	if err := s.Terminal.Validate(); err != nil {
		return s, err
	}
	return s, s.Transcription.Validate()
}

func Run(args []string) error {
	path, err := Path()
	if err != nil {
		return err
	}
	if len(args) == 0 || (len(args) == 1 && args[0] == "show") {
		s, err := Read()
		if err != nil {
			return err
		}
		return cliout.JSON(struct {
			Path string `json:"path"`
			Settings
		}{path, s}, true)
	}
	if len(args) != 3 || args[0] != "set" {
		return errors.New("usage: trailmix config [show | set workspace.backend|workspace.rex_socket|notes_root|template|microphone|assistant.command|assistant.format|assistant.timeout_seconds|terminal.command|terminal.focus|recap.enabled|recap.auto_name|transcription.backend VALUE]; commands are JSON arrays")
	}
	p, err := Propose(Edit{Key: args[1], Value: args[2]})
	if err != nil {
		return err
	}
	return p.Apply()
}

// Edit uses the same keys and value syntax as config set.
type Edit struct{ Key, Value string }

func (e Edit) parse() (any, error) {
	value := e.Value
	if !utf8.ValidString(value) || strings.ContainsRune(value, 0) {
		return nil, errors.New("invalid setting text")
	}
	switch e.Key {
	case "notes_root", "template":
		if value == "" {
			if e.Key == "notes_root" {
				return nil, errors.New("notes_root cannot be empty")
			}
			return "", nil
		}
		resolved, err := absolute(value)
		if err != nil {
			return nil, err
		}
		// Expansion can introduce bytes from HOME or the working directory
		// that encoding/json would silently replace before validation.
		if !utf8.ValidString(resolved) {
			return nil, errors.New("invalid settings path text")
		}
		return resolved, nil
	case "workspace.backend":
		if value != "tmux" && value != "rex" {
			return nil, errors.New("workspace.backend must be tmux or rex")
		}
		return value, nil
	case "workspace.rex_socket", "microphone", "transcription.backend", "assistant.format", "terminal.focus":
		return value, nil
	case "assistant.command", "terminal.command":
		var argv []string
		if !validSettingsJSON([]byte(`{"command":`+value+`}`)) || json.Unmarshal([]byte(value), &argv) != nil {
			return nil, fmt.Errorf("%s must be a JSON array of strings", e.Key)
		}
		return argv, nil
	case "assistant.timeout_seconds":
		n, err := strconv.Atoi(value)
		if err != nil {
			return nil, errors.New("assistant.timeout_seconds must be an integer")
		}
		return n, nil
	case "recap.enabled", "recap.auto_name":
		if value != "true" && value != "false" {
			return nil, fmt.Errorf("%s must be true or false", e.Key)
		}
		return value == "true", nil
	default:
		return nil, errors.New("unknown setting")
	}
}

package recorder

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/cwebley/trailmix/internal/cliout"
	"github.com/cwebley/trailmix/internal/meeting"
	"github.com/cwebley/trailmix/internal/navigation"
	"github.com/cwebley/trailmix/internal/settings"
)

type meetingNote struct {
	navigation.Target
	Directory string    `json:"directory,omitempty"`
	Title     string    `json:"title,omitempty"`
	StartedAt time.Time `json:"started_at,omitempty"`
}

var errRecorderTransition = errors.New("recorder is starting or stopping; retry shortly")

// Return idle with recorder.lock still held, including across exec.
func recorderState(p paths) (*os.File, status, error) {
	deadline := time.Now().Add(3 * time.Second)
	for {
		s, err := request(p.socket, "status")
		if err == nil && (s.State == "pending" || active(s.State)) {
			return nil, s, nil
		}
		if unavailable(err) {
			if owner, e := lock(p); e == nil {
				s, e = readLast(p)
				if e != nil {
					owner.Close()
					return nil, status{}, e
				}
				return owner, s, nil
			}
		} else if err != nil {
			return nil, status{}, err
		}
		if time.Now().After(deadline) {
			return nil, status{}, errRecorderTransition
		}
		time.Sleep(25 * time.Millisecond)
	}
}

// Serialize start decisions with title, retry and recap. Explicit stop bypasses it.
// The detached recorder holds its separate writer lock for its entire lifetime.
func lifecycleLock(p paths) (*os.File, error) {
	if err := os.MkdirAll(p.home, 0700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(p.home, "workspace.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(50 * time.Second)
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return f, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) || time.Now().After(deadline) {
			f.Close()
			return nil, fmt.Errorf("meeting command is busy; retry shortly: %w", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func readMeeting(p paths, id string) (meetingNote, error) {
	var note meetingNote
	if !meeting.ValidID(id) {
		return note, errors.New("invalid meeting ID")
	}
	data, err := os.ReadFile(filepath.Join(p.home, "meetings", id+".json"))
	if err != nil {
		return note, err
	}
	err = json.Unmarshal(data, &note)
	if err == nil && note.ID != id {
		err = errors.New("meeting association ID mismatch")
	}
	return note, err
}

func saveMeeting(p paths, note meetingNote) error {
	root := filepath.Join(p.home, "meetings")
	if err := os.MkdirAll(root, 0700); err != nil {
		return err
	}
	return meeting.WriteJSON(filepath.Join(root, note.ID+".json"), note)
}

func newNote(p paths, cfg settings.Settings, now time.Time) (meetingNote, error) {
	return (*attempt)(nil).newNote(p, cfg, now)
}

func (a *attempt) newNote(p paths, cfg settings.Settings, now time.Time) (meetingNote, error) {
	note := meetingNote{Target: navigation.Target{
		ID: meeting.NewID(), Date: now.Format("2006-01-02"),
		Session: "trailmix-" + now.Format("2006-01-02"), Window: now.Format("15:04"),
	}, StartedAt: now}
	if a != nil {
		note.ID = a.identity.MeetingID
	}
	text, err := noteText(cfg, note.ID, note.Date, now.Format("15:04:05"), "Meeting "+note.Date+" "+now.Format("15:04:05"), os.ReadFile)
	if err != nil {
		return note, err
	}
	if a != nil && !a.current(p) {
		return note, transition
	}
	return createWorkspaceNote(p, cfg, now, note, text)
}

func noteText(cfg settings.Settings, id, date, clock, title string, read func(string) ([]byte, error)) (string, error) {
	text := "# " + title + "\n\n## Rough notes\n\n"
	if cfg.Template != "" {
		data, err := read(cfg.Template)
		if err != nil {
			return "", fmt.Errorf("read meeting template: %w", err)
		}
		text = string(data)
		if strings.Contains(text, "<!-- trailmix: meeting ") {
			return "", errors.New("template must not contain a meeting identity")
		}
		text = strings.NewReplacer("{{date}}", date, "{{time}}", clock).Replace(text)
	}
	return "<!-- trailmix: meeting " + id + " -->\n" + text, nil
}

func createWorkspaceNote(p paths, cfg settings.Settings, now time.Time, note meetingNote, text string) (meetingNote, error) {
	daily := filepath.Join(cfg.NotesRoot, note.Date)
	if err := os.MkdirAll(daily, 0700); err != nil {
		return note, err
	}
	for i := 0; ; i++ {
		name := now.Format("15-04-05")
		if i > 0 {
			name += fmt.Sprintf("-%d", i+1)
		}
		note.Path = filepath.Join(daily, name+".md")
		f, err := os.OpenFile(note.Path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return note, err
		}
		_, writeErr := f.WriteString(text)
		if err := errors.Join(writeErr, f.Sync(), f.Close()); err != nil {
			return note, err
		}
		dir, err := os.Open(daily)
		if err != nil {
			return note, err
		}
		if err := errors.Join(dir.Sync(), dir.Close()); err != nil {
			return note, err
		}
		break
	}
	return note, saveMeeting(p, note)
}

func validateNote(note meetingNote) error {
	if !meeting.ValidID(note.ID) || !filepath.IsAbs(note.Path) || note.Session != "trailmix-"+note.Date {
		return errors.New("invalid meeting association")
	}
	data, err := os.ReadFile(note.Path)
	if err != nil {
		return fmt.Errorf("open meeting note: %w", err)
	}
	if strings.Count(string(data), "<!-- trailmix: meeting ") != 1 || !strings.Contains(string(data), "<!-- trailmix: meeting "+note.ID+" -->") {
		return errors.New("meeting note identity is missing or changed")
	}
	return nil
}

func checkMicrophone(p paths, mic string) error {
	if mic == "" {
		return nil
	} // Native capture selects the current system default.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, p.helper, "devices")
	cmd.Env = captureEnvironment()
	data, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("check pinned microphone: %w", err)
	}
	var devices struct {
		Microphones []struct {
			ID string `json:"id"`
		} `json:"microphones"`
	}
	if err := json.Unmarshal(data, &devices); err != nil {
		return err
	}
	for _, device := range devices.Microphones {
		if device.ID == mic {
			return nil
		}
	}
	return fmt.Errorf("pinned microphone %q is unavailable; use trailmix devices or clear the microphone setting", mic)
}

func workspacePreflight(p paths) (settings.Settings, *navigation.Navigator, error) {
	cfg, err := settings.Read()
	if err != nil {
		return cfg, nil, err
	}
	nav, err := navigation.Preflight(p.home, cfg.Terminal)
	if err != nil {
		return cfg, nil, err
	}
	return cfg, nav, capturePreflight(p, cfg)
}

func capturePreflight(p paths, cfg settings.Settings) error {
	if info, err := os.Stat(p.helper); err != nil || info.IsDir() || info.Mode()&0111 == 0 {
		return errors.New("capture helper is unavailable; run make build")
	}
	return checkMicrophone(p, cfg.Microphone)
}

func awaitCapture(p paths, s status) (status, error) {
	var err error
	// A socket can be available before capture permissions and setup finish.
	deadline := time.Now().Add(15 * time.Second)
	for s.MeetingID == p.meetingID && s.State == "starting" && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
		s, err = request(p.socket, "status")
		if unavailable(err) {
			s, err = lastStatus(p)
		}
		if err != nil {
			return s, err
		}
	}
	return s, nil
}

func quick(p paths, consent startConsent) error {
	a, _, err := beginStart(p, false)
	if err != nil {
		return err
	}
	if a == nil {
		return errors.New("recording_conflict: another recording is active; check trailmix status")
	}
	defer a.Close()
	cfg, err := settings.Read()
	if err != nil {
		return err
	}
	if err := consent.check(cfg, a.identity); err != nil {
		return err
	}
	if err := capturePreflight(p, cfg); err != nil {
		return err
	}
	note, err := a.newNote(p, cfg, time.Now())
	if err != nil {
		return err
	}
	if err := consent.receipt(a.identity); err != nil {
		return err
	}
	p.transcribe, p.meetingID, p.backend = true, note.ID, cfg.Transcription.Backend
	s, err := a.launch(p, "", cfg.Microphone)
	if err == nil {
		s, err = awaitCapture(p, s)
	}
	if err == nil {
		if s.MeetingID != note.ID || s.Note == nil || s.Note.ID != note.ID || s.Note.Path != note.Path || s.Note.Directory != s.Directory {
			err = errors.New("recorder identity changed during quick start")
		} else if err = printStatus(s); err == nil && (!s.Live || s.State != "recording") {
			err = fmt.Errorf("capture is %s", s.State)
		}
	}
	if err != nil {
		return fmt.Errorf("%w; meeting %s retained at %s; check trailmix status before another action", err, note.ID, note.Path)
	}
	return nil
}

func workspace(p paths, command string) error {
	var s status
	var a *attempt
	var err error
	if command == "open" {
		var owner *os.File
		owner, s, err = recorderState(p)
		if owner != nil {
			owner.Close()
		}
	} else {
		a, s, err = beginStart(p, command == "toggle")
	}
	if err != nil {
		return err
	}
	if a != nil {
		defer a.Close()
	}
	if s.State == "pending" {
		return transition
	}
	active := s.Live
	if active && command == "toggle" {
		return printStatus(s)
	}
	if active {
		if p.backendExplicit {
			return errors.New("cannot select --backend while a recording is active; stop it first")
		}
		if s.Note == nil {
			return errors.New("active low-level recording has no meeting note; use trailmix stop first")
		}
		if s.joined {
			return printStatus(s)
		}
		return openNote(p, *s.Note, &s)
	}
	if command == "open" {
		data, err := os.ReadFile(filepath.Join(p.home, "latest-meeting.json"))
		if errors.Is(err, os.ErrNotExist) {
			return errors.New("no meeting note available")
		}
		if err != nil {
			return err
		}
		var note meetingNote
		if err := json.Unmarshal(data, &note); err != nil {
			return err
		}
		return openNote(p, note, nil)
	}
	cfg, nav, err := workspacePreflight(p)
	if err != nil {
		return err
	}
	note, err := a.newNote(p, cfg, time.Now())
	if err != nil {
		return err
	}
	p.transcribe, p.meetingID = true, note.ID
	if !p.backendExplicit {
		p.backend = cfg.Transcription.Backend
	}
	s, err = a.launch(p, "", cfg.Microphone)
	if err != nil {
		return fmt.Errorf("%w; note retained at %s; check trailmix status before retrying", err, note.Path)
	}
	s, err = awaitCapture(p, s)
	if err != nil {
		return fmt.Errorf("capture startup uncertain: %w; note: %s; use trailmix status/stop", err, note.Path)
	}
	if s.MeetingID != note.ID {
		return errors.New("recorder identity changed during start; refusing to associate another recording")
	}
	if s.State != "recording" {
		_ = printStatus(s)
		return fmt.Errorf("capture is %s; note retained at %s; use trailmix status, open, or stop", s.State, note.Path)
	}
	if err := printStatus(s); err != nil {
		return err
	}
	if err := navigateCurrent(p, nav, note, &s); err != nil {
		return navigationError(p, note, &s, err)
	}
	return nil
}

// Serialize with rename, not with recorder control. Validate after preflight
// and after waiting for a concurrent open of this same meeting.
func navigateCurrent(p paths, nav *navigation.Navigator, note meetingNote, live *status) error {
	guard, err := navigationLock(p, live != nil && p.reservation == "")
	if err != nil {
		return err
	}
	defer guard.Close()
	current, err := readMeeting(p, note.ID)
	if err != nil || current.Path != note.Path {
		return stateChanged
	}
	if err := validateNote(current); err != nil {
		return err
	}
	if live != nil {
		nav = nav.While(func() bool {
			now, err := request(p.socket, "status")
			return err == nil && now.MeetingID == live.MeetingID && now.Directory == live.Directory && (now.State == "starting" || now.State == "recording")
		})
	}
	return nav.Open(note.Target)
}

func navigate(p paths, nav *navigation.Navigator, note meetingNote) error {
	guard, err := navigationLock(p, false)
	if err != nil {
		return err
	}
	defer guard.Close()
	return nav.Open(note.Target)
}

// Only navigation and rename share this guard. Export must not queue behind
// editor readiness. Allow simultaneous live starts to reuse the first pane.
func navigationLock(p paths, wait bool) (*os.File, error) {
	dir, err := os.Open(p.home)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		err = syscall.Flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return dir, nil
		}
		if !wait || !errors.Is(err, syscall.EWOULDBLOCK) || time.Now().After(deadline) {
			dir.Close()
			return nil, errors.New("meeting navigation busy")
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func openNote(p paths, note meetingNote, s *status) error {
	if err := validateNote(note); err != nil {
		return navigationError(p, note, s, err)
	}
	cfg, err := settings.Read()
	var nav *navigation.Navigator
	if err == nil {
		nav, err = navigation.Preflight(p.home, cfg.Terminal)
	}
	if err == nil {
		err = navigateCurrent(p, nav, note, s)
	}
	if err != nil {
		return navigationError(p, note, s, err)
	}
	if s != nil {
		return printStatus(*s)
	}
	return cliout.JSON(note, false)
}

func navigationError(p paths, note meetingNote, s *status, err error) error {
	state := "note retained"
	if s != nil {
		now, probeErr := request(p.socket, "status")
		if probeErr != nil || now.MeetingID != s.MeetingID || now.Directory != s.Directory || now.State != "recording" {
			return fmt.Errorf("navigation failed: %w; note: %s; check trailmix status before another action", err, note.Path)
		}
		state = "capture remains recording"
	}
	return fmt.Errorf("%s; navigation failed: %w; note: %s; tmux attach -t %s; retry with trailmix open, finish with trailmix stop", state, err, note.Path, note.Session)
}

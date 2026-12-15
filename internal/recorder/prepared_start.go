package recorder

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/cwebley/trailmix/internal/meeting"
	"golang.org/x/sys/unix"
)

var errReserved = errors.New("recording_reserved: check trailmix status and meetings show before taking further action")

func validPreparedID(id string) bool { return meeting.ValidID(id) && strings.ToLower(id) == id }

func (r preparation) recordingDir(home string) string {
	return filepath.Join(home, "recordings", r.Attempt)
}

// Read the saved path, never a path derived from today's settings or schedule.
func (r preparation) checkNote() error {
	d, problem := openCatalogDir(filepath.Dir(r.Path))
	if problem != "" {
		return errors.New("note_unavailable")
	}
	defer d.Close()
	data, problem := d.read(filepath.Base(r.Path), 4<<20)
	if problem != "" {
		return errors.New("note_unavailable")
	}
	body := string(data)
	if !utf8.Valid(data) || strings.ContainsRune(body, 0) || strings.Count(body, "<!-- trailmix:") != 1 || !strings.Contains(body, "<!-- trailmix: meeting "+r.ID+" -->") {
		return errors.New("invalid_note_identity")
	}
	return nil
}

func (p paths) startCandidate() (association, error) {
	records, conflicts, _, err := associations(p.home)
	if err != nil {
		return association{}, err
	}
	a, ok := records[p.meetingID]
	switch {
	case conflicts[p.meetingID]:
		return a, errors.New("identity_conflict")
	case !ok:
		return a, errors.New("not_found")
	case a.problem != "":
		return a, errors.New(a.problem)
	case a.prep == nil:
		return a, errors.New("not_prepared")
	case a.prep.Intent != "prepared":
		return a, errReserved
	}
	return a, a.prep.checkNote()
}

// The transition is one-way, even if launching the process fails. Publish
// before exec so neither a crash nor a timeout can authorize another attempt.
func (p *paths) reservePrepared(expected association) (preparation, error) {
	root, problem := openCatalogDir(filepath.Join(p.home, "prepared"))
	if problem != "" {
		return preparation{}, stateChanged
	}
	defer root.Close()
	if unix.Flock(int(root.Fd()), unix.LOCK_EX|unix.LOCK_NB) != nil {
		return preparation{}, errors.New("preparation_busy")
	}
	a, err := p.startCandidate()
	if err != nil {
		return preparation{}, err
	}
	if a.digest != expected.digest {
		return preparation{}, stateChanged
	}
	r := *a.prep
	r.Version, r.Intent, r.Attempt = 2, "reserved", meeting.NewID()
	data, err := json.Marshal(r)
	if err != nil || len(data) > 64<<10 {
		return r, errors.New("invalid_preparation")
	}
	if err := publishPrepared(root, r.ID+".json", data, &a.digest); err != nil {
		return r, err
	}
	p.reservation = digestText(data)
	return r, nil
}

// The detached writer checks the exact handoff under recorder.lock, both
// before exclusive mkdir and before publishing the workspace association.
func (p paths) claimPrepared() (*preparation, error) {
	if !validPreparedID(p.meetingID) {
		return nil, stateChanged
	}
	records, conflicts, _, err := associations(p.home)
	a := records[p.meetingID]
	if err != nil || conflicts[p.meetingID] || a.problem != "" || a.prep == nil || a.prep.Intent != "reserved" || a.note.Directory != "" || fmt.Sprintf("%x", a.digest) != p.reservation {
		return nil, stateChanged
	}
	root, err := writableDir(filepath.Join(p.home, "recordings"))
	if err != nil {
		return nil, err
	}
	root.Close()
	return a.prep, a.prep.checkNote()
}

func (p paths) attachPrepared(r preparation, now time.Time) (meetingNote, error) {
	var n meetingNote
	dir, err := writableDir(filepath.Join(p.home, "meetings"))
	if err != nil {
		return n, err
	}
	defer dir.Close()
	if _, err := p.claimPrepared(); err != nil {
		return n, err
	}
	n.ID, n.Date, n.Path, n.Title = r.ID, r.Date, r.Path, r.Title
	n.Session, n.Window = "trailmix-"+r.Date, now.Format("15:04")
	n.StartedAt, n.Directory = now, r.recordingDir(p.home)
	data, err := json.Marshal(n)
	if err != nil {
		return n, err
	}
	return n, publishPrepared(dir, n.ID+".json", data, nil)
}

func (p paths) reconcilePrepared(s status) error {
	if s.MeetingID != p.meetingID || s.Note == nil || s.Note.ID != p.meetingID || s.Note.Directory != s.Directory {
		return errors.New("recording_conflict: another recording is active")
	}
	if p.backendExplicit {
		return errors.New("cannot select --backend while a recording is active; stop it first")
	}
	return printStatus(s)
}

func startPrepared(p paths) error {
	// Don't mistake a concurrent launch between reservation and socket
	// publication for a failed attempt.
	initial, err := lifecycleLock(p)
	if err != nil {
		return err
	}
	s, err := recorderState(p)
	if err != nil || s.Live {
		initial.Close()
		if err != nil {
			return err
		}
		return p.reconcilePrepared(s)
	}
	candidate, err := p.startCandidate()
	initial.Close()
	if err != nil {
		return err
	}
	cfg, nav, err := workspacePreflight(p)
	if err != nil {
		return err
	}
	p.transcribe = true
	if !p.backendExplicit {
		p.backend = cfg.Transcription.Backend
	}
	guard, err := lifecycleLock(p)
	if err != nil {
		return err
	}
	s, err = recorderState(p)
	if err != nil {
		guard.Close()
		return err
	}
	if s.Live {
		guard.Close()
		return p.reconcilePrepared(s)
	}
	if s.MeetingID == p.meetingID {
		guard.Close()
		return errReserved
	}
	r, err := p.reservePrepared(candidate)
	if err != nil {
		guard.Close()
		return err
	}
	s, err = launch(p, "", cfg.Microphone)
	// Once the socket is up, stop must not wait for permission or the editor.
	guard.Close()
	if err != nil {
		return fmt.Errorf("%w; %w", err, errReserved)
	}
	s, err = awaitCapture(p, s)
	if err != nil {
		return fmt.Errorf("%w; %w", err, errReserved)
	}
	if s.MeetingID != r.ID || s.Directory != r.recordingDir(p.home) || s.Note == nil || s.Note.ID != r.ID || s.Note.Path != r.Path || s.Note.Directory != s.Directory {
		return errReserved
	}
	if err := printStatus(s); err != nil {
		return err
	}
	if !s.Live || s.State != "recording" {
		return fmt.Errorf("capture is %s; %w", s.State, errReserved)
	}
	err = r.checkNote()
	if err == nil {
		err = navigate(p, nav, *s.Note)
	}
	if err != nil {
		// Stop or a replacement writer may have won during navigation.
		return fmt.Errorf("navigation failed: %w; note: %s; tmux attach -t %s; check trailmix status before open or stop", err, r.Path, s.Note.Session)
	}
	return nil
}

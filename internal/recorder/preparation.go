package recorder

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/cwebley/trailmix/internal/meeting"
	"github.com/cwebley/trailmix/internal/settings"
	"golang.org/x/sys/unix"
)

type preparation struct {
	Attempt   string    `json:"attempt,omitempty"`
	Version   int       `json:"version"`
	Intent    string    `json:"intent"`
	ID        string    `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	Date      string    `json:"date"`
	Title     string    `json:"title"`
	Path      string    `json:"path"`
	Schedule  schedule  `json:"schedule"`
	Request   string    `json:"request_sha256"`
	Markdown  string    `json:"markdown_sha256"`
}

func (p *preparation) decode(data []byte) bool {
	if !decodeCatalog(data, p) {
		return false
	}
	canonical, err := json.Marshal(p)
	_, dateErr := time.Parse(time.DateOnly, p.Date)
	_, r := hex.DecodeString(p.Request)
	_, m := hex.DecodeString(p.Markdown)
	original := p.Version == 1 && p.Attempt == "" && (p.Intent == "prepared" || p.Intent == "pending")
	reserved := p.Version == 2 && p.Intent == "reserved" && meeting.ValidID(p.Attempt) && strings.ToLower(p.Attempt) == p.Attempt
	if err != nil || !bytes.Equal(data, canonical) || !(original || reserved) {
		return false
	}
	if !meeting.ValidID(p.ID) || strings.ToLower(p.ID) != p.ID || p.CreatedAt.IsZero() || dateErr != nil || !validTitle(p.Title) {
		return false
	}
	if !safeAbsolute(p.Path) || filepath.Base(p.Path) != p.ID+".md" || filepath.Base(filepath.Dir(p.Path)) != p.Date {
		return false
	}
	return p.Schedule.valid() && r == nil && m == nil && len(p.Request) == 64 && len(p.Markdown) == 64
}

type prepareRequest struct {
	id, title, agenda string
	now               time.Time
	schedule          schedule
	cfg               settings.Settings
	reschedule        bool
	afterNote         func() error
}

var stateChanged = errors.New("state_changed")
var pendingNote = errors.New("preparation_pending")

func digestText(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

func readPreparedTemplate(path string) ([]byte, error) {
	dir, problem := openCatalogDir(filepath.Dir(path))
	if problem != "" {
		return nil, errors.New("invalid_template")
	}
	defer dir.Close()
	data, problem := dir.read(filepath.Base(path), 4<<20)
	if problem != "" {
		return nil, errors.New("invalid_template")
	}
	return data, nil
}

func (q prepareRequest) render(created time.Time) (preparation, []byte, error) {
	date, clock := q.schedule.Date, ""
	if date == "" {
		date = created.Format(time.DateOnly)
	}
	if q.schedule.Start != "" {
		clock = q.schedule.Start[11:19]
	}
	p := preparation{Version: 1, Intent: "pending", ID: q.id, CreatedAt: created, Title: q.title, Date: date, Schedule: q.schedule, Path: filepath.Join(q.cfg.NotesRoot, date, q.id+".md")}
	body, err := noteText(q.cfg, q.id, date, clock, q.title, readPreparedTemplate)
	if err != nil {
		return p, nil, errors.New("invalid_template")
	}
	if q.agenda != "" {
		body += "\n\n## Agenda\n\n" + q.agenda + "\n"
	}
	if len(body) > 4<<20 || !utf8.ValidString(body) || strings.ContainsRune(body, 0) || strings.Count(body, "<!-- trailmix:") != 1 {
		return p, nil, errors.New("invalid_note")
	}
	p.Markdown = digestText([]byte(body))
	p.Request = q.fingerprint()
	return p, []byte(body), nil
}

func (q prepareRequest) fingerprint() string {
	data, _ := json.Marshal([]any{q.title, q.schedule, q.agenda})
	return digestText(data)
}

// Pin each parent, including newly created directories, before descending.
func writableDir(path string) (catalogDir, error) {
	d, problem := openCatalogDir(path)
	if problem == "" {
		return d, nil
	}
	if problem != "missing" || !safeAbsolute(path) {
		return catalogDir{}, errors.New("unsafe_directory")
	}
	parent, err := writableDir(filepath.Dir(path))
	if err != nil {
		return catalogDir{}, err
	}
	defer parent.Close()
	name := filepath.Base(path)
	if err := unix.Mkdirat(int(parent.Fd()), name, 0700); err != nil && !errors.Is(err, unix.EEXIST) {
		return catalogDir{}, err
	}
	if err := parent.Sync(); err != nil {
		return catalogDir{}, err
	}
	d, problem = parent.child(name)
	if problem != "" {
		return catalogDir{}, stateChanged
	}
	return d, nil
}

// All replacements are private metadata under the preparation writer lock.
// Never use replacement for initial intent or Markdown, even on retry.
func publishPrepared(d catalogDir, name string, data []byte, prior *[32]byte) error {
	dir := int(d.Fd())
	tmp := ".prepare-" + meeting.NewID()
	fd, err := unix.Openat(dir, tmp, unix.O_CREAT|unix.O_EXCL|unix.O_WRONLY|unix.O_CLOEXEC, 0600)
	if err != nil {
		return err
	}
	defer unix.Unlinkat(dir, tmp, 0)
	f := os.NewFile(uintptr(fd), tmp)
	_, writeErr := f.Write(data)
	if err := errors.Join(writeErr, f.Sync(), f.Close()); err != nil {
		return err
	}
	if prior == nil {
		err = publishExclusive(dir, tmp, name)
	} else {
		b, problem := d.read(name, 64<<10)
		if problem != "" || sha256.Sum256(b) != *prior {
			return stateChanged
		}
		err = unix.Renameat(dir, tmp, dir, name)
	}
	if err != nil {
		return err
	}
	return d.Sync()
}

func (q prepareRequest) apply(home string) (preparation, error) {
	var fresh bool
	return q.applyTracking(home, &fresh)
}

// Only the invocation publishing a brand new intent may Open after commit.
// Decide under the preparation lock, including pending-note recovery.
func (q prepareRequest) applyTracking(home string, fresh *bool) (preparation, error) {
	*fresh = false
	var p preparation
	root, err := writableDir(filepath.Join(home, "prepared"))
	if err != nil {
		return p, err
	}
	defer root.Close()
	if unix.Flock(int(root.Fd()), unix.LOCK_EX|unix.LOCK_NB) != nil {
		return p, errors.New("preparation_busy")
	}
	records, conflicts, _, err := associations(home)
	if err != nil {
		return p, err
	}
	a, exists := records[q.id]
	if conflicts[q.id] || exists && a.prep == nil {
		return p, errors.New("identity_conflict")
	}
	if exists {
		if a.problem != "" && (q.reschedule || a.problem != "preparation_pending") {
			return p, errors.New(a.problem)
		}
		p = *a.prep
		if q.reschedule {
			if p.Intent == "reserved" {
				return p, errReserved
			}
			p.Schedule = q.schedule
			data, err := json.Marshal(p)
			if err != nil || len(data) > 64<<10 {
				return p, errors.New("invalid_preparation")
			}
			return p, publishPrepared(root, p.ID+".json", data, &a.digest)
		}
		if p.Request != q.fingerprint() {
			return p, errors.New("request_conflict")
		}
		if p.Intent == "prepared" || p.Intent == "reserved" {
			// A recorded meeting may have been retitled. Return the current
			// association without replacing the original reservation.
			p.Path = a.note.Path
			return p, nil
		}
	} else if q.reschedule {
		return p, errors.New("not_found")
	} else {
		p.CreatedAt = q.now
	}
	planned, body, err := q.render(p.CreatedAt)
	if err != nil {
		return p, err
	}
	data, err := json.Marshal(planned)
	var check preparation
	if err != nil || len(data) >= 64<<10 || !check.decode(data) {
		return p, errors.New("invalid_preparation")
	}
	prior := sha256.Sum256(data)
	if exists && a.digest != prior {
		return p, stateChanged
	}
	p = planned
	daily, err := writableDir(filepath.Dir(p.Path))
	if err != nil {
		return p, err
	}
	defer daily.Close()
	name := filepath.Base(p.Path)
	if !exists {
		if _, problem := daily.regular(name); problem != "missing" {
			return p, errors.New("note_collision")
		}
		if err := publishPrepared(root, p.ID+".json", data, nil); err != nil {
			return p, err
		}
	}
	if _, problem := daily.regular(name); problem == "missing" {
		if err := publishPrepared(daily, name, body, nil); err != nil {
			if errors.Is(err, os.ErrExist) {
				return p, pendingNote
			}
			return p, fmt.Errorf("note_publish_failed: %w", err)
		}
		if q.afterNote != nil {
			if err := q.afterNote(); err != nil {
				return p, err
			}
		}
	} else if !exists {
		return p, pendingNote
	}
	current, problem := daily.read(name, 4<<20)
	if problem == "unavailable" {
		return p, errors.New("note_unavailable")
	}
	if problem != "" || !bytes.Equal(current, body) {
		return p, pendingNote
	}
	if err := daily.Sync(); err != nil {
		return p, fmt.Errorf("note_sync_failed: %w", err)
	}
	p.Intent = "prepared"
	data, err = json.Marshal(p)
	if err != nil {
		return p, err
	}
	err = publishPrepared(root, p.ID+".json", data, &prior)
	*fresh = !exists && err == nil
	return p, err
}

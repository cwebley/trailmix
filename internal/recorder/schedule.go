package recorder

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/cwebley/trailmix/internal/cliout"
	"github.com/cwebley/trailmix/internal/meeting"
	"github.com/cwebley/trailmix/internal/settings"
)

type schedule struct {
	Date  string `json:"date"`
	Zone  string `json:"timezone,omitempty"`
	Start string `json:"start,omitempty"`
	End   string `json:"end,omitempty"`
}

func (s schedule) String() string {
	if s.Date == "" {
		return "unscheduled"
	}
	label := s.Date
	if s.Start != "" {
		label = s.Start
	}
	if s.End != "" {
		label += " to " + s.End
	}
	if s.Zone != "" {
		label += " " + s.Zone
	}
	return label
}

var invalidSchedule = errors.New("invalid_schedule")

func validZoneName(name string) bool {
	return len(name) <= 128 && name != "Local" && !strings.Contains(name, "..") &&
		!strings.HasPrefix(name, "/") && !strings.Contains(name, "\\") &&
		strings.IndexFunc(name, func(r rune) bool { return !unicode.IsPrint(r) }) < 0
}

func scheduleZone(name string) (*time.Location, error) {
	if name == "" {
		return time.Local, nil
	}
	if !validZoneName(name) {
		return nil, invalidSchedule
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, invalidSchedule
	}
	return loc, nil
}

func normalizeSchedule(now time.Time, date, clock, zone, duration string) (schedule, error) {
	var s schedule
	loc, err := scheduleZone(zone)
	if err != nil {
		return s, err
	}
	if date == "" && clock == "" && zone == "" && duration == "" {
		return s, nil
	}
	if date == "today" || date == "tomorrow" {
		day := now.In(loc)
		civil := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC)
		if date == "tomorrow" {
			civil = civil.AddDate(0, 0, 1)
		}
		date = civil.Format(time.DateOnly)
	}
	day, err := time.Parse(time.DateOnly, date)
	if err != nil || day.Year() < 1 {
		return s, invalidSchedule
	}
	s.Date, s.Zone = date, zone
	if clock == "" && duration == "" {
		return s, nil
	}
	if zone == "" || len(clock) != 5 {
		return s, invalidSchedule
	}
	wall, err := time.Parse("2006-01-02 15:04", date+" "+clock)
	if err != nil {
		return s, invalidSchedule
	}
	// Enumerate offsets around this civil time. Round trips distinguish gaps
	// and folds even when the transition isn't an hour or falls at midnight.
	var start time.Time
	for cursor := wall.Add(-48 * time.Hour); cursor.Before(wall.Add(48 * time.Hour)); {
		local := cursor.In(loc)
		_, offset := local.Zone()
		candidate := wall.Add(-time.Duration(offset) * time.Second).In(loc)
		_, actual := candidate.Zone()
		if actual == offset {
			if !start.IsZero() && !start.Equal(candidate) {
				return s, errors.New("ambiguous_time")
			}
			if offset%60 != 0 {
				return s, invalidSchedule
			}
			start = candidate
		}
		_, next := local.ZoneBounds()
		if next.IsZero() || !next.After(cursor) {
			break
		}
		cursor = next
	}
	if start.IsZero() {
		return s, errors.New("nonexistent_time")
	}
	s.Start = start.Format(time.RFC3339)
	if duration != "" {
		d, err := time.ParseDuration(duration)
		if err != nil || d <= 0 || d%time.Second != 0 {
			return s, invalidSchedule
		}
		end := start.Add(d)
		_, off := end.Zone()
		if end.Year() > 9999 || off%60 != 0 {
			return s, invalidSchedule
		}
		s.End = end.Format(time.RFC3339)
	}
	return s, nil
}

// Stored offsets pin the instants chosen at creation. A timezone database
// update can change the mapping of the same wall time, even for future dates.
func (s schedule) valid() bool {
	if s.Date == "" {
		return s == (schedule{})
	}
	day, err := time.Parse(time.DateOnly, s.Date)
	if err != nil || day.Year() < 1 {
		return false
	}
	if !validZoneName(s.Zone) {
		return false
	}
	if s.Start == "" {
		return s.End == ""
	}
	start, ok := storedInstant(s.Start)
	if !ok || s.Zone == "" || start.Format(time.DateOnly) != s.Date || start.Second() != 0 {
		return false
	}
	if s.End == "" {
		return true
	}
	end, ok := storedInstant(s.End)
	return ok && end.After(start)
}

func storedInstant(value string) (time.Time, bool) {
	t, err := time.Parse(time.RFC3339, value)
	_, offset := t.Zone()
	return t, err == nil && offset > -86400 && offset < 86400 && t.Format(time.RFC3339) == value
}

func (s schedule) upcoming(now time.Time) (bool, string) {
	// An offset is enough to filter a timed meeting, even if the zone
	// has disappeared. A date alone needs the zone's current day.
	if s.Start != "" {
		start, _ := time.Parse(time.RFC3339, s.Start)
		return !start.Before(now), ""
	}
	loc, err := scheduleZone(s.Zone)
	if err != nil {
		return false, "timezone_unavailable"
	}
	return s.Date >= now.In(loc).Format(time.DateOnly), ""
}

func validTitle(title string) bool {
	return title != "" && len(title) <= 512 && strings.TrimSpace(title) == title && utf8.ValidString(title) && !strings.Contains(title, "<!-- trailmix:") && strings.IndexFunc(title, func(r rune) bool { return !unicode.IsPrint(r) }) < 0
}

func prepareCommand(home string, args []string, move bool) error {
	invalid := errors.New("invalid_arguments")
	if len(args) == 0 {
		return invalid
	}
	target := args[0]
	args = args[1:]
	opts := map[string]string{}
	for len(args) > 0 {
		flag := args[0]
		args = args[1:]
		if opts[flag] != "" {
			return invalid
		}
		switch flag {
		case "--json", "--agenda-stdin", "--open":
			opts[flag] = "yes"
		case "--date", "--time", "--timezone", "--duration", "--request-id":
			if len(args) == 0 || args[0] == "" || strings.HasPrefix(args[0], "--") {
				return invalid
			}
			opts[flag] = args[0]
			args = args[1:]
		default:
			return invalid
		}
	}
	id := opts["--request-id"]
	if move {
		if opts["--open"] != "" || id != "" || opts["--agenda-stdin"] != "" || opts["--date"] == "" {
			return invalid
		}
		id = target
	} else {
		if !validTitle(target) || strings.HasPrefix(target, "--") {
			return invalid
		}
		if id == "" {
			id = meeting.NewID()
		}
	}
	if !meeting.ValidID(id) || strings.ToLower(id) != id {
		return errors.New("invalid_id")
	}
	now := time.Now()
	s, err := normalizeSchedule(now, opts["--date"], opts["--time"], opts["--timezone"], opts["--duration"])
	if err != nil {
		return err
	}
	req := prepareRequest{id: id, title: target, schedule: s, now: now, reschedule: move}
	if !move {
		req.cfg, err = settings.Read()
		if err != nil {
			return errors.New("invalid_settings")
		}
		if opts["--agenda-stdin"] != "" {
			b, err := io.ReadAll(io.LimitReader(os.Stdin, 1<<20+1))
			if err != nil || len(b) > 1<<20 || !utf8.Valid(b) || strings.Contains(string(b), "<!-- trailmix:") || strings.ContainsRune(string(b), 0) {
				return errors.New("invalid_agenda")
			}
			req.agenda = string(b)
		}
	}
	if _, err := fmt.Fprintf(os.Stderr, "request_id=%s requested_schedule=%s\n", id, s); err != nil {
		return err
	}
	var fresh bool
	record, err := req.applyTracking(home, &fresh)
	if err != nil {
		return err
	}
	if opts["--json"] != "" {
		err = cliout.JSON(struct {
			ID       string   `json:"id"`
			Path     string   `json:"path"`
			Schedule schedule `json:"schedule"`
		}{id, record.Path, record.Schedule}, false)
	} else {
		_, err = fmt.Printf("%s  %s  %s\n", id, record.Schedule, record.Path)
	}
	if err != nil || opts["--open"] == "" {
		return err
	}
	if !fresh {
		_, err = fmt.Fprintf(os.Stderr, "saved request; no automatic Open. To open explicitly: trailmix open --meeting %s\n", id)
		return err
	}
	note, _, err := exactSavedNote(home, id, false)
	if err != nil || note.Path != record.Path {
		return fmt.Errorf("prepared %s; association changed; check trailmix meetings show %s", id, id)
	}
	if err := navigateSaved(paths{home: home}, note); err != nil {
		return fmt.Errorf("prepared %s; %w", id, err)
	}
	return nil
}

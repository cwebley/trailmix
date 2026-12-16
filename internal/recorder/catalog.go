package recorder

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/cwebley/trailmix/internal/cliout"
	"github.com/cwebley/trailmix/internal/meeting"
)

type catalogState struct {
	State  string `json:"state"`
	Source string `json:"source,omitempty"`
}

type catalogItem struct {
	Schedule      *schedule           `json:"schedule,omitempty"`
	CreatedAt     string              `json:"created_at,omitempty"`
	Coverage      *coverageAssessment `json:"coverage,omitempty"`
	ID            string              `json:"id"`
	Date          string              `json:"date,omitempty"`
	Title         string              `json:"title,omitempty"`
	Note          string              `json:"note"`
	Recording     string              `json:"recording"`
	Capture       catalogState        `json:"capture"`
	Transcription catalogState        `json:"transcription"`
	Recap         string              `json:"recap"`
}

type catalogIssue struct {
	ID   string `json:"id,omitempty"`
	Code string `json:"code"`
}

type catalogReport struct {
	Meetings *[]catalogItem `json:"meetings,omitempty"`
	Meeting  *catalogItem   `json:"meeting,omitempty"`
	Partial  bool           `json:"partial"`
	Issues   []catalogIssue `json:"issues"`
}

// Empty directory alone never proves intent.
func projectAssociation(n meetingRef, prepared bool) catalogItem {
	item := catalogItem{ID: n.ID, Date: n.Date, Note: "unknown", Recording: "unknown", Recap: "unknown", Capture: catalogState{State: "unknown"}, Transcription: catalogState{State: "unknown"}}
	item.Title = strings.TrimSpace(strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return ' '
		}
		return r
	}, n.Title))
	if prepared && n.Directory == "" {
		item.Recording = "not_recorded"
		item.Capture.State = "not_applicable"
	}
	return item
}

func validAssociation(n meetingNote) bool {
	if n.Date != "" {
		if _, err := time.Parse(time.DateOnly, n.Date); err != nil {
			return false
		}
	}
	return (n.Session == "" || n.Session == "trailmix-"+n.Date) &&
		(n.Path == "" || safeAbsolute(n.Path) && filepath.Ext(n.Path) == ".md") &&
		(n.Directory == "" || safeAbsolute(n.Directory))
}

// meetingRef describes saved metadata, not an editor or a live binding.
// Only ID identifies the meeting. Paths and titles can change.
type meetingRef struct {
	ID, Path, Date, Title, Directory string
	StartedAt                        time.Time
}

type association struct {
	prep            *preparation
	note            meetingRef
	session, window string // Legacy format fields for historical navigation.
	digest          [sha256.Size]byte
	prepDigest      [sha256.Size]byte // Second file of a merged recording association.
	problem         string
}

// Index payload claims as well as filenames. Even show must not select a
// seemingly good record when another association claims the same ID.
func associations(home string) (map[string]association, map[string]bool, int, error) {
	records := map[string]association{}
	conflicts := map[string]bool{}
	badNames := 0
	for _, folder := range []string{"meetings", "prepared"} {
		root, problem := openCatalogDir(filepath.Join(home, folder))
		if problem == "missing" {
			continue
		}
		if problem != "" {
			return nil, nil, 0, errors.New("history_unavailable")
		}
		defer root.Close()
		names, err := root.Readdirnames(-1)
		if err != nil {
			return nil, nil, 0, errors.New("history_unavailable")
		}
		for _, name := range names {
			id, ok := strings.CutSuffix(name, ".json")
			if !ok {
				continue
			}
			data, problem := root.read(name, 64<<10)
			var n meetingNote
			var prep *preparation
			if folder == "prepared" {
				prep = &preparation{}
				if problem != "" || !prep.decode(data) {
					problem = "invalid_preparation"
				} else if prep.Intent == "pending" {
					problem = "preparation_pending"
				}
				n.ID, n.Path, n.Date, n.Title = prep.ID, prep.Path, prep.Date, prep.Title
			} else if problem == "" && !decodeCatalog(data, &n) {
				problem = "invalid_association"
			}
			if meeting.ValidID(n.ID) && id != n.ID {
				conflicts[n.ID] = true
				problem = "identity_conflict"
			}
			if !meeting.ValidID(id) {
				badNames++
				continue
			}
			if problem == "" && (n.ID != id || !validAssociation(n)) {
				problem = "invalid_association"
			}
			// A reservation and its writer's exact directory form one
			// association. Later title changes can move the Markdown.
			if prior, exists := records[id]; exists && problem == "" && prep != nil && prep.Intent == "reserved" &&
				prior.problem == "" && prior.note.Directory == prep.recordingDir(home) && prior.note.Date == prep.Date {
				prior.prep = prep
				prior.prepDigest = sha256.Sum256(data)
				records[id] = prior
				continue
			}
			if _, exists := records[id]; exists {
				conflicts[id] = true
			}
			records[id] = association{
				prep: prep, digest: sha256.Sum256(data), problem: problem,
				note:    meetingRef{ID: n.ID, Path: n.Path, Date: n.Date, Title: n.Title, Directory: n.Directory, StartedAt: n.StartedAt},
				session: n.Session, window: n.Window,
			}
		}
	}
	return records, conflicts, badNames, nil
}

type catalogQuery struct {
	home, id, first, last string
	coverage              bool
	upcoming              time.Time
	// Test barriers at the two atomic publication boundaries.
	beforeRecheck, afterOriginal func()
}

func (q catalogQuery) inspect(a association) (catalogItem, string) {
	n := a.note
	item := projectAssociation(n, a.prep != nil && a.prep.Intent == "prepared")
	folder := "meetings"
	if a.prep != nil {
		if n.Directory == "" {
			folder = "prepared"
			if a.prep.Intent == "reserved" {
				item.Recording = "unresolved"
			} else {
				item.Transcription.State = "not_applicable"
				item.Recap = "not_applicable"
			}
		}
		item.CreatedAt = a.prep.CreatedAt.Format(time.RFC3339Nano)
		item.Schedule = &a.prep.Schedule
	}
	if n.Path != "" {
		dir, problem := openCatalogDir(filepath.Dir(n.Path))
		if problem == "" {
			_, problem = dir.regular(filepath.Base(n.Path))
			dir.Close()
		}
		item.Note = problem
		if problem == "" {
			item.Note = "present"
		}
	}
	if q.coverage && n.Directory != "" {
		q.inspectCoverage(&item, n.Directory)
	} else if q.coverage {
		item.Coverage = &coverageAssessment{Problem: "unavailable"}
	} else if n.Directory != "" {
		item.inspectRecording(n.Directory, q.afterOriginal)
	}
	if q.beforeRecheck != nil {
		q.beforeRecheck()
	}
	root, problem := openCatalogDir(filepath.Join(q.home, folder))
	if problem != "" {
		return catalogItem{}, "state_changed"
	}
	defer root.Close()
	current, problem := root.read(n.ID+".json", 64<<10)
	if problem != "" || sha256.Sum256(current) != a.digest {
		return catalogItem{}, "state_changed"
	}
	if a.prep != nil && a.prep.Intent == "reserved" {
		// Recheck the other half without rescanning the entire catalog.
		if n.Directory == "" {
			other, problem := openCatalogDir(filepath.Join(q.home, "meetings"))
			if problem == "" {
				_, problem = other.regular(n.ID + ".json")
				other.Close()
			}
			if problem != "missing" {
				return catalogItem{}, "state_changed"
			}
		} else {
			other, problem := openCatalogDir(filepath.Join(q.home, "prepared"))
			if problem != "" {
				return catalogItem{}, "state_changed"
			}
			defer other.Close()
			data, problem := other.read(n.ID+".json", 64<<10)
			if problem != "" || sha256.Sum256(data) != a.prepDigest {
				return catalogItem{}, "state_changed"
			}
		}
	}
	return item, ""
}

func (q catalogQuery) discover() (catalogReport, error) {
	rows := []catalogItem{}
	report := catalogReport{Issues: []catalogIssue{}}
	if q.id == "" {
		report.Meetings = &rows
	}
	issue := func(id, code string) {
		report.Partial = true
		report.Issues = append(report.Issues, catalogIssue{id, code})
	}
	records, conflicts, bad, err := associations(q.home)
	if err != nil {
		return report, err
	}
	if q.id != "" {
		if conflicts[q.id] {
			return report, errors.New("identity_conflict")
		}
		if _, ok := records[q.id]; !ok {
			return report, errors.New("not_found")
		}
	} else {
		for range bad {
			issue("", "invalid_association")
		}
	}
	ids := make([]string, 0, len(records))
	for id := range records {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		if q.id != "" && id != q.id {
			continue
		}
		a := records[id]
		code := a.problem
		if conflicts[id] {
			code = "identity_conflict"
		}
		var item catalogItem
		if code == "" {
			if !q.upcoming.IsZero() {
				if a.prep == nil || a.prep.Intent != "prepared" {
					continue
				}
				include, problem := a.prep.Schedule.upcoming(q.upcoming)
				if problem != "" {
					issue(id, problem)
				}
				if !include {
					continue
				}
			}
			if date := a.note.Date; date != "" && q.first != "" && (date < q.first || date > q.last) {
				continue
			}
			item, code = q.inspect(a)
		}
		if code != "" {
			if q.id != "" {
				return report, errors.New(code)
			}
			issue(id, code)
			continue
		}
		if c := item.Coverage; c != nil {
			if c.Problem != "" {
				issue(id, "coverage_"+c.Problem)
			} else {
				for _, t := range c.Tracks {
					if t.State == "unknown" || t.State == "missing" || t.UnknownBounds > 0 || t.Last == nil {
						issue(id, "coverage_"+t.Name+"_partial")
					}
				}
			}
		}
		if item.Date == "" {
			issue(id, "undated")
		}
		if item.Note != "present" {
			issue(id, "note_"+item.Note)
		}
		if item.Recording == "not_recorded" {
			// No capture or transcription is expected.
		} else if item.Recording != "present" {
			issue(id, "recording_"+item.Recording)
		} else {
			if item.Capture.Source == "" {
				issue(id, "capture_"+item.Capture.State)
			}
			if item.Transcription.Source == "" {
				issue(id, "transcription_"+item.Transcription.State)
			}
			if item.Recap != "candidate" && item.Recap != "missing" {
				issue(id, "recap_"+item.Recap)
			}
		}
		if q.id != "" {
			report.Meeting = &item
		} else {
			rows = append(rows, item)
		}
	}
	// IDs already ascend, including ties and undated entries.
	slices.SortStableFunc(rows, func(a, b catalogItem) int {
		if !q.upcoming.IsZero() {
			if d := strings.Compare(a.Schedule.Date, b.Schedule.Date); d != 0 {
				return d
			}
			return strings.Compare(a.Schedule.Start, b.Schedule.Start)
		}
		return strings.Compare(b.Date, a.Date)
	})
	return report, nil
}

func (i *catalogItem) inspectRecording(path string, afterOriginal func()) {
	dir, problem := openCatalogDir(path)
	if problem != "" {
		i.Recording = problem
		return
	}
	defer dir.Close()
	tx, txProblem := dir.child("transcription")
	if txProblem == "" {
		defer tx.Close()
	} else if txProblem != "missing" {
		i.Recording = txProblem
		return
	}
	for _, root := range []catalogDir{dir, tx} {
		if root.File == nil {
			continue
		}
		var m struct {
			ID string `json:"id"`
		}
		problem := root.metadata("meeting.json", &m)
		if problem == "missing" {
			continue
		}
		if problem != "" {
			i.Recording = problem
			return
		}
		if m.ID != i.ID {
			i.Recording = "invalid"
			return
		}
		i.Recording = "present"
	}
	if i.Recording != "present" {
		return
	}
	i.Capture = dir.savedCapture(i.ID, path)
	if txProblem == "" {
		i.Transcription = tx.savedTranscript(i.ID, afterOriginal)
	}
	recaps, problem := dir.child("recaps")
	if problem == "" {
		_, problem = recaps.regular("latest.json")
		recaps.Close()
	}
	i.Recap = problem
	if problem == "" {
		i.Recap = "candidate"
	}
}

func (d catalogDir) savedCapture(id, path string) catalogState {
	var s struct {
		ID        string `json:"meeting_id"`
		Directory string `json:"directory"`
		Note      *struct {
			ID string `json:"id"`
		} `json:"note"`
		State   string `json:"state"`
		Capture *struct {
			State string `json:"state"`
		} `json:"capture"`
	}
	if code := d.metadata("session.json", &s); code != "" {
		return catalogState{State: code}
	}
	if s.ID != "" && s.ID != id || s.Note != nil && s.Note.ID != id || s.Directory != "" && s.Directory != path {
		return catalogState{State: "invalid"}
	}
	state, source := s.State, "session.snapshot"
	if s.Capture != nil {
		state, source = s.Capture.State, "session.capture"
	}
	switch state {
	case "starting", "recording", "stopping", "stopped", "failed", "interrupted":
		return catalogState{state, source}
	default:
		return catalogState{State: "invalid"}
	}
}

type savedStatus struct {
	ID      string `json:"meeting_id"`
	State   string `json:"state"`
	Backend string `json:"backend"`
	Model   string `json:"model"`
}

// The retry writer publishes an array even when no passages exist. Check
// the envelope without constructing or retaining any passage objects.
type passageArray bool

func (a *passageArray) UnmarshalJSON(data []byte) error {
	*a = len(data) > 0 && data[0] == '['
	return nil
}

func (d catalogDir) savedTranscript(id string, afterOriginal func()) catalogState {
	var replacement struct {
		Version  int          `json:"version"`
		Status   savedStatus  `json:"status"`
		Passages passageArray `json:"passages"`
	}
	var original savedStatus
	code := d.metadata("recovered.json", &replacement)
	if code == "missing" {
		originalCode := d.metadata("status.json", &original)
		if afterOriginal != nil {
			afterOriginal()
		}
		code = d.metadata("recovered.json", &replacement)
		if code == "missing" {
			if originalCode != "" {
				return catalogState{State: originalCode}
			}
			if original.ID == id {
				switch original.State {
				case "streaming", "interrupted", "degraded", "complete":
					return catalogState{original.State, "status.snapshot"}
				}
			}
			return catalogState{State: "invalid"}
		}
	}
	if code != "" {
		return catalogState{State: code}
	}
	s := replacement.Status
	if replacement.Version != 1 || !bool(replacement.Passages) || s.ID != id || s.Model == "" || s.Backend == "" || s.State != "complete" {
		return catalogState{State: "invalid"}
	}
	return catalogState{s.State, "recovered"}
}

func parseCatalog(home string, args []string, now time.Time) (catalogQuery, bool, error) {
	q := catalogQuery{home: home}
	asJSON := len(args) > 0 && args[len(args)-1] == "--json"
	if asJSON {
		args = args[:len(args)-1]
	}
	switch {
	case len(args) == 1 && args[0] == "upcoming":
		q.upcoming = now
	case len(args) == 1 && args[0] == "list":
	case len(args) == 3 && args[0] == "list" && args[1] == "--since":
		digits, ok := strings.CutSuffix(args[2], "d")
		days, err := strconv.Atoi(digits)
		if !ok || err != nil || days < 1 || days > 3652059 || strconv.Itoa(days) != digits {
			return q, false, errors.New("invalid_window")
		}
		// Count date labels, even in zones that skip a local midnight.
		today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
		first := today.AddDate(0, 0, 1-days)
		if first.Year() < 1 {
			return q, false, errors.New("invalid_window")
		}
		q.first, q.last = first.Format(time.DateOnly), today.Format(time.DateOnly)
	case (len(args) == 2 || len(args) == 3 && args[2] == "--coverage") && args[0] == "show":
		q.coverage = len(args) == 3
		if !meeting.ValidID(args[1]) {
			return q, false, errors.New("invalid_id")
		}
		q.id = args[1]
	default:
		return q, false, errors.New("invalid_arguments")
	}
	return q, asJSON, nil
}

func meetingsCommand(home string, args []string) error {
	q, asJSON, err := parseCatalog(home, args, time.Now())
	if err != nil {
		return err
	}
	report, err := q.discover()
	if err != nil {
		return err
	}
	if asJSON {
		return cliout.JSON(report, false)
	}
	var rows []catalogItem
	if report.Meeting != nil {
		rows = []catalogItem{*report.Meeting}
	} else {
		rows = *report.Meetings
	}
	if len(rows) == 0 {
		fmt.Println("No matching meetings.")
	}
	for _, i := range rows {
		date := i.Date
		if date == "" {
			date = "undated"
		}
		fmt.Printf("%s  %s  note=%s recording=%s saved_capture=%s saved_transcription=%s", date, i.ID, i.Note, i.Recording, i.Capture.State, i.Transcription.State)
		if i.Schedule != nil {
			fmt.Printf("  schedule=%s", i.Schedule)
		}
		if i.Title != "" {
			fmt.Printf("  %s", i.Title)
		}
		fmt.Println()
		if report.Meeting != nil {
			fmt.Printf("capture_source=%s transcription_source=%s recap=%s\n", i.Capture.Source, i.Transcription.Source, i.Recap)
			if i.Coverage != nil {
				i.Coverage.print()
			}
		}
	}
	for _, issue := range report.Issues {
		fmt.Printf("Partial: %s %s\n", issue.Code, issue.ID)
	}
	return nil
}

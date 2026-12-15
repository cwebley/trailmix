package recorder

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/cwebley/trailmix/internal/cliout"
	"github.com/cwebley/trailmix/internal/transcription"
)

type usageMeeting struct {
	ID   string `json:"meeting_id"`
	Date string `json:"meeting_date,omitempty"`
	transcription.UsageSnapshot
	WrittenMinutes float64  `json:"written_audio_minutes"`
	Estimate       *float64 `json:"estimated_usd"`
}

type usageReport struct {
	Basis           string         `json:"date_basis"`
	First           string         `json:"first_date,omitempty"`
	Last            string         `json:"last_date,omitempty"`
	AttemptDates    string         `json:"attempt_dates"`
	Purpose         string         `json:"purpose"`
	Source          string         `json:"source"`
	BytesPerMinute  int            `json:"bytes_per_audio_minute"`
	Reference       float64        `json:"compiled_openai_usd_per_audio_minute"`
	HistoricalRates string         `json:"historical_rates"`
	Assistant       string         `json:"assistant_usage"`
	Meetings        []usageMeeting `json:"meetings"`
	Covered         int            `json:"priced_attempts"`
	Subtotal        *float64       `json:"estimated_subtotal_usd"`
	Partial         bool           `json:"partial"`
	Issues          []catalogIssue `json:"issues"`
}

func usageCommand(home string, args []string) error {
	if len(args) != 2 && !(len(args) == 3 && args[2] == "--json") {
		return errors.New("invalid_arguments")
	}
	// Reuse exact ID and inclusive local calendar window semantics.
	var selector []string
	switch args[0] {
	case "--meeting":
		selector = []string{"show", args[1]}
	case "--since":
		selector = []string{"list", "--since", args[1]}
	default:
		return errors.New("invalid_arguments")
	}
	q, _, err := parseCatalog(home, selector, time.Now())
	if err != nil {
		return err
	}
	report, err := reportUsage(q)
	if err != nil {
		return err
	}
	if len(args) == 3 {
		return cliout.JSON(report, false)
	}
	report.print()
	return nil
}

func reportUsage(q catalogQuery) (usageReport, error) {
	r := usageReport{Basis: "meeting_date", First: q.first, Last: q.last, AttemptDates: "unknown", Purpose: "transcription", Source: "transcription/usage.json", BytesPerMinute: transcription.UsageBytesPerMinute, Reference: transcription.OpenAIReferenceUSD, HistoricalRates: "unknown", Assistant: "unavailable", Meetings: []usageMeeting{}, Issues: []catalogIssue{}}
	records, conflicts, bad, err := associations(q.home)
	if err != nil {
		return r, err
	}
	if q.id != "" {
		if conflicts[q.id] {
			return r, errors.New("identity_conflict")
		}
		if _, ok := records[q.id]; !ok {
			return r, errors.New("not_found")
		}
	} else {
		for range bad {
			r.issue("", "invalid_association")
		}
	}
	// Read each recording once. Do not use catalog inspection: it also reads
	// transcript and recap metadata that accounting doesn't need.
	var candidates []usageMeeting
	for _, id := range slices.Sorted(maps.Keys(records)) {
		if q.id != "" && q.id != id {
			continue
		}
		a := records[id]
		problem := a.problem
		if conflicts[id] {
			problem = "identity_conflict"
		}
		if problem != "" {
			if q.id != "" {
				return r, errors.New(problem)
			}
			r.issue(id, problem)
			continue
		}
		n := a.note
		if q.first != "" {
			if n.Date == "" {
				r.issue(id, "undated_meeting")
				continue
			}
			if n.Date < q.first || n.Date > q.last {
				continue
			}
		}
		if n.Directory == "" {
			code := "recording_unknown"
			if a.prep != nil && a.prep.Intent == "prepared" {
				code = "not_recorded"
			}
			r.issue(id, code)
			continue
		}
		snapshot, problem := readUsageSnapshot(n)
		if problem != "" {
			r.issue(id, problem)
			continue
		}
		candidates = append(candidates, usageMeeting{ID: id, Date: n.Date, UsageSnapshot: snapshot})
	}
	if q.beforeRecheck != nil {
		q.beforeRecheck()
	}
	current, changed, _, err := associations(q.home)
	if err != nil {
		return r, err
	}
	for _, m := range candidates {
		a, b := records[m.ID], current[m.ID]
		if changed[m.ID] || b.problem != "" || a.digest != b.digest || a.prepDigest != b.prepDigest {
			if q.id != "" {
				return r, errors.New("state_changed")
			}
			r.issue(m.ID, "state_changed")
			continue
		}
		r.add(m)
	}
	return r, nil
}

func readUsageSnapshot(n meetingNote) (transcription.UsageSnapshot, string) {
	var empty transcription.UsageSnapshot
	dir, p := openCatalogDir(n.Directory)
	if p != "" {
		return empty, "recording_" + p
	}
	defer dir.Close()
	tx, p := dir.child("transcription")
	if p != "" {
		return empty, "transcription_" + p
	}
	defer tx.Close()
	identified := false
	for _, root := range []catalogDir{dir, tx} {
		var identity struct {
			ID string `json:"id"`
		}
		p := root.metadata("meeting.json", &identity)
		if p == "missing" {
			continue
		}
		if p != "" {
			return empty, "identity_" + p
		}
		if identity.ID != n.ID {
			return empty, "identity_conflict"
		}
		identified = true
	}
	if !identified {
		return empty, "identity_missing"
	}
	raw, p := tx.read("usage.json", 1<<20)
	if p != "" {
		return empty, "ledger_" + p
	}
	snapshot, err := transcription.DecodeUsage(raw, n.ID)
	if err != nil {
		return empty, err.Error()
	}
	var pin transcription.Intent
	if p := dir.metadata(transcription.IntentFile, &pin); p != "missing" {
		expected := transcription.OpenAIIntent(n.ID)
		if snapshot.Provider == "deepgram" {
			expected = transcription.DeepgramIntent(n.ID)
		}
		if p != "" || pin != expected {
			return empty, "pin_conflict"
		}
	}
	return snapshot, ""
}

func (r *usageReport) issue(id, code string) {
	r.Partial = true
	r.Issues = append(r.Issues, catalogIssue{id, code})
}

func (r *usageReport) add(m usageMeeting) {
	if m.LegacyIncomplete {
		r.issue(m.ID, "legacy_incomplete")
	}
	uncertain := false
	for _, a := range m.Attempts {
		m.WrittenMinutes += (float64(a.Microphone.Written) + float64(a.System.Written)) / float64(r.BytesPerMinute)
		uncertain = uncertain || a.Microphone.Uncertain != 0 || a.System.Uncertain != 0
	}
	if uncertain {
		r.issue(m.ID, "uncertain_sends")
	}
	if m.Provider != "openai" {
		r.issue(m.ID, "unknown_rate")
	} else if m.WrittenMinutes > 0 || !uncertain && !m.LegacyIncomplete {
		estimate := m.WrittenMinutes * r.Reference
		m.Estimate = &estimate
		if r.Subtotal == nil {
			r.Subtotal = new(float64)
		}
		*r.Subtotal += estimate
		r.Covered += len(m.Attempts)
	}
	r.Meetings = append(r.Meetings, m)
}

func (r usageReport) print() {
	fmt.Print("Transcription by meeting date")
	if r.First != "" {
		fmt.Printf(" %s through %s", r.First, r.Last)
	}
	fmt.Printf("; attempt dates unknown.\nCompiled OpenAI reference: USD %g/audio minute. Historical rates unknown. Assistant usage unavailable.\n", r.Reference)
	for _, m := range r.Meetings {
		date := m.Date
		if date == "" {
			date = "undated"
		}
		fmt.Printf("%s %s %s/%s %g written audio min\n", date, m.ID, m.Provider, m.Model, m.WrittenMinutes)
		for _, a := range m.Attempts {
			mode := "live"
			if a.Replay {
				mode = "replay"
			}
			fmt.Printf("  %s %s %s bytes written/uncertain: microphone %d/%d system %d/%d\n", a.ID, mode, a.State, a.Microphone.Written, a.Microphone.Uncertain, a.System.Written, a.System.Uncertain)
		}
	}
	for _, i := range r.Issues {
		fmt.Printf("Exclusion for %s: %s\n", i.ID, i.Code)
	}
	if r.Subtotal == nil {
		fmt.Println("Estimated subtotal unavailable.")
		return
	}
	fmt.Printf("Estimated subtotal: USD %.9g for written audio across %d priced attempts. Not an invoice.\n", *r.Subtotal, r.Covered)
}

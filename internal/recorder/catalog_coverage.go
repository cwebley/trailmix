package recorder

import (
	"encoding/json"
	"os"
	"time"

	"github.com/cwebley/trailmix/internal/transcription"
	"golang.org/x/sys/unix"
)

// The catalog has no writer locks. Bracket all reads (including identity
// checks) with the publication identities, reopening from the absolute path.
// Ignore atime: our own reads can advance it.
type coverageRevision struct {
	dir, tx os.FileInfo
	files   [5]unix.Stat_t
}

func coverageVersion(path string) (coverageRevision, bool) {
	var v coverageRevision
	d, code := openCatalogDir(path)
	if code != "" {
		return v, false
	}
	defer d.Close()
	tx, code := d.child("transcription")
	if code == "" {
		defer tx.Close()
		v.tx, _ = tx.Stat()
		if v.tx == nil {
			return v, false
		}
	} else if code != "missing" {
		return v, false
	}
	v.dir, _ = d.Stat()
	for i, name := range []string{"meeting.json", "session.json", "meeting.json", "status.json", "recovered.json"} {
		root := d
		if i >= 2 {
			if tx.File == nil {
				break
			}
			root = tx
		}
		st, problem := root.regular(name)
		if problem == "missing" {
			continue
		}
		if problem != "" {
			return v, false
		}
		st.Atim = unix.Timespec{}
		v.files[i] = st
	}
	return v, v.dir != nil
}

func (q catalogQuery) inspectCoverage(i *catalogItem, path string) {
	before, ok := coverageVersion(path)
	i.inspectRecording(path, q.afterOriginal)
	a := coverageAssessment{Problem: "unavailable"}
	if ok && i.Recording == "present" && (i.Capture.Source != "" || i.Transcription.Source != "") {
		a = i.readCoverage(path)
	}
	if ok {
		after, stable := coverageVersion(path)
		if !stable || !os.SameFile(before.dir, after.dir) || (before.tx != nil || after.tx != nil) && !os.SameFile(before.tx, after.tx) || before.files != after.files {
			a = coverageAssessment{Problem: "state_changed"}
			i.Capture = catalogState{State: "unknown"}
			i.Transcription = catalogState{State: "unknown"}
		}
	}
	i.Coverage = &a
}

// Avoid decoding passage bodies, provisional strings or raw provider errors
// into the report. Validate individual objects inside the pending array too.
type pendingMetadata struct{ transcription.Range }

func (p *pendingMetadata) UnmarshalJSON(data []byte) error {
	var bounds struct {
		Start *float64 `json:"start_seconds"`
		End   *float64 `json:"end_seconds"`
	}
	if !decodeCatalog(data, &bounds) || bounds.Start == nil || bounds.End == nil || json.Unmarshal(data, &p.Range) != nil {
		p.Range = transcription.Range{}
	}
	return nil
}

type coverageStatus struct {
	savedStatus
	UsageUnavailable bool      `json:"usage_unavailable"`
	UpdatedAt        time.Time `json:"updated_at"`
	Tracks           map[string]struct {
		State       string                  `json:"state"`
		Error       string                  `json:"error"`
		Finals      *int                    `json:"finals"`
		Empty       *int                    `json:"empty_finals"`
		Uncertain   json.RawMessage         `json:"uncertain_submission_seconds"`
		Provisional map[string]ignoredValue `json:"provisional"`
		Pending     []pendingMetadata       `json:"incomplete_ranges"`
	} `json:"tracks"`
}

func (i catalogItem) readCoverage(path string) coverageAssessment {
	bad := coverageAssessment{Problem: "invalid_metadata"}
	d, code := openCatalogDir(path)
	if code != "" {
		return bad
	}
	defer d.Close()
	var h *captureHealth
	var sessionStatus json.RawMessage
	if i.Capture.Source != "" {
		var session struct {
			State         string           `json:"state"`
			Error         string           `json:"error"`
			Warnings      []string         `json:"warnings"`
			Tracks        map[string]track `json:"tracks"`
			Capture       *captureHealth   `json:"capture"`
			Transcription json.RawMessage  `json:"transcription"`
		}
		data, problem := d.read("session.json", 1<<20)
		if problem != "" || !decodeCatalog(data, &session) {
			return bad
		}
		sessionStatus = session.Transcription
		h = coverageHealthFor(status{State: session.State, Error: session.Error, Warnings: session.Warnings, Tracks: session.Tracks, Capture: session.Capture})
		h.noteMissingBounds(data)
		if h.LastCapturedSeconds != nil && *h.LastCapturedSeconds < 0 {
			return bad
		}
		for _, name := range []string{"microphone", "system"} {
			if session.Tracks[name].Gaps < 0 || h.Tracks[name].LastCapturedSeconds < 0 {
				return bad
			}
		}
	}
	var extraErrors map[string]bool
	var sessionUpdated time.Time
	// A final persistence error may have reached only session.json.
	// Keep the published counters and raw coverage fields unchanged.
	if i.Transcription.Source != "recovered" && len(sessionStatus) != 0 {
		var newer struct {
			ID        string    `json:"meeting_id"`
			UpdatedAt time.Time `json:"updated_at"`
			Tracks    map[string]struct {
				Error string `json:"error"`
			} `json:"tracks"`
		}
		if json.Unmarshal(sessionStatus, &newer) != nil {
			return bad
		}
		sessionUpdated = newer.UpdatedAt
		if newer.ID != "" && newer.ID != i.ID {
			return bad
		}
		extraErrors = map[string]bool{}
		for _, name := range []string{"microphone", "system"} {
			extraErrors[name] = newer.Tracks[name].Error != ""
		}
	}
	if i.Transcription.Source == "" {
		return displayWithSessionErrors(h, transcription.Status{}, extraErrors)
	}
	tx, code := d.child("transcription")
	if code != "" {
		return bad
	}
	defer tx.Close()
	var saved coverageStatus
	if i.Transcription.Source == "recovered" {
		var replacement struct {
			Status coverageStatus `json:"status"`
		}
		if tx.metadata("recovered.json", &replacement) != "" {
			return bad
		}
		saved = replacement.Status
	} else if tx.metadata("status.json", &saved) != "" {
		return bad
	}
	if saved.ID != i.ID || saved.State != i.Transcription.State {
		return bad
	}
	if !sessionUpdated.After(saved.UpdatedAt) {
		extraErrors = nil
	}
	s := transcription.Status{State: saved.State, UsageUnavailable: saved.UsageUnavailable, Tracks: map[string]transcription.TrackStatus{}}
	for _, name := range []string{"microphone", "system"} {
		t, ok := saved.Tracks[name]
		if !ok {
			continue
		}
		track := transcription.TrackStatus{State: t.State, Error: t.Error, MissingFinals: t.Finals == nil, MissingEmptyFinals: t.Empty == nil, MissingUncertainty: string(t.Uncertain) == "null", Provisional: map[string]string{}}
		if len(t.Uncertain) > 0 && json.Unmarshal(t.Uncertain, &track.UncertainSubmissionSeconds) != nil {
			return bad
		}
		if t.Finals != nil {
			track.Finals = *t.Finals
		}
		if t.Empty != nil {
			track.EmptyFinals = *t.Empty
		}
		if track.Finals < 0 || track.EmptyFinals < 0 || track.EmptyFinals > track.Finals || track.UncertainSubmissionSeconds < 0 {
			return bad
		}
		for key := range t.Provisional {
			track.Provisional[key] = ""
		}
		for _, r := range t.Pending {
			track.Pending = append(track.Pending, r.Range)
		}
		s.Tracks[name] = track
	}
	return displayWithSessionErrors(h, s, extraErrors)
}

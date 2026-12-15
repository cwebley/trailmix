package recorder

import (
	"encoding/json"
	"os"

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
	Tracks map[string]struct {
		State       string                  `json:"state"`
		Error       string                  `json:"error"`
		Finals      int                     `json:"finals"`
		Empty       int                     `json:"empty_finals"`
		Uncertain   float64                 `json:"uncertain_submission_seconds"`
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
	if i.Capture.Source != "" {
		var session struct {
			State    string           `json:"state"`
			Error    string           `json:"error"`
			Warnings []string         `json:"warnings"`
			Tracks   map[string]track `json:"tracks"`
			Capture  *captureHealth   `json:"capture"`
		}
		if d.metadata("session.json", &session) != "" {
			return bad
		}
		h = coverageHealthFor(status{State: session.State, Error: session.Error, Warnings: session.Warnings, Tracks: session.Tracks, Capture: session.Capture})
		if h.LastCapturedSeconds != nil && *h.LastCapturedSeconds < 0 {
			return bad
		}
		for _, name := range []string{"microphone", "system"} {
			if session.Tracks[name].Gaps < 0 || h.Tracks[name].LastCapturedSeconds < 0 {
				return bad
			}
		}
	}
	if i.Transcription.Source == "" {
		return assessCoverage(h, transcription.Status{})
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
	s := transcription.Status{State: saved.State, Tracks: map[string]transcription.TrackStatus{}}
	for _, name := range []string{"microphone", "system"} {
		t, ok := saved.Tracks[name]
		if !ok {
			continue
		}
		if t.Finals < 0 || t.Empty < 0 || t.Empty > t.Finals || t.Uncertain < 0 {
			return bad
		}
		track := transcription.TrackStatus{State: t.State, Error: t.Error, Finals: t.Finals, EmptyFinals: t.Empty, UncertainSubmissionSeconds: t.Uncertain, Provisional: map[string]string{}}
		for key := range t.Provisional {
			track.Provisional[key] = ""
		}
		for _, r := range t.Pending {
			track.Pending = append(track.Pending, r.Range)
		}
		s.Tracks[name] = track
	}
	return assessCoverage(h, s)
}

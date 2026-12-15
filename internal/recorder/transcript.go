package recorder

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"

	"github.com/cwebley/trailmix/internal/meeting"
	"github.com/cwebley/trailmix/internal/transcription"
)

// A read-only snapshot for editor clients. Meeting selection never falls back
// to the latest recording, and finalized passage identities survive reopening.
type transcriptSnapshot struct {
	// Presentation only. Keep the original v1 session preference for other consumers.
	replay          *transcription.Status
	MeetingID       string                                  `json:"meeting_id"`
	Duration        *float64                                `json:"duration_seconds,omitempty"`
	Passages        []transcription.Passage                 `json:"passages"`
	Transcription   transcription.Status                    `json:"transcription"`
	Capture         *captureHealth                          `json:"capture,omitempty"`
	CitationAnchors map[string]transcription.CitationAnchor `json:"citation_anchors,omitempty"`
}

func readTranscript(dir, expectedID string) (transcriptSnapshot, error) {
	var result transcriptSnapshot
	id, err := meeting.Read(dir)
	if err != nil {
		return result, err
	}
	if id == "" || (expectedID != "" && id != expectedID) {
		return result, errors.New("recording meeting identity mismatch")
	}
	passages, state, anchors, recovered, err := transcription.ReadPublished(dir)
	if err != nil {
		return result, fmt.Errorf("read transcript: %w", err)
	}
	if state.MeetingID != id {
		return result, errors.New("transcript meeting identity mismatch")
	}
	seen := make(map[string]bool, len(passages))
	for _, passage := range passages {
		if passage.MeetingID != id {
			return result, errors.New("passage meeting identity mismatch")
		}
		if !passageID.MatchString(passage.ID) || seen[passage.ID] || passage.Start < 0 || passage.End < passage.Start || (passage.Track != "microphone" && passage.Track != "system") {
			return result, errors.New("invalid or duplicate finalized passage")
		}
		seen[passage.ID] = true
	}
	for oldID, anchor := range anchors {
		if !passageID.MatchString(oldID) || seen[oldID] || anchor.Start < 0 || (anchor.Track != "microphone" && anchor.Track != "system") {
			return result, errors.New("invalid transcript citation anchor")
		}
	}
	if passages == nil {
		passages = []transcription.Passage{}
	}
	result.MeetingID, result.Passages, result.Transcription, result.CitationAnchors = id, passages, state, anchors
	data, err := os.ReadFile(filepath.Join(dir, "session.json"))
	if errors.Is(err, os.ErrNotExist) {
		return result, nil // Older transcription-only fixtures may have no session.
	}
	if err != nil {
		return result, err
	}
	var session status
	if err := json.Unmarshal(data, &session); err != nil {
		return result, err
	}
	if session.MeetingID != "" && session.MeetingID != id {
		return result, errors.New("session meeting identity mismatch")
	}
	result.Duration = &session.ElapsedSeconds
	if active(session.State) && captureWriterGone(dir) {
		interruptStatus(&session)
	}
	result.Capture = coverageHealthFor(session)
	result.Capture.noteMissingBounds(data)
	// A final session can retain a persistence error newer than status.json.
	if session.Transcription != nil && session.Transcription.UpdatedAt.After(state.UpdatedAt) {
		if session.Transcription.MeetingID != "" && session.Transcription.MeetingID != id {
			return result, errors.New("session transcript identity mismatch")
		}
		if recovered {
			result.replay = &state
		}
		result.Transcription = *preferTranscriptionStatus(session.Transcription, &state)
		result.Transcription.MeetingID = id
	}
	return result, nil
}

// A newer session can hold an error that status.json missed. Its counters,
// however, are still a snapshot and cannot supersede the accounting ledger.
func preferTranscriptionStatus(session, latest *transcription.Status) *transcription.Status {
	if session == nil || !session.UpdatedAt.After(latest.UpdatedAt) {
		return latest
	}
	result := *session
	result.AttemptID = latest.AttemptID
	result.LegacyUsageIncomplete = latest.LegacyUsageIncomplete
	result.UsageUnavailable = latest.UsageUnavailable
	result.CostEstimateUnavailable = latest.CostEstimateUnavailable
	if latest.AttemptID != "" {
		result.Tracks = make(map[string]transcription.TrackStatus, len(session.Tracks))
		for name, track := range session.Tracks {
			result.Tracks[name] = track
		}
		for name, account := range latest.Tracks {
			t, ok := result.Tracks[name]
			if !ok {
				t.MissingFinals, t.MissingEmptyFinals = true, true
			}
			t.SubmittedSeconds = account.SubmittedSeconds
			t.UncertainSubmissionSeconds = account.UncertainSubmissionSeconds
			t.MissingUncertainty = account.MissingUncertainty
			t.EstimatedUSD = account.EstimatedUSD
			result.Tracks[name] = t
		}
	}
	if latest.State == "interrupted" {
		result.State = "interrupted"
	}
	return &result
}

// Native capture holds this lock until finalization. Only infer an interrupted
// capture when an existing lock is free; older recordings may have no lock.
func captureWriterGone(dir string) bool {
	f, err := os.Open(filepath.Join(dir, "capture.lock"))
	if err != nil {
		return false
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return false
	}
	defer syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	return true
}

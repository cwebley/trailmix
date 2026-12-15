// Package transcription streams the native helper's durable PCM queue. Capture
// never calls into this package and never waits for the provider.
package transcription

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/cwebley/trailmix/internal/meeting"
)

type Range struct {
	ID     string  `json:"id"`
	Track  string  `json:"track"`
	Offset int64   `json:"byte_offset"`
	Bytes  int64   `json:"bytes"`
	Start  float64 `json:"start_seconds"`
	End    float64 `json:"end_seconds"`
}

type Passage struct {
	Range
	MeetingID             string          `json:"meeting_id"`
	Version               int             `json:"version"`
	Model                 string          `json:"model"`
	ItemID                string          `json:"provider_item_id"`
	SessionID             string          `json:"provider_session_id"`
	Text                  string          `json:"text"`
	FinalizedAt           time.Time       `json:"finalized_at"`
	CommitToFinalSeconds  float64         `json:"commit_to_final_seconds"`
	CaptureToFinalSeconds *float64        `json:"capture_to_final_seconds,omitempty"`
	Usage                 json.RawMessage `json:"usage,omitempty"`
}

type TrackStatus struct {
	MissingUncertainty         bool              `json:"-"`
	MissingFinals              bool              `json:"-"`
	MissingEmptyFinals         bool              `json:"-"`
	missingBounds              []int             // presentation only; keep the original pending values on the wire
	State                      string            `json:"state"`
	Error                      string            `json:"error,omitempty"`
	Finals                     int               `json:"finals"`
	EmptyFinals                int               `json:"empty_finals"`
	OverlappingFinals          int               `json:"overlapping_finals,omitempty"`
	Pending                    []Range           `json:"incomplete_ranges,omitempty"`
	Provisional                map[string]string `json:"provisional,omitempty"`
	SubmittedSeconds           float64           `json:"submitted_seconds"`
	UncertainSubmissionSeconds float64           `json:"uncertain_submission_seconds,omitempty"`
	EstimatedUSD               float64           `json:"estimated_usd"`
}

// UnmarshalJSON remembers unavailable counters and pending endpoints.
// Range itself is embedded in passages and turns, which must decode normally.
func (t *TrackStatus) UnmarshalJSON(data []byte) error {
	type plain TrackStatus
	if err := json.Unmarshal(data, (*plain)(t)); err != nil {
		return err
	}
	t.missingBounds = nil
	var bounds struct {
		Uncertain json.RawMessage `json:"uncertain_submission_seconds"`
		Finals    *int            `json:"finals"`
		Empty     *int            `json:"empty_finals"`
		Pending   []struct {
			Start *float64 `json:"start_seconds"`
			End   *float64 `json:"end_seconds"`
		} `json:"incomplete_ranges"`
	}
	if err := json.Unmarshal(data, &bounds); err != nil {
		return err
	}
	t.MissingUncertainty = string(bounds.Uncertain) == "null"
	t.MissingFinals, t.MissingEmptyFinals = bounds.Finals == nil, bounds.Empty == nil
	for i, b := range bounds.Pending {
		if b.Start == nil || b.End == nil {
			t.missingBounds = append(t.missingBounds, i)
		}
	}
	return nil
}

// PendingForDisplay returns a copy with unknown intervals marked empty.
// Retain IDs so a final can still retire its pending entry.
func (t TrackStatus) PendingForDisplay() []Range {
	pending := slices.Clone(t.Pending)
	for _, i := range t.missingBounds {
		if i < len(pending) {
			pending[i].Start, pending[i].End = 0, 0
		}
	}
	return pending
}

type Status struct {
	MeetingID               string                 `json:"meeting_id"`
	UpdatedAt               time.Time              `json:"updated_at"`
	FinalizationSeconds     float64                `json:"finalization_seconds,omitempty"`
	Backend                 string                 `json:"backend,omitempty"`
	Model                   string                 `json:"model"`
	State                   string                 `json:"state"`
	Tracks                  map[string]TrackStatus `json:"tracks"`
	AttemptID               string                 `json:"attempt_id,omitempty"`
	LegacyUsageIncomplete   bool                   `json:"legacy_usage_incomplete,omitempty"`
	UsageUnavailable        bool                   `json:"usage_unavailable,omitempty"`
	CostEstimateUnavailable bool                   `json:"cost_estimate_unavailable,omitempty"`
}

type turn struct {
	Range
	Silence bool `json:"silence"`
}

type store struct {
	mu                  sync.Mutex
	dir                 string
	meeting             string
	model               string
	backend             string
	turns               map[string]turn
	finals              map[string]Passage
	tracks              map[string]TrackStatus
	active              map[string]Range
	guard               *os.File
	stageReplay         bool // full retry publishes all replacement passages together
	usage               *usageLedger
	observePreview      func(track, text string, at time.Time) // optional replay observer; called under mu
	origin              time.Time
	finalizationSeconds float64
}

func lockWriter(dir string) (*os.File, error) {
	root := filepath.Join(dir, "transcription")
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	guard, err := os.OpenFile(filepath.Join(root, "writer.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(guard.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		guard.Close()
		return nil, errors.New("transcription is already running for this recording")
	}
	return guard, nil
}

// openStore uses the admitted identity and policy. The caller owns guard until
// the runner starts successfully.
func openStore(dir string, pin Intent, guard *os.File) (*store, error) {
	return openStoreMode(dir, pin, guard, false)
}

func openStoreMode(dir string, pin Intent, guard *os.File, stageReplay bool) (*store, error) {
	root := filepath.Join(dir, "transcription")
	s := &store{dir: root, meeting: pin.MeetingID, model: pin.Model, backend: pin.Backend, turns: map[string]turn{}, finals: map[string]Passage{}, tracks: map[string]TrackStatus{}, active: map[string]Range{}, guard: guard, stageReplay: stageReplay}
	metadataPath := filepath.Join(root, "meeting.json")
	want := transcriptionMetadata{ID: pin.MeetingID, SegmentationVersion: pin.SegmentationVersion}
	existingMetadata := false
	if data, err := os.ReadFile(metadataPath); err == nil {
		existingMetadata = true
		var metadata transcriptionMetadata
		if err := json.Unmarshal(data, &metadata); err != nil || metadata != want {
			return nil, errors.New("invalid or conflicting transcription metadata")
		}
	} else if errors.Is(err, os.ErrNotExist) {
		if err := atomicJSON(metadataPath, want); err != nil {
			return nil, err
		}
	} else {
		return nil, err
	}
	for _, track := range []string{"microphone", "system"} {
		s.tracks[track] = TrackStatus{State: "starting", Provisional: map[string]string{}}
	}
	existingTranscript := existingMetadata
	entries, err := os.ReadDir(root)
	if err == nil {
		for _, e := range entries {
			kind := filepath.Ext(e.Name())
			if kind != ".json" {
				continue
			}
			kind = filepath.Ext(e.Name()[:len(e.Name())-5])
			if kind != ".turn" && kind != ".passage" {
				continue
			}
			existingTranscript = true
			if stageReplay {
				continue // Retry starts with empty turns and passages.
			}
			data, readErr := os.ReadFile(filepath.Join(root, e.Name()))
			if readErr != nil {
				err = readErr
				break
			}
			switch kind {
			case ".turn":
				var t turn
				if err = json.Unmarshal(data, &t); err == nil {
					s.turns[t.ID] = t
				}
			case ".passage":
				var p Passage
				if err = json.Unmarshal(data, &p); err == nil {
					s.finals[p.ID] = p
				}
			}
			if err != nil {
				break
			}
		}
	}
	if err != nil {
		return nil, err
	}
	_, statusErr := os.Lstat(filepath.Join(root, "status.json"))
	s.usage, err = beginUsage(root, pin, existingTranscript || !errors.Is(statusErr, os.ErrNotExist), stageReplay)
	if err != nil {
		return nil, err
	}
	return s, nil
}

func atomicJSON(path string, value any) error {
	return meeting.WriteJSON(path, value)
}

func (s *store) saveTurn(t turn) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if old, ok := s.turns[t.ID]; ok && old != t && s.finals[t.ID].ID != "" {
		return fmt.Errorf("turn %s changed; refusing to alter existing evidence", t.ID)
	}
	if !s.stageReplay {
		if err := atomicJSON(filepath.Join(s.dir, t.ID+".turn.json"), t); err != nil {
			return err
		}
	}
	s.turns[t.ID] = t
	delete(s.active, t.Track)
	return nil
}

func (s *store) finalize(t turn, result finalResult) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.finals[t.ID]; ok {
		return nil
	}
	p := Passage{Range: t.Range, MeetingID: s.meeting, Version: 1, Model: s.model, ItemID: result.itemID, SessionID: result.sessionID, Text: result.text, FinalizedAt: time.Now().UTC(), Usage: result.usage}
	if !result.committed.IsZero() { // Deepgram does not have client commits.
		p.CommitToFinalSeconds = time.Since(result.committed).Seconds()
	}
	if !s.origin.IsZero() {
		latency := time.Since(s.origin).Seconds() - t.End
		p.CaptureToFinalSeconds = &latency
	}
	if !s.stageReplay {
		if err := atomicJSON(filepath.Join(s.dir, t.ID+".passage.json"), p); err != nil {
			return err
		}
	}
	s.finals[t.ID] = p
	delete(s.tracks[t.Track].Provisional, result.itemID)
	return nil
}

func (s *store) submitAudio(track string, size int, send func() error) error {
	return s.usage.submit(track, size, send)
}

// addProvisional appends live text for a provider item. It is bounded because
// only a final or retireProvisional removes it.
func (s *store) addProvisional(track, item, delta string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	texts := s.tracks[track].Provisional
	if len(texts) > 32 || len(texts[item])+len(delta) > 1024*1024 {
		return errors.New("provisional transcript exceeded limit")
	}
	texts[item] += delta
	if s.observePreview != nil {
		s.observePreview(track, texts[item], time.Now())
	}
	return nil
}

// retireProvisional drops live text for items that keep rejects.
func (s *store) retireProvisional(track string, keep func(item string) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for item := range s.tracks[track].Provisional {
		if !keep(item) {
			delete(s.tracks[track].Provisional, item)
		}
	}
}

func (s *store) setDeepgramPending(track string, ranges []Range) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.tracks[track]
	t.Pending = slices.Clone(ranges)
	s.tracks[track] = t
}

// setActive reports the turn still being segmented as pending evidence.
func (s *store) setActive(track string, r Range) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.active[track] = r
}

// startClock anchors latency measurements to the first capture timestamp.
func (s *store) startClock(elapsed float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.origin.IsZero() {
		s.origin = time.Now().Add(-time.Duration(elapsed * float64(time.Second)))
	}
}

func (s *store) finalizedIn(seconds float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.finalizationSeconds = seconds
}

// segmented reports how far a track's saved turns reach, in queue bytes and
// capture time.
func (s *store) segmented(track string) (offset int64, end float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, turn := range s.turns {
		if turn.Track == track {
			offset, end = max(offset, turn.Offset+turn.Bytes), max(end, turn.End)
		}
	}
	return offset, end
}

func (s *store) recordOverlappingFinal(track string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.tracks[track]
	t.OverlappingFinals++
	s.tracks[track] = t
}

func (s *store) state(track, state string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.tracks[track]
	t.State = state
	if err != nil {
		t.Error = err.Error()
	}
	s.tracks[track] = t
}

func (s *store) snapshot() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := Status{MeetingID: s.meeting, UpdatedAt: time.Now().UTC(), FinalizationSeconds: s.finalizationSeconds, Backend: s.backend, Model: s.model, State: "complete", Tracks: map[string]TrackStatus{}}
	for name, t := range s.tracks {
		t.Pending = slices.Clone(t.Pending)
		for _, passage := range s.finals {
			if passage.Track == name {
				t.Finals++
				if passage.Text == "" {
					t.EmptyFinals++
				}
			}
		}
		t.Provisional = make(map[string]string, len(s.tracks[name].Provisional))
		for id, text := range s.tracks[name].Provisional {
			t.Provisional[id] = text
		}
		for id, turn := range s.turns {
			if turn.Track != name || turn.Silence {
				continue
			}
			if _, ok := s.finals[id]; !ok {
				t.Pending = append(t.Pending, turn.Range)
			}
		}
		if active, ok := s.active[name]; ok {
			t.Pending = append(t.Pending, active)
		}
		sort.Slice(t.Pending, func(i, j int) bool { return t.Pending[i].Offset < t.Pending[j].Offset })
		result.Tracks[name] = t
		if t.Error != "" || t.State == "degraded" || (t.State == "complete" && len(t.Pending) > 0) {
			result.State = "degraded"
		} else if result.State != "degraded" && t.State != "complete" {
			result.State = "streaming"
		}
	}
	s.usage.apply(&result)
	return result
}

// A ledger can add accounting-only tracks, not evidence of counted finals.
func applySavedUsage(u usageData, state *Status) {
	missing := make(map[string]bool)
	for _, name := range []string{"microphone", "system"} {
		_, ok := state.Tracks[name]
		missing[name] = !ok
	}
	u.apply(state)
	for name, absent := range missing {
		t := state.Tracks[name]
		t.MissingUncertainty = false
		if absent {
			t.MissingFinals, t.MissingEmptyFinals = true, true
		}
		state.Tracks[name] = t
	}
}

func readStatus(root string) (Status, error) {
	var state Status
	data, statusErr := os.ReadFile(filepath.Join(root, "status.json"))
	if statusErr == nil {
		if err := json.Unmarshal(data, &state); err != nil {
			return state, err
		}
	} else if !errors.Is(statusErr, os.ErrNotExist) {
		return state, statusErr
	}

	usage, usageErr := readUsage(root)
	attemptActive := false
	if usageErr == nil && (statusErr != nil || state.MeetingID == usage.MeetingID) {
		if statusErr != nil {
			state.MeetingID, state.Model = usage.MeetingID, usage.Model
		}
		// The last status may predate this attempt, or may never have been
		// published at all. The writer lock distinguishes live from interrupted.
		attempt := usage.Attempts[len(usage.Attempts)-1]
		if attempt.Replay && statusErr == nil {
			// Retry keeps the original status until publication. A stale live
			// snapshot cannot mean capture is active while the retry lock is held.
			if state.State == "streaming" {
				state.State = "interrupted"
			}
		} else {
			attemptActive = attempt.State == "active"
			if state.AttemptID != attempt.ID {
				state.State = "streaming"
			}
		}
		applySavedUsage(usage, &state)
	} else if statusErr != nil {
		if errors.Is(usageErr, os.ErrNotExist) {
			return state, statusErr
		}
		// A damaged ledger must not hide finalized evidence, even if the
		// first status snapshot never made it to disk.
		id, err := meeting.Read(filepath.Dir(root))
		if err != nil || id == "" {
			return state, errors.Join(statusErr, usageErr, err)
		}
		state = Status{MeetingID: id, State: "interrupted", UsageUnavailable: true}
	} else if !errors.Is(usageErr, os.ErrNotExist) || state.AttemptID != "" {
		// Still allow access to evidence. Counters in this status are stale.
		state.UsageUnavailable = true
	} else {
		state.LegacyUsageIncomplete = true
	}

	if state.State == "streaming" || attemptActive {
		guard, err := os.OpenFile(filepath.Join(root, "writer.lock"), os.O_RDWR, 0600)
		if err != nil {
			return state, err
		}
		if syscall.Flock(int(guard.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == nil {
			state.State = "interrupted"
		}
		guard.Close()
	}
	return state, nil
}

// Read returns finalized evidence in capture order, never provider arrival order.
func Read(dir string) ([]Passage, Status, error) {
	passages, state, _, err := ReadWithCitationAnchors(dir)
	return passages, state, err
}

func legacyPassages(root string) ([]Passage, error) {
	entries, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var passages []Passage
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".passage.json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, entry.Name()))
		if err != nil {
			return nil, err
		}
		var p Passage
		if err := json.Unmarshal(data, &p); err != nil {
			return nil, err
		}
		passages = append(passages, p)
	}
	sortPassages(passages)
	return passages, nil
}

func sortPassages(passages []Passage) {
	sort.Slice(passages, func(i, j int) bool {
		if passages[i].Start == passages[j].Start {
			return passages[i].ID < passages[j].ID
		}
		return passages[i].Start < passages[j].Start
	})
}

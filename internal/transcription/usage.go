package transcription

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/cwebley/trailmix/internal/meeting"
)

const usageFile = "usage.json"
const pcmBytesPerSecond = 48000 // 24 kHz mono PCM16, including wire padding.
const estimatedUSDPerMinute = 0.017

// Each track has at most one in-flight append per attempt. Bytes are reserved
// before sending and moved to Written only after a successful socket write.
// Neither counter establishes provider receipt, billing or final coverage.
type usageCounters struct {
	Written   int64 `json:"written_bytes"`
	Uncertain int64 `json:"uncertain_bytes"`
}

type usageAttempt struct {
	ID         string        `json:"id"`
	State      string        `json:"state"`
	Replay     bool          `json:"replay,omitempty"`
	Microphone usageCounters `json:"microphone"`
	System     usageCounters `json:"system"`
}

// Missing counters must not turn a damaged checkpoint into a zero balance.
func (a *usageAttempt) UnmarshalJSON(raw []byte) error {
	type counters struct {
		Written   *int64 `json:"written_bytes"`
		Uncertain *int64 `json:"uncertain_bytes"`
	}
	var wire struct {
		ID, State          string
		Replay             bool
		Microphone, System counters
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return err
	}
	if wire.Microphone.Written == nil || wire.Microphone.Uncertain == nil || wire.System.Written == nil || wire.System.Uncertain == nil {
		return errors.New("missing transcription usage counters")
	}
	*a = usageAttempt{ID: wire.ID, State: wire.State, Replay: wire.Replay,
		Microphone: usageCounters{Written: *wire.Microphone.Written, Uncertain: *wire.Microphone.Uncertain},
		System:     usageCounters{Written: *wire.System.Written, Uncertain: *wire.System.Uncertain},
	}
	return nil
}

func (a *usageAttempt) track(name string) *usageCounters {
	switch name {
	case "microphone":
		return &a.Microphone
	case "system":
		return &a.System
	default:
		return nil
	}
}

type usageData struct {
	Version          int                `json:"version"`
	MeetingID        string             `json:"meeting_id"`
	Backend          string             `json:"backend"`
	Model            string             `json:"model"`
	LegacyIncomplete bool               `json:"legacy_incomplete"`
	LegacySeconds    map[string]float64 `json:"legacy_seconds,omitempty"`
	Attempts         []usageAttempt     `json:"attempts"`
}

func readUsage(root string) (usageData, error) {
	var data usageData
	m, err := readMetadata(root, usageFile)
	if err != nil {
		return data, err
	}
	if m == nil {
		return data, os.ErrNotExist
	}
	return validateUsage(m)
}

func validateUsage(m metadata) (usageData, error) {
	var data usageData
	invalid := errors.New("invalid transcription usage ledger")
	if !m.field("version", &data.Version) || data.Version != 1 ||
		!m.field("meeting_id", &data.MeetingID) || !meeting.ValidID(data.MeetingID) ||
		!m.field("backend", &data.Backend) || !m.field("model", &data.Model) ||
		!((data.Backend == "openai" && data.Model == Model) || (data.Backend == "deepgram" && data.Model == DeepgramModel)) ||
		!m.field("legacy_incomplete", &data.LegacyIncomplete) ||
		!m.field("attempts", &data.Attempts) || len(data.Attempts) == 0 ||
		(m["legacy_seconds"] != nil && !m.field("legacy_seconds", &data.LegacySeconds)) {
		return usageData{}, invalid
	}
	for name, seconds := range data.LegacySeconds {
		if !data.LegacyIncomplete || (name != "microphone" && name != "system") || seconds < 0 {
			return usageData{}, invalid
		}
	}
	if data.Backend == "deepgram" && data.LegacyIncomplete {
		return usageData{}, invalid
	}
	seen := make(map[string]bool, len(data.Attempts))
	for i, a := range data.Attempts {
		if !meeting.ValidID(a.ID) || seen[a.ID] ||
			(a.State != "closed" && a.State != "interrupted" && (a.State != "active" || i != len(data.Attempts)-1)) {
			return usageData{}, invalid
		}
		seen[a.ID] = true
		for _, c := range []usageCounters{a.Microphone, a.System} {
			if c.Written < 0 || c.Written%2 != 0 || c.Uncertain < 0 || c.Uncertain%2 != 0 {
				return usageData{}, invalid
			}
		}
	}
	return data, nil
}

func (d usageData) apply(status *Status) {
	status.AttemptID = d.Attempts[len(d.Attempts)-1].ID
	status.LegacyUsageIncomplete = d.LegacyIncomplete
	status.UsageUnavailable = false
	status.CostEstimateUnavailable = d.Backend != "openai"
	if status.Tracks == nil {
		status.Tracks = map[string]TrackStatus{}
	}
	for _, name := range []string{"microphone", "system"} {
		t := status.Tracks[name]
		t.SubmittedSeconds = d.LegacySeconds[name]
		t.UncertainSubmissionSeconds = 0
		for _, a := range d.Attempts {
			c := a.track(name)
			t.SubmittedSeconds += float64(c.Written) / pcmBytesPerSecond
			t.UncertainSubmissionSeconds += float64(c.Uncertain) / pcmBytesPerSecond
		}
		t.EstimatedUSD = 0
		if !status.CostEstimateUnavailable {
			t.EstimatedUSD = t.SubmittedSeconds / 60 * estimatedUSDPerMinute
		}
		status.Tracks[name] = t
	}
}

type usageLedger struct {
	mu    sync.Mutex
	path  string
	data  usageData
	write func(string, any) error
	err   error
}

func beginUsage(root string, pin Intent, legacy, replay bool) (*usageLedger, error) {
	data, err := readUsage(root)
	if errors.Is(err, os.ErrNotExist) {
		data = usageData{Version: 1, MeetingID: pin.MeetingID, Backend: pin.Backend, Model: pin.Model, LegacyIncomplete: legacy}
		// Import the last pre-ledger estimate once. It cannot account for audio
		// sent after that snapshot, and old status may be missing entirely.
		if legacy {
			var prior Status
			if raw, err := os.ReadFile(filepath.Join(root, "status.json")); err == nil && json.Unmarshal(raw, &prior) == nil && prior.MeetingID == pin.MeetingID {
				if prior.AttemptID != "" {
					return nil, errors.New("transcription usage ledger is missing")
				}
				data.LegacySeconds = make(map[string]float64, 2)
				for _, name := range []string{"microphone", "system"} {
					if seconds := prior.Tracks[name].SubmittedSeconds; seconds > 0 {
						data.LegacySeconds[name] = seconds
					}
				}
			}
		}
	} else if err != nil {
		return nil, err
	} else if data.MeetingID != pin.MeetingID || data.Backend != pin.Backend || data.Model != pin.Model {
		return nil, errors.New("conflicting transcription usage ledger identity or model")
	}
	if n := len(data.Attempts); n > 0 && data.Attempts[n-1].State == "active" {
		data.Attempts[n-1].State = "interrupted"
	}
	data.Attempts = append(data.Attempts, usageAttempt{ID: meeting.NewID(), State: "active", Replay: replay})
	u := &usageLedger{path: filepath.Join(root, usageFile), write: atomicJSON}
	if err := u.persist(data); err != nil {
		return nil, err
	}
	return u, nil
}

// The caller holds mu or is constructing the ledger. After any write failure,
// do not overwrite an on-disk snapshot that may already have been renamed.
func (u *usageLedger) persist(next usageData) error {
	if err := u.write(u.path, next); err != nil {
		u.err = fmt.Errorf("persist transcription usage: %w", err)
		return u.err
	}
	u.data = next
	return nil
}

func (u *usageLedger) update(change func(*usageAttempt) error) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.err != nil {
		return u.err
	}
	next := u.data
	next.Attempts = slices.Clone(next.Attempts)
	current := &next.Attempts[len(next.Attempts)-1]
	if current.State != "active" {
		return errors.New("transcription usage attempt is not active")
	}
	if err := change(current); err != nil {
		return err
	}
	return u.persist(next)
}

func (u *usageLedger) submit(track string, size int, send func() error) error {
	n := int64(size)
	if err := u.update(func(a *usageAttempt) error {
		c := a.track(track)
		if c == nil || c.Uncertain != 0 || n <= 0 || n%2 != 0 || n > math.MaxInt64-c.Written {
			return errors.New("invalid or unresolved transcription append")
		}
		c.Uncertain = n
		return nil
	}); err != nil {
		return err
	}
	if err := send(); err != nil {
		return err // A failed local write does not prove that no bytes got out.
	}
	return u.update(func(a *usageAttempt) error {
		c := a.track(track)
		c.Written += c.Uncertain
		c.Uncertain = 0
		return nil
	})
}

func (u *usageLedger) finish() error {
	return u.update(func(a *usageAttempt) error {
		a.State = "closed"
		return nil
	})
}

func (u *usageLedger) apply(status *Status) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.data.apply(status)
}

package transcription

import (
	"encoding/json"
	"errors"
	"math"
	"slices"
)

// These are wire units and a reference rate, not a historical price table.
const UsageBytesPerMinute = 60 * pcmBytesPerSecond
const OpenAIReferenceUSD = estimatedUSDPerMinute

// Keep replay explicit in reports without changing the ledger writer.
type ReportAttempt struct {
	ID         string        `json:"id"`
	State      string        `json:"state"`
	Replay     bool          `json:"replay"`
	Microphone usageCounters `json:"microphone"`
	System     usageCounters `json:"system"`
}

type UsageSnapshot struct {
	Provider         string             `json:"provider"`
	Model            string             `json:"model"`
	LegacyIncomplete bool               `json:"legacy_incomplete"`
	LegacySeconds    map[string]float64 `json:"excluded_legacy_seconds,omitempty"`
	Attempts         []ReportAttempt    `json:"attempts"`
}

// Lowercase alone doesn't prevent encoding/json from folding a long s to s.
func onlyUsageKeys(m metadata, allowed ...string) bool {
	for k := range m {
		if !slices.Contains(allowed, k) {
			return false
		}
	}
	return true
}

// DecodeUsage validates one pinned file without opening the transcript store.
// The report also rejects ambiguous nested keys, which encoding/json would merge.
func DecodeUsage(raw []byte, id string) (UsageSnapshot, error) {
	invalid := errors.New("invalid_ledger")
	m, err := parseMetadata(raw, usageFile)
	if err != nil {
		return UsageSnapshot{}, invalid
	}
	d, err := validateUsage(m)
	if err != nil {
		return UsageSnapshot{}, invalid
	}
	if d.MeetingID != id {
		return UsageSnapshot{}, errors.New("identity_conflict")
	}
	var attempts []json.RawMessage
	if !m.field("attempts", &attempts) {
		return UsageSnapshot{}, invalid
	}
	rows := make([]ReportAttempt, len(attempts))
	for i, raw := range attempts {
		a, err := parseMetadata(raw, usageFile)
		if err != nil || !onlyUsageKeys(a, "id", "state", "replay", "microphone", "system") || string(a["replay"]) == "null" {
			return UsageSnapshot{}, invalid
		}
		attempt := d.Attempts[i]
		rows[i] = ReportAttempt{attempt.ID, attempt.State, attempt.Replay, attempt.Microphone, attempt.System}
		for _, name := range []string{"microphone", "system"} {
			c, err := parseMetadata(a[name], usageFile)
			counters := d.Attempts[i].track(name)
			if err != nil || counters.Uncertain > math.MaxInt64-counters.Written {
				return UsageSnapshot{}, invalid
			}
			if !onlyUsageKeys(c, "written_bytes", "uncertain_bytes") {
				return UsageSnapshot{}, invalid
			}
		}
	}
	if raw := m["legacy_seconds"]; raw != nil {
		legacy, err := parseMetadata(raw, usageFile)
		if err != nil || !onlyUsageKeys(legacy, "microphone", "system") {
			return UsageSnapshot{}, invalid
		}
		for _, v := range legacy {
			if string(v) == "null" {
				return UsageSnapshot{}, invalid
			}
		}
	}
	return UsageSnapshot{d.Backend, d.Model, d.LegacyIncomplete, d.LegacySeconds, rows}, nil
}

package recorder

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/cwebley/trailmix/internal/transcription"
)

// Presentation only. Never use the labels or warning level for control,
// retry decisions or assistant evidence.
type healthDisplay struct {
	MissingBounds map[string]bool `json:"missing_bounds,omitempty"`
	Summary       string          `json:"summary"`
	Warning       bool            `json:"warning"`
	Details       []string        `json:"details"`
}

// The v1 numeric fields decode both absent and null measurements as zero.
// Check ambiguous zeros against the same session bytes, before v1 serialization.
func (h *captureHealth) noteMissingBounds(data []byte) {
	for name, track := range h.Tracks {
		if (name == "microphone" || name == "system") && track.LastCapturedSeconds == 0 {
			if h.missingBounds == nil {
				h.missingBounds = make(map[string]bool)
			}
			h.missingBounds[name] = true
		}
	}
	if len(h.missingBounds) == 0 {
		return
	}
	var bounds struct {
		Tracks map[string]struct {
			End *float64 `json:"end_seconds"`
		} `json:"tracks"`
		Capture *struct {
			Tracks map[string]struct {
				Last *float64 `json:"last_captured_seconds"`
			} `json:"tracks"`
		} `json:"capture"`
	}
	if err := json.Unmarshal(data, &bounds); err != nil {
		return // Keep ambiguous values unknown.
	}
	for name := range h.missingBounds {
		measured := bounds.Tracks[name].End
		if bounds.Capture != nil {
			measured = bounds.Capture.Tracks[name].Last
		}
		if measured != nil {
			delete(h.missingBounds, name)
		}
	}
	// Only raw counters synthesize a meeting boundary from track values.
	if bounds.Capture == nil && len(h.missingBounds) == len(h.Tracks) {
		h.missingBounds["overall"] = true
	}
}

func (s transcriptSnapshot) displayStatus() transcription.Status {
	if s.replay != nil {
		return *s.replay
	}
	return s.Transcription
}

// Avoid changing the capture summary used as assistant evidence.
func (s transcriptSnapshot) displayCaptureSummary() string {
	if s.Capture == nil || len(s.Capture.missingBounds) == 0 {
		return captureSummary(s.Capture)
	}
	h := *s.Capture
	h.Tracks = maps.Clone(h.Tracks)
	for name := range h.missingBounds {
		delete(h.Tracks, name)
	}
	if h.missingBounds["overall"] {
		h.LastCapturedSeconds = nil
	}
	return captureSummary(&h)
}

func (d *healthDisplay) notice(label string, warning bool) {
	d.Summary += " · " + label
	d.Warning = d.Warning || warning
}

// Render the observer's current view, not its cached poll response. The
// sample may still be useful after expiry but cannot establish activity.
func (o *observer) health() healthDisplay {
	b, _ := o.view()
	d := healthDisplay{Summary: b.Phase, Details: []string{}}
	if b.Reason != "" && b.Phase != "idle" {
		d.notice(strings.ReplaceAll(b.Reason, "_", " "), true)
	}
	if x := b.Sample; x != nil {
		if b.Phase == "stale" {
			d.notice("last known", true)
			if o.sample.Phase != "stale" {
				d.notice(o.sample.Phase, true)
			}
			if o.sample.Phase == "failed" {
				d.notice(strings.ReplaceAll(o.sample.Reason, "_", " "), true)
			}
		}
		d.notice("transcription: "+x.Transcription, x.Transcription == "degraded" || x.Transcription == "unknown")
		d.Details = append(d.Details, fmt.Sprintf("Capture clock: %.9gs", x.Elapsed))
		for _, track := range []struct{ name, state string }{{"microphone", x.Microphone}, {"system", x.System}} {
			label := track.name + ": " + strings.ReplaceAll(track.state, "_", " ")
			d.Details = append(d.Details, label)
			if track.state != "buffers" {
				d.notice(label, true)
			}
		}
	}
	return d
}

// A transcript can see a final before its pending entry retires. Preserve
// the editor's treatment of those IDs without changing the raw snapshot.
func (s transcriptSnapshot) health() healthDisplay {
	return *displayCoverage(s.Capture, s.presentationStatus()).Display
}

func (s transcriptSnapshot) presentationStatus() transcription.Status {
	tx := s.displayStatus()
	finals := make(map[string]string, len(s.Passages))
	for _, p := range s.Passages {
		finals[p.ID] = p.Track
	}
	tx.Tracks = maps.Clone(tx.Tracks)
	for name, t := range tx.Tracks {
		t.Pending = slices.DeleteFunc(t.PendingForDisplay(), func(r transcription.Range) bool { return finals[r.ID] == name })
		tx.Tracks[name] = t
	}
	return tx
}

// Never echo the diagnostic suffix of a saved warning.
func bufferWarnings(name string, warnings []string) []string {
	var lines []string
	for _, w := range warnings {
		var label string
		switch {
		case strings.HasPrefix(w, name+": no recent audio buffers;"):
			label = name + ": no recent buffers"
		case w == name+": no audio buffers received":
			label = name + ": no buffers"
		case strings.HasPrefix(w, name+": only silent samples received;"):
			label = name + ": zero peak"
		}
		if label != "" && !slices.Contains(lines, label) {
			lines = append(lines, label)
		}
	}
	return lines
}

func displayCoverage(h *captureHealth, tx transcription.Status) coverageAssessment {
	return displayWithSessionErrors(h, tx, nil)
}

func displayWithSessionErrors(h *captureHealth, tx transcription.Status, extraErrors map[string]bool) coverageAssessment {
	a := assessCoverage(h, tx)
	capture := "unknown"
	if h != nil {
		switch h.State {
		case "starting", "recording", "stopping", "stopped", "failed", "interrupted":
			capture = h.State
		}
	}
	phase := tx.State
	switch phase {
	case "streaming", "complete", "degraded", "interrupted":
	default:
		phase = "unknown"
	}
	d := healthDisplay{Summary: "Capture: " + capture + " · transcription: " + phase,
		Warning: capture != "stopped" && !active(capture) || phase == "unknown" || phase == "interrupted"}
	// Neither saved reader verifies a current writer and clock like 011.
	trackActive := func(state string) bool { return state == "starting" || state == "streaming" }
	if active(capture) || phase == "streaming" || trackActive(tx.Tracks["microphone"].State) || trackActive(tx.Tracks["system"].State) {
		d.Summary = "Last saved, activity unverified · " + d.Summary
		d.Warning = true
	}
	if tx.UsageUnavailable {
		d.notice("submission telemetry unavailable", true)
	}
	var warnings []string
	if h != nil {
		warnings = slices.Concat(h.Warnings, h.displayWarnings)
	}
	if h != nil && (h.Error != "" || len(warnings) != 0) {
		d.notice("capture warning", true)
	}
	if h != nil {
		d.MissingBounds = h.missingBounds
		if h.sessionFailed && capture == "stopped" {
			d.notice("persistence failed", true)
		} else if h.sessionFailed && capture != "failed" {
			d.notice("session failed", true)
		}
	}
	shortTail := false
	for _, c := range a.Tracks {
		d.Details = append(d.Details, bufferWarnings(c.Name, warnings)...)
		last := "unknown"
		if h != nil {
			if observed, ok := h.Tracks[c.Name]; ok && !h.missingBounds[c.Name] && observed.LastCapturedSeconds >= 0 {
				last = fmt.Sprintf("%.9gs", observed.LastCapturedSeconds)
			}
		}
		if last == "unknown" {
			d.notice(c.Name+": audio unknown", true)
		}
		line := c.Name + ": " + c.State + ", last audio=" + last
		if c.State != "missing" {
			t := tx.Tracks[c.Name]
			finals, empty := fmt.Sprint(c.Finals), fmt.Sprint(c.Empty)
			invalid := c.Finals < 0 || c.Empty < 0 || c.Empty > c.Finals
			if invalid || t.MissingFinals {
				finals = "unknown"
			}
			if invalid || t.MissingEmptyFinals {
				empty = "unknown"
			}
			if invalid {
				d.notice(c.Name+": invalid final counts", true)
			} else if t.MissingFinals || t.MissingEmptyFinals {
				d.notice(c.Name+": final counts incomplete", true)
			}
			if trackActive(c.State) && phase != "streaming" {
				d.notice(c.Name+": "+c.State, true)
			}
			line += fmt.Sprintf(", finals=%s (textless=%s), provisional=%d", finals, empty, c.Provisional)
		}
		d.Details = append(d.Details, line)
		if c.Discontinuities > 0 {
			d.notice(fmt.Sprintf("%s: %d clock jumps", c.Name, c.Discontinuities), true)
		}
		if c.Error || extraErrors[c.Name] {
			d.notice(c.Name+": track error", true)
		} else if c.State == "missing" || c.State == "unknown" || c.State == "interrupted" {
			d.notice(c.Name+": "+c.State, true)
		}
		if c.Provisional > 0 && c.State != "streaming" {
			d.notice(c.Name+": provisional text", true)
		}
		if tx.Tracks[c.Name].MissingUncertainty {
			d.notice(c.Name+": submission telemetry unavailable", true)
		} else if c.Uncertain < 0 {
			d.notice(c.Name+": invalid submission telemetry", true)
			d.Details = append(d.Details, c.Name+": uncertain submission duration unknown")
		} else if c.Uncertain > 0 {
			d.notice(c.Name+": uncertain submission", true)
			qualifier := ""
			if tx.UsageUnavailable {
				qualifier = "last saved, unverified: "
			}
			d.Details = append(d.Details, fmt.Sprintf("%s: %s%.6gs uncertain submission, location unknown", c.Name, qualifier, c.Uncertain))
		}
		if c.UnknownBounds > 0 {
			d.notice(c.Name+": pending with unknown bounds", true)
		}
		// Allow one rounding step at the endpoint, e.g. 0.57 + 1 rounds below 1.57.
		minor := len(c.Pending) == 1 && c.Pending[0].Tail && c.Pending[0].Reason == "unfinalized" &&
			c.Pending[0].End <= math.Nextafter(c.Pending[0].Start+1, math.Inf(1))
		if minor {
			shortTail = true
			d.notice(c.Name+": short tail", false)
		} else if len(c.Pending) > 0 {
			d.notice(fmt.Sprintf("%s: %.6gs pending", c.Name, c.PendingSeconds), true)
		} else if c.State == "degraded" {
			d.notice(c.Name+": degraded", true)
		}
		for _, r := range c.Pending {
			d.Details = append(d.Details, c.Name+": "+r.String())
		}
	}
	if phase == "degraded" && !shortTail {
		d.Warning = true
	}
	a.Display = &d
	return a
}

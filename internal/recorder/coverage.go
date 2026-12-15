package recorder

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/cwebley/trailmix/internal/transcription"
)

// Coverage describes saved telemetry, never speech, accuracy or passage availability.
// Source names live alongside the assessment in the catalog item.
type coverageAssessment struct {
	Problem string `json:"problem,omitempty"`
	*CoverageFacts
}

type CoverageFacts struct {
	CaptureWarning bool            `json:"capture_warning"`
	Last           *float64        `json:"last_captured_seconds,omitempty"`
	Incomplete     bool            `json:"transcription_incomplete"`
	Tracks         []trackCoverage `json:"tracks"`
}

type trackCoverage struct {
	Name            string             `json:"track"`
	Last            *float64           `json:"last_captured_seconds,omitempty"`
	Discontinuities int                `json:"discontinuities,omitempty"`
	State           string             `json:"state"`
	Error           bool               `json:"track_error,omitempty"`
	Finals          int                `json:"finals"`
	Empty           int                `json:"empty_finals"`
	Provisional     int                `json:"provisional"`
	Uncertain       float64            `json:"uncertain_submission_seconds,omitempty"`
	Pending         []coverageInterval `json:"intervals,omitempty"`
	PendingSeconds  float64            `json:"pending_seconds,omitempty"`
	UnknownBounds   int                `json:"unknown_bounds,omitempty"`
}

type coverageInterval struct {
	Reason string  `json:"reason"`
	Start  float64 `json:"start_seconds"`
	End    float64 `json:"end_seconds"`
	Tail   bool    `json:"tail,omitempty"`
}

func assessCoverage(h *captureHealth, s transcription.Status) coverageAssessment {
	a := coverageAssessment{CoverageFacts: &CoverageFacts{
		CaptureWarning: h == nil || h.State != "stopped" || h.Error != "" || len(h.Warnings) > 0, Incomplete: s.State != "complete"}}
	if h != nil {
		a.Last = h.LastCapturedSeconds
	}
	for _, name := range []string{"microphone", "system"} {
		c := trackCoverage{Name: name, State: "missing"}
		if h != nil {
			if observed, ok := h.Tracks[name]; ok && observed.LastCapturedSeconds > 0 {
				c.Last = &observed.LastCapturedSeconds
			}
			c.Discontinuities = h.Discontinuities[name]
		}
		if t, ok := s.Tracks[name]; ok {
			switch t.State {
			case "starting", "streaming", "complete", "degraded", "interrupted":
				c.State = t.State
			default:
				c.State = "unknown"
			}
			c.Error = t.Error != ""
			c.Finals, c.Empty, c.Provisional, c.Uncertain = t.Finals, t.EmptyFinals, len(t.Provisional), t.UncertainSubmissionSeconds
			c.addPending(t.Pending)
		}
		if c.State != "complete" || c.Error || c.Provisional > 0 || len(c.Pending) > 0 || c.UnknownBounds > 0 {
			a.Incomplete = true
		}
		a.Tracks = append(a.Tracks, c)
	}
	return a
}

func (c *trackCoverage) addPending(ranges []transcription.Range) {
	for _, r := range ranges {
		if r.Start < 0 || r.End <= r.Start || r.Track != "" && r.Track != c.Name {
			c.UnknownBounds++
			continue
		}
		reason := "unfinalized"
		// retainUnread marks the unprocessed suffix. Other pending intervals
		// do not establish whether the provider received the audio.
		if r.ID == c.Name+"-unprocessed" {
			reason = "unsubmitted"
		}
		c.Pending = append(c.Pending, coverageInterval{Reason: reason, Start: r.Start, End: r.End})
	}
	sort.Slice(c.Pending, func(i, j int) bool { return c.Pending[i].Start < c.Pending[j].Start })
	// Union half-open ranges per reason. Count overlaps between reasons only
	// once in the track total, never combine clocks across tracks.
	last := map[string]int{}
	merged := c.Pending[:0]
	var end float64
	for _, r := range c.Pending {
		c.PendingSeconds += max(0, r.End-max(end, r.Start))
		end = max(end, r.End)
		if i, ok := last[r.Reason]; ok && r.Start <= merged[i].End {
			merged[i].End = max(merged[i].End, r.End)
			continue
		}
		last[r.Reason] = len(merged)
		merged = append(merged, r)
	}
	c.Pending = merged
	for i, r := range merged {
		merged[i].Tail = c.Last != nil && math.Abs(*c.Last-r.End) < 0.000001
	}
}

func (r coverageInterval) String() string {
	location := ""
	if r.Tail {
		location = " at capture end"
	}
	return fmt.Sprintf("%.6gs %s%s [%.9g, %.9g)", r.End-r.Start, r.Reason, location, r.Start, r.End)
}

func (c trackCoverage) summary() string {
	var parts []string
	if c.Discontinuities > 0 {
		parts = append(parts, fmt.Sprintf("capture discontinuities: %d", c.Discontinuities))
	}
	if len(c.Pending) == 1 {
		parts = append(parts, c.Pending[0].String())
	} else if len(c.Pending) > 1 {
		parts = append(parts, fmt.Sprintf("%.6gs pending in %d ranges", c.PendingSeconds, len(c.Pending)))
	}
	if c.UnknownBounds > 0 {
		parts = append(parts, "pending with unknown bounds")
	}
	if c.Provisional > 0 {
		parts = append(parts, "provisional text")
	}
	if c.Uncertain > 0 {
		parts = append(parts, fmt.Sprintf("%.6gs uncertain submission", c.Uncertain))
	}
	if c.Error {
		parts = append(parts, "track error")
	}
	if c.State != "complete" {
		parts = append(parts, c.State)
	}
	if len(parts) == 0 {
		return ""
	}
	return c.Name + ": " + strings.Join(parts, ", ") + "."
}

func (a coverageAssessment) print() {
	if a.Problem != "" {
		fmt.Println("Coverage unknown:", a.Problem)
		return
	}
	fmt.Printf("Capture warning=%t transcription incomplete=%t\n", a.CaptureWarning, a.Incomplete)
	for _, c := range a.Tracks {
		last := "unknown"
		if c.Last != nil {
			last = fmt.Sprintf("%.9gs", *c.Last)
		}
		fmt.Printf("%s: %s, last audio=%s, finals=%d (textless=%d)\n", c.Name, c.State, last, c.Finals, c.Empty)
		if detail := c.summary(); detail != "" {
			fmt.Println(" ", detail)
		}
		if len(c.Pending) > 1 {
			for _, r := range c.Pending {
				fmt.Println("   ", r)
			}
		}
	}
}

package recorder

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"time"
)

const briefVerb = "brief.v1"

// Only the writer can supply a live sample. Never embed status, errors,
// provider strings or arbitrary track names in this protocol.
type briefStatus struct {
	Version int    `json:"observer_version"`
	Phase   string `json:"phase"`
	Reason  string `json:"reason,omitempty"`
	writerIdentity
	Sample *briefSample `json:"sample,omitempty"`
}

type briefSample struct {
	Control       string  `json:"control"`
	Elapsed       float64 `json:"elapsed_seconds"`
	Age           float64 `json:"clock_age_seconds"`
	Microphone    string  `json:"microphone"`
	System        string  `json:"system"`
	Transcription string  `json:"transcription"`
}

func observation(phase, reason string) briefStatus {
	return briefStatus{Version: 1, Phase: phase, Reason: reason}
}

func briefTrack(s status, name string) string {
	t, ok := s.Tracks[name]
	switch {
	case !ok:
		return "unknown"
	case t.Frames <= 0:
		return "no_buffers"
	case t.Gaps > 0:
		return "discontinuity"
	case s.ElapsedSeconds-t.EndSeconds > 3:
		return "no_recent_buffers"
	case t.PeakMax == 0:
		return "zero_peak"
	default:
		return "buffers"
	}
}

func (s *session) brief() briefStatus {
	v := s.snapshot()
	b := observation(v.State, "")
	b.writerIdentity = s.identity
	x := &briefSample{Control: stopVerb, Elapsed: v.ElapsedSeconds, Microphone: briefTrack(v, "microphone"), System: briefTrack(v, "system"), Transcription: "off"}
	b.Sample = x
	if v.ClockAgeSeconds != nil {
		x.Age = *v.ClockAgeSeconds
	}
	if v.Transcription != nil {
		switch v.Transcription.State {
		case "streaming", "degraded", "complete":
			x.Transcription = v.Transcription.State
		default:
			x.Transcription = "unknown"
		}
	} else if v.State == "pending" || v.State == "starting" {
		x.Transcription = "unknown"
	}
	switch {
	case v.State == "failed" || v.Error != "":
		b.Phase, b.Reason = "failed", "capture_failed"
		if v.Capture.State == "stopped" {
			b.Reason = "persistence_failed"
		}
	case v.State == "pending":
		b.Phase = "starting"
	case v.State == "stopped":
		b.Phase = "finalizing"
	case v.State == "recording" && (v.ClockAgeSeconds == nil || x.Age >= staleAfter.Seconds()):
		b.Phase, b.Reason = "stale", "capture_clock"
	}
	return b
}

func (b briefStatus) validLive() bool {
	x := b.Sample
	if b.Version != 1 || !b.valid() || x == nil || x.Control != stopVerb || !(x.Elapsed >= 0 && x.Elapsed < 1e10 && x.Age >= 0 && x.Age < 1e10) {
		return false
	}
	tracks := []string{"unknown", "no_buffers", "discontinuity", "no_recent_buffers", "zero_peak", "buffers"}
	if !slices.Contains(tracks, x.Microphone) || !slices.Contains(tracks, x.System) || !slices.Contains([]string{"unknown", "off", "streaming", "degraded", "complete"}, x.Transcription) {
		return false
	}
	switch b.Phase {
	case "starting", "stopping", "finalizing":
		return b.Reason == ""
	case "recording":
		return b.Reason == "" && x.Age < staleAfter.Seconds()
	case "failed":
		return b.Reason == "capture_failed" || b.Reason == "persistence_failed"
	case "stale":
		return b.Reason == "capture_clock"
	}
	return false
}

// lastStatus creates the home and lock and can read historical evidence.
// Instead sample the existing writer guard, without creating or repairing it.
func withoutSocket(p paths) briefStatus {
	f, err := os.OpenFile(filepath.Join(p.home, "recorder.lock"), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return observation("unknown", "unverified_guard")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return observation("unknown", "unverified_guard")
	}
	if syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB) != nil {
		return observation("unreachable", "guard_unavailable")
	}
	return observation("idle", "guard_free")
}

func readBrief(p paths, timeout time.Duration) briefStatus {
	failure := observation("unreachable", "exchange_failed")
	deadline := time.Now().Add(timeout)
	conn, err := net.DialTimeout("unix", p.socket, timeout)
	if unavailable(err) {
		return withoutSocket(p)
	}
	if err != nil {
		return failure
	}
	defer conn.Close()
	if conn.SetDeadline(deadline) != nil || json.NewEncoder(conn).Encode(map[string]string{"command": briefVerb}) != nil {
		return failure
	}
	_ = conn.(*net.UnixConn).CloseWrite()
	data, err := io.ReadAll(io.LimitReader(conn, controlLimit+1))
	if err != nil {
		return failure
	}
	if string(bytes.TrimSpace(data)) == legacyRejection {
		return observation("unknown", "unsupported_recorder")
	}
	var b briefStatus
	if len(data) <= controlLimit && json.Unmarshal(data, &b) == nil && b.validLive() {
		// The private v1 frame has a canonical encoding. Reject duplicate,
		// aliased, missing, null and extra fields, including nested ones.
		canonical, _ := json.Marshal(b)
		if bytes.Equal(bytes.TrimSpace(data), canonical) {
			return b
		}
	}
	return observation("unknown", "invalid_reply")
}

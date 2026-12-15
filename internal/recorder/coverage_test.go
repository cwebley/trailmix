package recorder

import (
	"encoding/json"
	"math"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/cwebley/trailmix/internal/transcription"
)

func TestCoverageAssessment(t *testing.T) {
	h := coverageHealthFor(status{State: "failed", Tracks: map[string]track{"system": {Frames: 1, EndSeconds: 100}, "microphone": {Frames: 1, EndSeconds: 101, Gaps: 2}}})
	s := transcription.Status{State: "complete", Tracks: map[string]transcription.TrackStatus{"system": {State: "complete", Finals: 1, EmptyFinals: 1}, "microphone": {State: "complete"}}}
	a := assessCoverage(h, s)
	if !a.CaptureWarning || a.Incomplete || a.Tracks[1].Empty != 1 || a.Tracks[0].Discontinuities != 2 {
		t.Fatal(a.Tracks)
	}
	system := s.Tracks["system"]
	system.Pending = []transcription.Range{{Start: 99.1, End: 100}}
	system.Provisional = map[string]string{"PRIVATE": "PRIVATE"}
	s.Tracks["system"] = system
	mic := s.Tracks["microphone"]
	mic.Pending = []transcription.Range{{Start: 30, End: 60}, {Start: 10, End: 40}, {ID: "microphone-unprocessed", Start: 50, End: 70}}
	mic.UncertainSubmissionSeconds = 0.4
	s.Tracks["microphone"] = mic
	a = assessCoverage(h, s)
	m, r := a.Tracks[0], a.Tracks[1]
	if !a.Incomplete || m.PendingSeconds != 60 || len(m.Pending) != 2 || m.Pending[0].Start != 10 || m.Pending[0].End != 60 || m.Pending[0].Tail || m.Pending[1].Reason != "unsubmitted" || m.Uncertain != 0.4 || math.Abs(r.PendingSeconds-0.9) > 1e-8 || !r.Pending[0].Tail || r.Provisional != 1 {
		t.Fatal(a.Tracks)
	}
	if mic.Pending[0].Start != 30 {
		t.Fatal("mutated input")
	}
	snap := transcriptSnapshot{Capture: h, Transcription: s}
	warning := recapCoverage(snap)
	for _, want := range []string{"0.9s unfinalized at capture end", "60s pending", "provisional text", "missing or uncertain coverage"} {
		if !strings.Contains(warning, want) {
			t.Fatal(warning)
		}
	}
	notes := ""
	prompt, err := questionPrompt(askInput{Notes: &notes}, snap, citationEvidence{})
	if err != nil || strings.Contains(prompt+warning, "PRIVATE") || !strings.Contains(prompt, `"tail":true`) || !strings.Contains(prompt, `"empty_finals":1`) {
		t.Fatal(err, prompt)
	}
}

func TestCoverageRetainedDiscontinuity(t *testing.T) {
	_, n := recapTestFixture(t)
	putCatalog(t, n.Directory+"/session.json", `{"state":"stopped","capture":{"state":"stopped","last_captured_seconds":100},"tracks":{"system":{"frames":3,"end_seconds":100,"discontinuities":1}}}`)
	snap, err := readTranscript(n.Directory, n.ID)
	catalogOK(t, err)
	a := assessCoverage(snap.Capture, snap.Transcription)
	warning := recapCoverage(snap)
	if a.CaptureWarning || a.Incomplete || !strings.Contains(warning, "system: capture discontinuities: 1") || strings.Contains(warning, "missing or uncertain coverage") {
		t.Fatal(warning)
	}
	data, err := json.Marshal(snap)
	catalogOK(t, err)
	var retained transcriptSnapshot
	catalogOK(t, json.Unmarshal(data, &retained))
	if !reflect.DeepEqual(a, assessCoverage(retained.Capture, retained.Transcription)) || recapCoverage(retained) != warning {
		t.Fatal("changed assessment after snapshot recovery")
	}
}

func TestCoverageCatalog(t *testing.T) {
	home := t.TempDir()
	n := catalogFixture(t, home)
	q := catalogQuery{home: home, id: n.ID, coverage: true}
	session := n.Directory + "/session.json"
	tx := n.Directory + "/transcription/"
	putCatalog(t, session, `{"state":"failed","error":"PRIVATE","tracks":{"system":{"frames":4,"end_seconds":100},"microphone":{"frames":2,"end_seconds":99,"discontinuities":2}}}`)
	putCatalog(t, tx+"status.json", `{"meeting_id":"`+n.ID+`","state":"degraded","tracks":{"microphone":{"state":"complete","finals":1,"empty_finals":1},"system":{"state":"degraded","error":"PRIVATE","provisional":{"PRIVATE":"PRIVATE"},"incomplete_ranges":[{"start_seconds":99.1,"end_seconds":100}]}}}`)
	inspect := func() catalogReport {
		t.Helper()
		report, err := q.discover()
		catalogOK(t, err)
		data, err := json.Marshal(report)
		catalogOK(t, err)
		if strings.Contains(string(data), "PRIVATE") || report.Meeting.Coverage == nil {
			t.Fatal(string(data))
		}
		return report
	}
	report := inspect()
	a := report.Meeting.Coverage
	if report.Partial || !a.CaptureWarning || !a.Incomplete || a.Tracks[0].Empty != 1 || !a.Tracks[1].Pending[0].Tail || !a.Tracks[1].Error || a.Tracks[1].Provisional != 1 {
		t.Fatal(report, a)
	}
	for _, path := range []string{session, tx + "status.json", tx + "recovered.json"} {
		q.afterOriginal = func() { putCatalog(t, path+".new", recoveredFixture); catalogOK(t, os.Rename(path+".new", path)) }
		original, err := os.ReadFile(path)
		report = inspect()
		if !report.Partial || report.Meeting.Coverage.Problem != "state_changed" || report.Meeting.Coverage.CoverageFacts != nil || report.Meeting.Transcription.State != "unknown" {
			t.Fatal(path, report)
		}
		if err == nil {
			putCatalog(t, path, string(original))
		}
	}
	q.afterOriginal = nil
	putCatalog(t, tx+"recovered.json", strings.Replace(recoveredFixture, `"model"`, `"tracks":{"system":{"state":"complete","finals":7},"microphone":{"state":"complete"}},"model"`, 1))
	report = inspect()
	a = report.Meeting.Coverage
	if report.Partial || report.Meeting.Transcription.Source != "recovered" || a.Incomplete || !a.CaptureWarning || a.Tracks[1].Finals != 7 || a.Tracks[1].Provisional != 0 {
		t.Fatal(report, a)
	}
	putCatalog(t, tx+"recovered.json", "PRIVATE")
	report = inspect()
	if !report.Partial || report.Meeting.Transcription.State != "invalid" || report.Meeting.Coverage.Tracks[1].State != "missing" {
		t.Fatal(report)
	}
	catalogOK(t, os.Remove(tx+"recovered.json"))
	catalogOK(t, os.Remove(session))
	putCatalog(t, tx+"status.json", `{"meeting_id":"`+n.ID+`","state":"complete","tracks":{"system":{"state":"complete","incomplete_ranges":[{"end_seconds":8},{"start_seconds":1,"start_seconds":2,"end_seconds":3}]}}}`)
	report = inspect()
	a = report.Meeting.Coverage
	if !report.Partial || !a.Incomplete || a.Tracks[1].UnknownBounds != 2 || a.Tracks[1].PendingSeconds != 0 || a.Tracks[0].State != "missing" {
		t.Fatal(report, a)
	}
}

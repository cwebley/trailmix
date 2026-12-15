package recorder

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/cwebley/trailmix/internal/transcription"
)

func TestObserverHealth(t *testing.T) {
	now := time.Now()
	o := observer{now: func() time.Time { return now }}
	req, _ := o.poll()
	b := testWriter().brief()
	b.Phase, b.Reason = "recording", ""
	b.Sample = &briefSample{Control: stopVerb, Elapsed: 80, Microphone: "no_recent_buffers", System: "unknown", Transcription: "degraded"}
	o.receive(req, b)
	d := o.health()
	const want = "transcription: degraded · microphone: no recent buffers · system: unknown"
	if !d.Warning || d.Summary != "recording · "+want || d.Details[0] != "Capture clock: 80s" {
		t.Fatal(d)
	}
	now = now.Add(staleAfter)
	if stale := o.health(); stale.Summary != "stale · sample age · last known · recording · "+want || !reflect.DeepEqual(stale.Details, d.Details) {
		t.Fatal(stale)
	}
}

func TestObserverHealthPersistence(t *testing.T) {
	w := testWriter()
	w.status.State, w.status.Error = "failed", "PRIVATE"
	w.status.Capture = &captureHealth{State: "stopped"}
	o := observer{now: time.Now}
	req, _ := o.poll()
	o.receive(req, w.brief())
	if d := o.health(); !d.Warning || !strings.Contains(d.Summary, "persistence failed") || strings.Contains(d.Summary, "PRIVATE") {
		t.Fatal(d)
	}
}

func TestHealthDisplayBeforeFirstStatus(t *testing.T) {
	dir := t.TempDir()
	root := dir + "/transcription/"
	putCatalog(t, root+"writer.lock", "")
	const zero = `{"written_bytes":0,"uncertain_bytes":0}`
	putCatalog(t, root+"usage.json", fmt.Sprintf(`{"version":1,"meeting_id":%q,"backend":"deepgram","model":"nova-3","legacy_incomplete":false,"attempts":[{"id":%q,"state":"active","microphone":%s,"system":%s}]}`, catalogID, catalogID, zero, zero))
	_, s, err := transcription.Read(dir)
	if err != nil || s.State != "interrupted" || s.UsageUnavailable || s.AttemptID != catalogID {
		t.Fatal(s, err)
	}
	for _, name := range []string{"microphone", "system"} {
		if track := s.Tracks[name]; !track.MissingFinals || !track.MissingEmptyFinals {
			t.Fatal(name, track)
		}
	}
}

func TestHealthDisplayStaleAccounting(t *testing.T) {
	s := transcriptSnapshot{Transcription: transcription.Status{State: "complete", UsageUnavailable: true, Tracks: map[string]transcription.TrackStatus{"system": {State: "complete", UncertainSubmissionSeconds: 2}}}}
	d := s.health()
	if !d.Warning || !strings.Contains(strings.Join(d.Details, "\n"), "last saved, unverified: 2s uncertain submission, location unknown") {
		t.Fatal(d)
	}
}

func TestHealthDisplayBoundaries(t *testing.T) {
	h := &captureHealth{State: "stopped", Tracks: map[string]capturedTrackHealth{"microphone": {LastCapturedSeconds: 10}, "system": {LastCapturedSeconds: 10}}}
	tx := transcription.Status{State: "degraded", Tracks: map[string]transcription.TrackStatus{"system": {State: "complete"}}}
	for _, tt := range []struct {
		start, end float64
		warning    bool
	}{{9, 10, false}, {8.99, 10, true}, {2, 2.1, true}} {
		tx.Tracks["microphone"] = transcription.TrackStatus{State: "degraded", Pending: []transcription.Range{{ID: "mic", Start: tt.start, End: tt.end}}}
		if d := displayCoverage(h, tx).Display; d.Warning != tt.warning {
			t.Fatal(tt, d)
		}
	}
	for _, tt := range []struct {
		start, end float64
		warning    bool
	}{{0.57, 1.57, false}, {0.57, 1.570001, true}, {1.2, 2.2, false}, {1.19, 2.2, true}} {
		h.Tracks["microphone"] = capturedTrackHealth{LastCapturedSeconds: tt.end}
		tx.Tracks["microphone"] = transcription.TrackStatus{State: "degraded", Pending: []transcription.Range{{ID: "mic", Start: tt.start, End: tt.end}}}
		if d := displayCoverage(h, tx).Display; d.Warning != tt.warning {
			t.Fatal(tt, d)
		}
	}
	s := transcriptSnapshot{Capture: h, Transcription: tx, Passages: []transcription.Passage{{Range: transcription.Range{ID: "mic", Track: "microphone"}}}}
	if strings.Contains(s.health().Summary, "pending") || len(s.Transcription.Tracks["microphone"].Pending) != 1 {
		t.Fatal("retired range shown or raw status changed")
	}
}

// Feed the real CLI's v1 snapshots to the headless renderer. The same
// expected lines must appear in metadata-only inspection and the Go model.
func TestHealthDisplayGolden(t *testing.T) {
	p := testPaths(t)
	var err error
	p.home, err = filepath.EvalSymlinks(p.home)
	catalogOK(t, err)
	build := exec.Command("go", "build", "-o", p.home+"/bin/trailmix", "./cmd/trailmix")
	build.Dir = "../.."
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	n := catalogFixture(t, p.home)
	run := func(args ...string) string {
		t.Helper()
		out, err := skillProcess(t, p, args...).CombinedOutput()
		if err != nil {
			t.Fatalf("%v %v %s", args, err, out)
		}
		return string(out)
	}
	editor := func(t *testing.T, raw, summary, detail string, warning bool) {
		t.Run("editor", func(t *testing.T) {
			if _, err := exec.LookPath("nvim"); err != nil {
				t.Skip("Neovim unavailable")
			}
			file := p.home + "/fixture.json"
			putCatalog(t, file, raw)
			cmd := exec.Command("nvim", "--headless", "-u", "NONE", "--noplugin", "-i", "NONE", "-l", "tests/nvim/health_display.lua", file, summary, detail, fmt.Sprint(warning))
			cmd.Dir = "../.."
			cmd.Env = skillProcess(t, p).Env
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v %s", err, out)
			}
		})
	}
	const both = `"microphone":{"frames":1,"end_seconds":100},"system":{"frames":1,"end_seconds":100}`
	const short = `"microphone":{"frames":1,"end_seconds":100},"system":{"frames":1,"end_seconds":0.9}`
	const unknown = "system: pending with unknown bounds · system: degraded"
	const ok = `{"state":"complete"}`
	const base = "Capture: stopped · transcription: degraded · "
	for _, tt := range []struct {
		name, audio, mic, system, summary, detail string
		warning                                   bool
	}{
		{"mixed", short, `{"state":"streaming"}`, `{"state":"degraded","incomplete_ranges":[{"id":"a","start_seconds":0,"end_seconds":0.9}]}`, "Last saved, activity unverified · " + base + "microphone: streaming · system: short tail", "microphone: streaming", true},
		{"counts-null", both, ok, `{"state":"complete","finals":null,"empty_finals":null}`, "Capture: stopped · transcription: complete · system: final counts incomplete", "finals=unknown (textless=unknown)", true},
		{"counts-omitted", both, ok, `{"state":"complete","finals":8}`, "Capture: stopped · transcription: complete · system: final counts incomplete", "finals=8 (textless=unknown)", true},
		{"counts-zero", both, ok, `{"state":"complete","finals":0,"empty_finals":0}`, "Capture: stopped · transcription: complete", "system: complete, last audio=100s, finals=0 (textless=0)", false},
		{"cached-warning", `"microphone":{"last_captured_seconds":100},"system":{"last_captured_seconds":100}`, ok, ok, "Capture: stopped · transcription: complete · capture warning", "microphone: no recent buffers", true},
		{"counts-uncertain-null", both, ok, `{"state":"complete","uncertain_submission_seconds":null}`, "Capture: stopped · transcription: complete · system: submission telemetry unavailable", "system: complete", true},
		{"counts-uncertain-zero", both, ok, `{"state":"complete","uncertain_submission_seconds":0}`, "Capture: stopped · transcription: complete", "system: complete", false},
		{"negative", short, ok, `{"state":"degraded","incomplete_ranges":[{"id":"a","start_seconds":-1,"end_seconds":0.9}]}`, base + unknown, "system: degraded", true},
		{"pending-zero", short, ok, `{"state":"degraded","incomplete_ranges":[{"id":"a","start_seconds":0,"end_seconds":0.9}]}`, base + "system: short tail", "system: 0.9s unfinalized at capture end [0, 0.9)", false},
		{"pending-null", short, ok, `{"state":"degraded","incomplete_ranges":[{"id":"a","start_seconds":null,"end_seconds":0.9}]}`, base + unknown, "system: degraded, last audio=0.9s", true},
		{"pending-omitted", short, ok, `{"state":"degraded","incomplete_ranges":[{"id":"a","end_seconds":0.9}]}`, base + unknown, "system: degraded, last audio=0.9s", true},
		{"cached-failure", `"microphone":{"last_captured_seconds":100},"system":{"last_captured_seconds":100}`, ok, ok, "Capture: stopped · transcription: complete · persistence failed", "system: complete, last audio=100s", true},
		{"cached-extra", `"microphone":{"last_captured_seconds":100},"system":{"last_captured_seconds":100},"PRIVATE":{"error":"PRIVATE"},"overall":{}`, ok, ok, "Capture: stopped · transcription: complete", "system: complete, last audio=100s", false},
		{"tail", both, ok, `{"state":"degraded","incomplete_ranges":[{"id":"a","start_seconds":99.1,"end_seconds":100}]}`, base + "system: short tail", "system: 0.9s unfinalized at capture end [99.1, 100)", false},
		{"newer", both, ok, `{"state":"degraded","incomplete_ranges":[{"id":"a","start_seconds":99.1,"end_seconds":100}]}`, base + "system: track error · system: short tail", "system: 0.9s unfinalized at capture end [99.1, 100)", true},
		{"zero", `"microphone":{"frames":1,"end_seconds":100},"system":{"frames":1,"end_seconds":0}`, ok, ok, "Capture: stopped · transcription: complete", "system: complete, last audio=0s", false},
		{"absent", `"microphone":{"frames":1,"end_seconds":100}`, ok, ok, "Capture: stopped · transcription: complete · system: audio unknown", "system: complete, last audio=unknown", true},
		{"omitted", `"microphone":{"frames":1,"end_seconds":100},"system":{"frames":1}`, ok, ok, "Capture: stopped · transcription: complete · system: audio unknown", "system: complete, last audio=unknown", true},
		{"null", `"microphone":{"frames":1,"end_seconds":100},"system":{"frames":1,"end_seconds":null}`, ok, ok, "Capture: stopped · transcription: complete · system: audio unknown", "system: complete, last audio=unknown", true},
		{"cached-zero", `"microphone":{"last_captured_seconds":100},"system":{"last_captured_seconds":0}`, ok, ok, "Capture: stopped · transcription: complete", "system: complete, last audio=0s", false},
		{"cached-omitted", `"microphone":{"last_captured_seconds":100},"system":{}`, ok, ok, "Capture: stopped · transcription: complete · system: audio unknown", "system: complete, last audio=unknown", true},
		{"cached-null", `"microphone":{"last_captured_seconds":100},"system":{"last_captured_seconds":null}`, ok, ok, "Capture: stopped · transcription: complete · system: audio unknown", "system: complete, last audio=unknown", true},
		{"cached-absent", `"microphone":{"last_captured_seconds":100}`, ok, ok, "Capture: stopped · transcription: complete · system: audio unknown", "system: complete, last audio=unknown", true},
		{"both-omitted", `"microphone":{"frames":1},"system":{"frames":1}`, ok, ok, "Capture: stopped · transcription: complete · microphone: audio unknown · system: audio unknown", "system: complete, last audio=unknown", true},
		{"middle", both, `{"state":"degraded","incomplete_ranges":[{"id":"a","start_seconds":10,"end_seconds":50},{"id":"b","start_seconds":25,"end_seconds":70}]}`, ok, base + "microphone: 60s pending", "microphone: 60s unfinalized [10, 70)", true},
		{"missing", `"microphone":{"frames":1,"end_seconds":100,"discontinuities":2}`, ok, `{"state":"degraded"}`, base + "microphone: 2 clock jumps · system: audio unknown · system: degraded", "system: degraded, last audio=unknown", true},
		{"dropped", `"microphone":{"frames":1,"end_seconds":12},"system":{"frames":1,"end_seconds":100}`, ok, ok, "Capture: stopped · transcription: complete · capture warning", "microphone: no recent buffers", true},
		{"submission", both, `{"state":"degraded","provisional":{"x":"PRIVATE"},"uncertain_submission_seconds":5,"incomplete_ranges":[{"id":"microphone-unprocessed","start_seconds":99.5,"end_seconds":100}]}`, ok, base + "microphone: provisional text · microphone: uncertain submission · microphone: 0.5s pending", "microphone: 0.5s unsubmitted at capture end [99.5, 100)", true},
		{"replay", both, `{"state":"complete","finals":2,"empty_finals":1}`, ok, "Capture: failed · transcription: complete · submission telemetry unavailable", "microphone: complete, last audio=100s, finals=2 (textless=1), provisional=0", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			capture, phase := "stopped", "degraded"
			if tt.name == "replay" {
				capture, phase = "failed", "complete"
			}
			if tt.mic == ok && tt.system == ok || strings.HasPrefix(tt.name, "counts-") {
				phase = "complete"
			}
			warnings := "[]"
			if tt.name == "dropped" {
				phase = "complete"
				warnings = `["microphone: no recent audio buffers; PRIVATE"]`
			}
			measured := func(track string) string {
				if strings.Contains(track, `"finals"`) {
					return track
				}
				return `{"finals":0,"empty_finals":0,` + track[1:]
			}
			status := fmt.Sprintf(`{"meeting_id":%q,"model":"fixture","backend":"deepgram","state":%q,"tracks":{"microphone":%s,"system":%s}}`, n.ID, phase, measured(tt.mic), measured(tt.system))
			sessionStatus := "null"
			if tt.name == "newer" {
				sessionStatus = strings.Replace(status, `"model":"fixture"`, `"updated_at":"2026-01-02T00:00:00Z"`, 1)
				sessionStatus = strings.Replace(sessionStatus, `"incomplete_ranges"`, `"error":"PRIVATE","incomplete_ranges"`, 1)
			}
			if tt.name == "replay" {
				sessionStatus = fmt.Sprintf(`{"meeting_id":%q,"updated_at":"2026-01-02T00:00:00Z","state":"degraded","tracks":{"system":{"state":"degraded","error":"SUPERSEDED","provisional":{"p":"SUPERSEDED"}}}}`, n.ID)
			}
			audio := `"tracks":{` + tt.audio + `}`
			if strings.HasPrefix(tt.name, "cached-") {
				audio = `"tracks":{` + both + `},"capture":{"state":"stopped",` + audio + `}`
			}
			if tt.name == "cached-warning" {
				audio = strings.Replace(audio, `"capture":{`, `"capture":{"warnings":["microphone: no recent audio buffers; PRIVATE"],`, 1)
			}
			sessionState := capture
			if tt.name == "cached-failure" {
				sessionState = "failed"
				audio += `,"error":"PRIVATE"`
			}
			putCatalog(t, n.Directory+"/session.json", fmt.Sprintf(`{"state":%q,%s,"warnings":%s,"transcription":%s}`, sessionState, audio, warnings, sessionStatus))
			dir := n.Directory + "/transcription/"
			if tt.name == "replay" {
				status = strings.Replace(status, `"model"`, `"usage_unavailable":true,"model"`, 1)
				putCatalog(t, dir+"recovered.json", `{"version":1,"passages":[],"status":`+status+`}`)
				defer os.Remove(dir + "recovered.json")
			} else {
				putCatalog(t, dir+"status.json", status)
			}
			if tt.name == "negative" {
				file := dir + "kept.passage.json"
				putCatalog(t, file, fmt.Sprintf(`{"meeting_id":%q,"id":"kept","track":"system","text":"Retained","start_seconds":0,"end_seconds":1}`, n.ID))
				defer os.Remove(file)
			}
			before := catalogTree(t, n.Directory)
			human := run("meetings", "show", n.ID, "--coverage")
			var report struct {
				Meeting catalogItem `json:"meeting"`
			}
			catalog := run("meetings", "show", n.ID, "--coverage", "--json")
			catalogOK(t, json.Unmarshal([]byte(catalog), &report))
			if strings.Contains(catalog, "PRIVATE") || tt.name == "cached-extra" && len(report.Meeting.Coverage.Display.MissingBounds) != 0 {
				t.Fatal(catalog)
			}
			plain := run("transcript", "--meeting", n.ID)
			if tt.name == "negative" && !strings.Contains(plain, "Retained") {
				t.Fatal(plain)
			}
			if !strings.Contains(plain, tt.summary) || tt.name == "cached-warning" && (strings.Contains(plain, "PRIVATE") || !strings.Contains(plain, tt.detail)) {
				t.Fatal(plain)
			}
			if strings.HasPrefix(tt.name, "pending-") && tt.name != "pending-zero" && (!strings.Contains(plain, "system: pending with unknown bounds") || strings.Contains(plain, "incomplete 0.00")) {
				t.Fatal(plain)
			}
			if tt.name == "both-omitted" && !strings.Contains(plain, "Last observed audio: unknown") {
				t.Fatal(plain)
			}
			if tt.name == "replay" && (!strings.Contains(plain, "Transcription: complete") || strings.Contains(plain, "SUPERSEDED")) {
				t.Fatal(plain)
			}
			if strings.Contains(tt.detail, "last audio=unknown") && strings.Contains(plain, "system last observed audio:") {
				t.Fatal(plain)
			}
			raw := run("transcript", "--meeting", n.ID, "--json")
			var legacy transcriptSnapshot
			catalogOK(t, json.Unmarshal([]byte(raw), &legacy))
			if tt.name == "replay" {
				phase = "degraded" // The raw v1 field retains the newer session.
			}
			if legacy.MeetingID != n.ID || legacy.Capture.State != capture || legacy.Transcription.State != phase {
				t.Fatal(raw)
			}
			if tt.name == "newer" && report.Meeting.Coverage.Tracks[1].Error {
				t.Fatal("session error changed published coverage")
			}
			var response struct {
				Display healthDisplay `json:"health_display"`
			}
			catalogOK(t, json.Unmarshal([]byte(raw), &response))
			d := response.Display
			if !reflect.DeepEqual(&d, report.Meeting.Coverage.Display) || d.Summary != tt.summary || d.Warning != tt.warning || !strings.Contains(strings.Join(d.Details, "\n"), tt.detail) || strings.Contains(human, "PRIVATE") {
				t.Fatal(d, human)
			}
			if tt.name == "submission" && !strings.Contains(human, "5s uncertain submission, location unknown") {
				t.Fatal(human)
			}
			for _, line := range append([]string{d.Summary}, d.Details...) {
				if !strings.Contains(human, line) || !strings.Contains(plain, line) || strings.Contains(plain, "[incomplete ") {
					t.Fatal(line, human)
				}
			}
			if catalogTree(t, n.Directory) != before {
				t.Fatal("history changed")
			}
			editor(t, raw, tt.summary, tt.detail, tt.warning)
		})
	}
	t.Run("session only", func(t *testing.T) {
		catalogOK(t, os.Remove(n.Directory+"/transcription/status.json"))
		for _, id := range []string{n.ID, "other"} {
			putCatalog(t, n.Directory+"/session.json", fmt.Sprintf(`{"state":"stopped","tracks":{%s},"transcription":{"meeting_id":%q,"tracks":{"system":{"error":"PRIVATE","finals":8}}}}`, both, id))
			result := run("meetings", "show", n.ID, "--coverage", "--json")
			var report struct {
				Meeting catalogItem `json:"meeting"`
			}
			catalogOK(t, json.Unmarshal([]byte(result), &report))
			a := report.Meeting.Coverage
			if strings.Contains(result, "PRIVATE") {
				t.Fatal(result)
			}
			if id != n.ID {
				if a.Problem != "invalid_metadata" {
					t.Fatal(result)
				}
			} else if a.Display == nil || !a.Display.Warning || !strings.Contains(a.Display.Summary, "system: track error") || a.Tracks[1].Finals != 0 {
				t.Fatal(result)
			}
		}
	})
	t.Run("inconsistent subset", func(t *testing.T) {
		putCatalog(t, n.Directory+"/session.json", `{"state":"stopped"}`)
		for _, total := range []string{"", `"finals":null,`} {
			putCatalog(t, n.Directory+"/transcription/status.json", fmt.Sprintf(`{"meeting_id":%q,"state":"complete","tracks":{"system":{%s"empty_finals":1}}}`, n.ID, total))
			result := run("meetings", "show", n.ID, "--coverage", "--json")
			var report struct {
				Meeting catalogItem `json:"meeting"`
			}
			catalogOK(t, json.Unmarshal([]byte(result), &report))
			if a := report.Meeting.Coverage; a.Problem != "invalid_metadata" || a.CoverageFacts != nil {
				t.Fatal(result)
			}
		}
	})
	t.Run("invalid transcript counters", func(t *testing.T) {
		putCatalog(t, n.Directory+"/session.json", `{"state":"stopped","tracks":{`+both+`}}`)
		for _, fields := range []string{`"finals":-1,"empty_finals":0`, `"finals":1,"empty_finals":-1`, `"finals":1,"empty_finals":2`, `"finals":0,"empty_finals":0,"uncertain_submission_seconds":-1`} {
			putCatalog(t, n.Directory+"/transcription/status.json", fmt.Sprintf(`{"meeting_id":%q,"state":"complete","tracks":{"microphone":{"state":"complete","finals":0,"empty_finals":0},"system":{"state":"complete",%s}}}`, n.ID, fields))
			raw := run("transcript", "--meeting", n.ID, "--json")
			var result struct {
				Display healthDisplay `json:"health_display"`
			}
			catalogOK(t, json.Unmarshal([]byte(raw), &result))
			d := result.Display
			want := "finals=unknown (textless=unknown)"
			if strings.Contains(fields, "uncertain_submission_seconds") {
				want = "uncertain submission duration unknown"
			}
			if !d.Warning || !strings.Contains(d.Summary, "system: invalid") || !strings.Contains(strings.Join(d.Details, "\n"), want) || !strings.Contains(run("transcript", "--meeting", n.ID), want) {
				t.Fatal(raw)
			}
			editor(t, raw, d.Summary, want, true)
		}
	})
	t.Run("lost ledger", func(t *testing.T) {
		track := `{"state":"complete","finals":0,"empty_finals":0}`
		for _, newer := range []bool{false, true} {
			session := "null"
			if newer {
				session = `{"state":"complete","updated_at":"2026-02-01T00:00:00Z","tracks":{"microphone":` + track + `}}`
			}
			putCatalog(t, n.Directory+"/session.json", `{"state":"stopped","tracks":{`+both+`},"transcription":`+session+`}`)
			putCatalog(t, n.Directory+"/transcription/status.json", fmt.Sprintf(`{"meeting_id":%q,"attempt_id":"a","state":"complete","tracks":{"system":%s,"microphone":%s}}`, n.ID, track, track))
			raw := run("transcript", "--meeting", n.ID, "--json")
			var result struct {
				Display       healthDisplay        `json:"health_display"`
				Transcription transcription.Status `json:"transcription"`
			}
			catalogOK(t, json.Unmarshal([]byte(raw), &result))
			d := result.Display
			if !d.Warning || !strings.Contains(d.Summary, "submission telemetry unavailable") || !strings.Contains(run("transcript", "--meeting", n.ID), d.Summary) {
				t.Fatal(raw)
			}
			if newer {
				if result.Transcription.Tracks["system"].Finals != 0 || !strings.Contains(d.Details[1], "finals=unknown (textless=unknown)") {
					t.Fatal(raw)
				}
				continue
			}
			editor(t, raw, d.Summary, "system: complete", true)
		}
	})
	t.Run("abandoned", func(t *testing.T) {
		putCatalog(t, n.Directory+"/session.json", `{"state":"recording","tracks":{`+both+`},"capture":{"state":"recording","warnings":["microphone: no recent audio buffers; PRIVATE"]}}`)
		putCatalog(t, n.Directory+"/capture.lock", "")
		putCatalog(t, n.Directory+"/transcription/writer.lock", "")
		for _, phase := range []string{"streaming", "degraded"} {
			mic, want := `{"state":"streaming"}`, "interrupted"
			if phase == "degraded" {
				mic, want = `{"state":"degraded","error":"failed"}`, phase
			}
			putCatalog(t, n.Directory+"/transcription/status.json", fmt.Sprintf(`{"meeting_id":%q,"state":%q,"tracks":{"microphone":%s,"system":{"state":"streaming","provisional":{"preview":"Still here"}}}}`, n.ID, phase, mic))
			before := catalogTree(t, n.Directory)
			human := run("meetings", "show", n.ID, "--coverage")
			raw := run("transcript", "--meeting", n.ID, "--json")
			if !strings.Contains(human, "Last saved, activity unverified · Capture: recording · transcription: "+phase) ||
				!strings.Contains(raw, "Capture: interrupted · transcription: "+want) || before != catalogTree(t, n.Directory) {
				t.Fatal(human, raw)
			}
			var result struct {
				Display healthDisplay `json:"health_display"`
			}
			catalogOK(t, json.Unmarshal([]byte(raw), &result))
			plain := run("transcript", "--meeting", n.ID)
			const reason = "microphone: no recent buffers"
			if !strings.Contains(human, reason) || !strings.Contains(plain, reason) || strings.Contains(human+plain+raw, "PRIVATE") {
				t.Fatal(human, raw, plain)
			}
			editor(t, raw, result.Display.Summary, reason, true)
		}
	})
}

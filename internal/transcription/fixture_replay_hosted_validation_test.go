package transcription

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFixtureHostedPreflight(t *testing.T) {
	tracks := map[string]fixtureReplayTrack{}
	for _, tr := range pacedFixture() {
		var pcm, timing bytes.Buffer
		for _, row := range tr.rows {
			pcm.Write(row.pcm)
			if err := json.NewEncoder(&timing).Encode(row.row); err != nil {
				t.Fatal(err)
			}
		}
		parsed, err := parseFixtureTrack(pcm.Bytes(), timing.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		tracks[tr.name] = parsed
	}
	report := newFixtureReplayReport(tracks)
	report.ReferenceSHA256 = fixtureDigest([]byte("human reference"))
	report.PhrasesSHA256 = fixtureDigest([]byte("aligned phrases"))
	now := time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC)
	plan := func() fixtureHostedPlan {
		zero, extra := int64(0), int64(100)
		o := fixtureHostedRate{Model: Model, Rate: 17000, SocketExtra: &zero, CheckedOn: now.Format(time.DateOnly),
			Source: "https://example.com/openai-rate", PrivacySource: "https://example.com/openai-privacy", PrivacyChecked: true}
		d := fixtureHostedRate{Model: DeepgramModel, Rate: 10000, SocketExtra: &extra, CheckedOn: now.Format(time.DateOnly),
			Source: "https://example.com/deepgram-rate", PrivacySource: "https://example.com/deepgram-privacy", PrivacyChecked: true, MIPOptOut: true}
		return fixtureHostedPlan{Version: 1, MillisCap: 7590, MicroUSDCap: 2012, Destinations: map[string]fixtureHostedRate{"openai": o, "deepgram": d}}
	}
	r, err := fixtureHostedPreflight(plan(), tracks, report, now)
	if err != nil {
		t.Fatal(err)
	}
	if r.Estimates["openai"].TrackBytes["system"] != 87360 || r.Estimates["deepgram"].TrackBytes["system"] != 84960 ||
		r.Estimates["deepgram"].Sockets != 3 || r.TotalBytes != 364320 || r.TotalMicroUSD != 2012 {
		t.Fatalf("incorrect preflight bounds: %+v", r)
	}
	if r.approve(r.token()) != nil || r.approve("") == nil || r.approve("yes") == nil {
		t.Fatal("approval should require the exact nonempty token")
	}
	for _, tc := range []struct {
		name string
		edit func(*fixtureHostedPlan, *fixtureHostedRate, *fixtureReplayReport)
	}{
		{"aggregate duration", func(p *fixtureHostedPlan, _ *fixtureHostedRate, _ *fixtureReplayReport) { p.MillisCap-- }},
		{"aggregate spend", func(p *fixtureHostedPlan, _ *fixtureHostedRate, _ *fixtureReplayReport) { p.MicroUSDCap-- }},
		{"opt-out", func(_ *fixtureHostedPlan, d *fixtureHostedRate, _ *fixtureReplayReport) { d.MIPOptOut = false }},
		{"pricing date", func(_ *fixtureHostedPlan, d *fixtureHostedRate, _ *fixtureReplayReport) { d.CheckedOn = "2026-01-01" }},
		{"privacy review", func(_ *fixtureHostedPlan, d *fixtureHostedRate, _ *fixtureReplayReport) { d.PrivacyChecked = false }},
		{"absent socket allowance", func(_ *fixtureHostedPlan, d *fixtureHostedRate, _ *fixtureReplayReport) { d.SocketExtra = nil }},
		{"unknown rate", func(_ *fixtureHostedPlan, d *fixtureHostedRate, _ *fixtureReplayReport) { d.Rate = 0 }},
		{"credential in URL", func(_ *fixtureHostedPlan, d *fixtureHostedRate, _ *fixtureReplayReport) { d.Source += "?key=fake" }},
		{"missing alignment", func(_ *fixtureHostedPlan, _ *fixtureHostedRate, r *fixtureReplayReport) { r.PhrasesSHA256 = "" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, ref := plan(), report
			d := p.Destinations["deepgram"]
			tc.edit(&p, &d, &ref)
			p.Destinations["deepgram"] = d
			if _, err := fixtureHostedPreflight(p, tracks, ref, now); err == nil {
				t.Fatal("accepted an unreviewable plan")
			}
		})
	}
	p := plan()
	p.MicroUSDCap++
	changed, err := fixtureHostedPreflight(p, tracks, report, now)
	if err != nil || changed.approve(r.token()) == nil {
		t.Fatalf("a changed cap must invalidate the old approval: %v", err)
	}
	report.PhrasesSHA256 = fixtureDigest([]byte("changed timing"))
	changed, err = fixtureHostedPreflight(plan(), tracks, report, now)
	if err != nil || changed.approve(r.token()) == nil {
		t.Fatalf("changed alignment must invalidate the old approval: %v", err)
	}
}

func TestFixtureHostedWireGuardStopsBeforeSend(t *testing.T) {
	dir := t.TempDir()
	u, err := beginUsage(dir, OpenAIIntent(fixtureID), false, false)
	if err != nil {
		t.Fatal(err)
	}
	e := fixtureHostedEstimate{TrackBytes: map[string]int64{"microphone": 480, "system": 480}}
	u.write = e.guardWrite(u.write)
	mustNotSend := func() error { t.Error("cap violation reached the socket"); return nil }
	if err := u.submit("microphone", 480, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	sendErr := errors.New("synthetic failed socket write")
	if err := u.submit("system", 480, func() error { return sendErr }); !errors.Is(err, sendErr) {
		t.Fatal(err)
	}
	if err := u.submit("microphone", 2, mustNotSend); err == nil || !strings.Contains(err.Error(), "wire limit reached") {
		t.Fatalf("expected runtime cap error, got %v", err)
	}
	if err := u.submit("system", 2, mustNotSend); err == nil {
		t.Fatal("expected fatal cap error to stop the run")
	}
	d, err := readUsage(dir)
	if err != nil || d.Attempts[0].Microphone.Written != 480 || d.Attempts[0].System.Uncertain != 480 {
		t.Fatalf("lost confirmed or uncertain bytes: %+v, %v", d, err)
	}
}

func TestFixtureHostedOpenAIRefusesReopen(t *testing.T) {
	b := fixtureHostedOpenAI{opened: map[string]bool{}}
	// The empty synthetic key makes the first open return before any dial.
	if _, err := b.open(context.Background(), "microphone", nil); err == nil || !strings.Contains(err.Error(), "no saved OpenAI API key") {
		t.Fatalf("unexpected first open: %v", err)
	}
	if _, err := b.open(context.Background(), "microphone", nil); err == nil || !strings.Contains(err.Error(), "does not reopen") {
		t.Fatalf("unexpected second open: %v", err)
	}
}

func TestFixturePhraseReview(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "phrases.json")
	mustWriteReplayFile(t, file, []byte(`{"microphone":[{"text":"Ada 42","end_seconds":0.2}],"system":[{"text":"Grace","end_seconds":0.5}]}`))
	report := fixtureReplayReport{Reference: map[string]string{"microphone": "Ask Ada 42 now.", "system": "Grace is next."}}
	tracks := map[string]fixtureReplayTrack{
		"microphone": {rows: []fixtureReplayRow{{row: row{Start: 0.1, End: 0.2}}}},
		"system":     {rows: []fixtureReplayRow{{row: row{Start: 0.3, End: 0.5}}}},
	}
	if err := loadFixturePhrases(file, tracks, &report); err != nil {
		t.Fatal(err)
	}
	o := newFixturePhraseObserver(report.Phrases)
	o.preview("microphone", "Ada 42", 0.1) // too early
	o.preview("microphone", "Ada 420", 0.3)
	o.preview("microphone", "Ask ADA, 42.", 0.7)
	o.preview("microphone", "Ask ADA 42.", 1.7)
	o.preview("system", "Graceland", 1.0)
	mic := o.results("microphone", "Ask Ada 42, Ada 42 now.")[0]
	sys := o.results("system", "Nobody.")[0]
	if mic.FinalOccurrences != 2 || mic.StoredPreviewDelay == nil || *mic.StoredPreviewDelay < 0.499 || *mic.StoredPreviewDelay > 0.501 ||
		sys.FinalOccurrences != 0 || sys.StoredPreviewDelay != nil {
		t.Fatalf("bad phrase review: %+v; %+v", mic, sys)
	}
	report.Reference["system"] = "Grace and Grace."
	if err := loadFixturePhrases(file, tracks, &report); err == nil {
		t.Fatal("accepted ambiguous phrase in the reference")
	}
}

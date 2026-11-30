package transcription

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/cwebley/trailmix/internal/meeting"
	"github.com/gorilla/websocket"
)

var fixtureReplayPath = flag.String("replay-fixture", "", "explicit standalone two-track fixture directory")
var fixtureReferencePath = flag.String("replay-reference", "", "explicit JSON file with human-checked text per track")

type fixtureReplayReport struct {
	Version         int                              `json:"version"`
	Mode            string                           `json:"mode"`
	Runtime         string                           `json:"runtime"`
	TimelineSeconds float64                          `json:"timeline_seconds"`
	Fixture         map[string]fixtureReplayIdentity `json:"fixture"`
	Reference       map[string]string                `json:"human_reference,omitempty"`
	ReferenceSHA256 string                           `json:"reference_sha256,omitempty"`
	Phrases         map[string][]fixturePhrase       `json:"aligned_phrases,omitempty"`
	PhrasesSHA256   string                           `json:"phrases_sha256,omitempty"`
	Hosted          *fixtureHostedReview             `json:"hosted_preflight,omitempty"`
	Accuracy        string                           `json:"accuracy"`
	ReadablePreview string                           `json:"readable_preview_delay"`
	Runs            []fixtureReplayRun               `json:"runs"`
}

type fixtureReplayRun struct {
	Intent         Intent                        `json:"intent"`
	State          string                        `json:"state"`
	StopToDrain    float64                       `json:"stop_to_drain_seconds"`
	MaxPublishLate float64                       `json:"max_publish_late_seconds"`
	Tracks         map[string]fixtureTrackReport `json:"tracks"`
}

type fixtureTrackReport struct {
	State          string                `json:"state"`
	Text           string                `json:"text"`
	Finals         []Passage             `json:"finals"`
	Incomplete     []Range               `json:"incomplete_ranges"`
	PublishedBytes int64                 `json:"published_pcm_bytes"`
	ConfirmedBytes int64                 `json:"confirmed_pcm_bytes"`
	PaddingBytes   int64                 `json:"confirmed_padding_bytes"`
	Usage          *usageCounters        `json:"local_wire_usage,omitempty"`
	PeakBacklog    int                   `json:"peak_append_backlog_bytes"`
	BacklogAtStop  int                   `json:"append_backlog_at_stop_bytes"`
	BacklogAtEnd   int                   `json:"append_backlog_at_end_bytes"`
	AppendLagP95   *float64              `json:"confirmed_row_append_lag_p95_seconds,omitempty"`
	PhraseChecks   []fixturePhraseResult `json:"phrase_checks,omitempty"`
}

func TestExplicitFixtureReplay(t *testing.T) {
	if *fixtureReplayPath == "" {
		if *fixtureReferencePath != "" || *fixturePhrasesPath != "" || *fixtureHostedPath != "" || *fixtureUploadConfirmation != "" {
			t.Fatal("replay options require an explicit -replay-fixture")
		}
		t.Skip("select a standalone fixture with -replay-fixture")
	}
	input, err := filepath.Abs(*fixtureReplayPath)
	if err == nil {
		input, err = filepath.EvalSymlinks(input)
	}
	if err != nil {
		t.Fatal(err)
	}
	tracks, err := loadReplayFixture(input)
	if err != nil {
		t.Fatal(err)
	}
	report := newFixtureReplayReport(tracks)
	if *fixtureReferencePath != "" {
		data, err := readFixtureJSON(*fixtureReferencePath)
		if err != nil {
			t.Fatal(err)
		}
		if decodeFixtureJSON(data, &report.Reference) != nil || len(report.Reference) != 2 ||
			strings.TrimSpace(report.Reference["microphone"]) == "" || strings.TrimSpace(report.Reference["system"]) == "" {
			t.Fatal("reference must contain nonempty microphone and system transcript strings")
		}
		report.ReferenceSHA256 = fixtureDigest(data)
	}
	if *fixturePhrasesPath != "" {
		if err := loadFixturePhrases(*fixturePhrasesPath, tracks, &report); err != nil {
			t.Fatal(err)
		}
	}
	if *fixtureUploadConfirmation != "" && *fixtureHostedPath == "" {
		t.Fatal("upload confirmation requires -replay-hosted-plan")
	}
	if *fixtureHostedPath != "" {
		data, err := readFixtureJSON(*fixtureHostedPath)
		if err != nil {
			t.Fatal(err)
		}
		var plan fixtureHostedPlan
		if decodeFixtureJSON(data, &plan) != nil {
			t.Fatal("invalid hosted plan JSON")
		}
		review, err := fixtureHostedPreflight(plan, tracks, report, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if *fixtureUploadConfirmation == "" {
			reviewJSON, _ := json.MarshalIndent(review, "", "  ")
			t.Logf("Hosted preflight only. No credentials read or audio sent.\nFixture: %s\n%s\nApproval token (only use after approving both uploads): %s", input, reviewJSON, review.token())
			return
		}
		if err := review.approve(*fixtureUploadConfirmation); err != nil {
			t.Fatal(err)
		}
		report.Hosted = &review
		report.Mode = "paced_hosted"
		report.Accuracy = "exact checks for annotated phrases only; review full per-track text against the human reference"
		report.ReadablePreview = "first matching stored item preview after the annotated capture end; null means no match was observed"
	}
	parent, err := filepath.EvalSymlinks(os.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := outsideRecording(parent); err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(input, parent)
	if err != nil || (rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))) {
		t.Fatal("temporary output parent must be outside the selected fixture")
	}
	out, err := os.MkdirTemp(parent, "trailmix-fixture-replay-")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("owner-only %s artifacts: %s", report.Mode, out)
	if err := compareReplayFixture(t, out, tracks, &report); err != nil {
		t.Fatal(err)
	}
}

func newFixtureReplayReport(tracks map[string]fixtureReplayTrack) fixtureReplayReport {
	r := fixtureReplayReport{Version: 1, Mode: "paced_loopback", Runtime: runtime.Version() + " " + runtime.GOOS + "/" + runtime.GOARCH,
		Fixture: map[string]fixtureReplayIdentity{}, Accuracy: "unscored: the local peers return scripted text",
		ReadablePreview: "unscored: no speech recognition or time-aligned hypotheses"}
	for name, tr := range tracks {
		r.Fixture[name] = tr.info
		r.TimelineSeconds = max(r.TimelineSeconds, tr.info.End)
	}
	return r
}

func compareReplayFixture(t *testing.T, dir string, tracks map[string]fixtureReplayTrack, report *fixtureReplayReport) error {
	t.Helper()
	var runsErr error
	var keys map[string]string
	if report.Hosted != nil {
		var err error
		keys, err = fixtureHostedKeys()
		if err != nil {
			return errors.Join(err, meeting.WriteJSON(filepath.Join(dir, "comparison.json"), report))
		}
	}
	for _, pin := range []Intent{OpenAIIntent(meeting.NewID()), DeepgramIntent(meeting.NewID())} {
		var hosted *fixtureHostedRun
		if report.Hosted != nil {
			hosted = &fixtureHostedRun{keys[pin.Backend], report.Hosted.Estimates[pin.Backend], report.Phrases}
		}
		run, err := runFixtureReplay(t, filepath.Join(dir, pin.Backend), tracks, pin, hosted)
		if err != nil {
			run.State = "failed"
			runsErr = errors.Join(runsErr, fmt.Errorf("%s did not complete: %w", pin.Backend, err))
		}
		report.Runs = append(report.Runs, run)
		if hosted != nil && err != nil {
			break // Do not start another paid submission after a failed run.
		}
	}
	return errors.Join(runsErr, meeting.WriteJSON(filepath.Join(dir, "comparison.json"), report))
}

func prepareFixtureReplay(dir string, pin Intent) (*store, error) {
	if err := os.Mkdir(dir, 0700); err != nil {
		return nil, err
	}
	format := recordingFormat{pin.MeetingID, RecordingFormatVersion, true}
	for name, value := range map[string]any{
		"meeting.json": map[string]string{"id": pin.MeetingID}, RecordingMarkerFile: format, IntentFile: pin,
		"session.json": struct {
			recordingFormat
			Directory string    `json:"directory"`
			State     string    `json:"state"`
			StartedAt time.Time `json:"started_at"`
		}{format, dir, "recording", time.Now().UTC()},
	} {
		if err := meeting.WriteJSON(filepath.Join(dir, name), value); err != nil {
			return nil, err
		}
	}
	admitted, guard, err := admitIntent(dir, false, meeting.WriteJSON)
	if err != nil {
		return nil, err
	}
	s, err := openStore(dir, admitted, guard)
	if err != nil {
		_ = guard.Close()
	}
	return s, err
}

type fixturePublishRow struct {
	track string
	fixtureReplayRow
	available time.Time
}

type fixtureQueue struct{ pcm, timing *os.File }

func createFixtureQueues(dir string) (map[string]fixtureQueue, error) {
	queues := map[string]fixtureQueue{}
	for _, name := range fixtureTracks {
		open := func(ext string) (*os.File, error) {
			return os.OpenFile(filepath.Join(dir, name+".stream."+ext), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		}
		pcm, err := open("pcm")
		if err != nil {
			return nil, errors.Join(err, closeFixtureQueues(queues))
		}
		timing, err := open("jsonl")
		if err != nil {
			return nil, errors.Join(err, pcm.Close(), closeFixtureQueues(queues))
		}
		queues[name] = fixtureQueue{pcm, timing}
	}
	return queues, nil
}

func closeFixtureQueues(queues map[string]fixtureQueue) error {
	var err error
	for _, q := range queues {
		err = errors.Join(err, q.pcm.Close(), q.timing.Close())
	}
	return err
}

type fixtureConfirmation struct {
	at      time.Time
	written int64 // cumulative, includes OpenAI padding
}

type fixtureHostedRun struct {
	key      string
	estimate fixtureHostedEstimate
	phrases  map[string][]fixturePhrase
}

func runFixtureReplay(t *testing.T, dir string, tracks map[string]fixtureReplayTrack, pin Intent, hosted *fixtureHostedRun) (fixtureReplayRun, error) {
	t.Helper()
	result := fixtureReplayRun{Intent: pin, Tracks: map[string]fixtureTrackReport{}}
	s, err := prepareFixtureReplay(dir, pin)
	if err != nil {
		return result, err
	}
	queues, err := createFixtureQueues(dir)
	if err != nil {
		_ = s.usage.finish()
		_ = s.guard.Close()
		return result, err
	}
	var timeline []fixturePublishRow
	for _, name := range fixtureTracks {
		for _, row := range tracks[name].rows {
			timeline = append(timeline, fixturePublishRow{track: name, fixtureReplayRow: row})
		}
	}
	sort.SliceStable(timeline, func(i, j int) bool { return timeline[i].due < timeline[j].due })

	confirmed := map[string][]fixtureConfirmation{}
	var last usageAttempt
	write := s.usage.write
	if hosted != nil {
		write = hosted.estimate.guardWrite(write)
	}
	s.usage.write = func(path string, value any) error {
		if err := write(path, value); err != nil {
			return err
		}
		a := value.(usageData).Attempts[0]
		for _, name := range fixtureTracks {
			n := a.track(name).Written
			if n > last.track(name).Written {
				confirmed[name] = append(confirmed[name], fixtureConfirmation{time.Now(), n})
			}
		}
		last = a
		return nil
	}
	wireTurns := map[string][]fixtureWireTurn{}
	var backend turnBackend
	var dgURL string
	var verifyPeer func() error
	if pin.Backend == "openai" {
		for _, name := range fixtureTracks {
			wireTurns[name] = fixtureWireTurns(name, tracks[name])
		}
	}
	var dgKey string
	if hosted != nil {
		if pin.Backend == "openai" {
			backend = &fixtureHostedOpenAI{opened: map[string]bool{}, wire: openAIBackend{url: endpoint, key: hosted.key, model: pin.Model}}
		} else {
			dgURL, dgKey = deepgramEndpoint, hosted.key
		}
	} else if pin.Backend == "openai" {
		peerDone := make(chan error, len(fixtureTracks))
		url := testServerRoute(t, 0, func(path string, c *websocket.Conn) {
			turns, ok := wireTurns[strings.TrimPrefix(path, "/")]
			if !ok {
				peerDone <- errors.New("unexpected OpenAI track")
				return
			}
			peerDone <- serveFixtureOpenAI(c, turns)
		})
		backend = fixtureOpenAIBackend{url, pin.Model}
		verifyPeer = func() error {
			var err error
			timer := time.NewTimer(time.Second)
			defer timer.Stop()
			for range fixtureTracks {
				select {
				case peerErr := <-peerDone:
					err = errors.Join(err, peerErr)
				case <-timer.C:
					return errors.Join(err, errors.New("missing OpenAI loopback peer confirmation"))
				}
			}
			return err
		}
	} else {
		dgURL, verifyPeer = fixtureDeepgramPeer(t, tracks)
		dgKey = "fixture-replay"
	}
	origin := time.Now()
	var observer *fixturePhraseObserver
	if hosted != nil {
		observer = newFixturePhraseObserver(hosted.phrases)
		s.observePreview = func(track, text string, at time.Time) { observer.preview(track, text, at.Sub(origin).Seconds()) }
	}
	runner := runConfigured(dir, s, backend, false, dgURL, dgKey)
	runner.CaptureClock(time.Since(origin).Seconds())
	var publishErr error
	for i := range timeline {
		r := &timeline[i]
		time.Sleep(time.Until(origin.Add(r.due)))
		q := queues[r.track]
		if _, publishErr = q.pcm.Write(tracks[r.track].pcm[r.Offset : r.Offset+int64(r.Bytes)]); publishErr != nil {
			break
		}
		available := time.Now()
		if _, publishErr = q.timing.Write(r.line); publishErr != nil {
			break
		}
		r.available = available
		result.MaxPublishLate = max(result.MaxPublishLate, available.Sub(origin).Seconds()-r.due.Seconds())
	}
	closeErr := closeFixtureQueues(queues)
	stop := time.Now()
	finishErr := runner.Finish()
	finished := time.Now()
	var peerErr error
	if verifyPeer != nil {
		peerErr = verifyPeer()
	}
	passages, status, readErr := Read(dir)
	ledger, usageErr := readUsage(s.dir)
	result.State = status.State
	result.StopToDrain = status.FinalizationSeconds
	for _, name := range fixtureTracks {
		tr := status.Tracks[name]
		r := fixtureBacklog(name, timeline, confirmed[name], wireTurns[name], origin, stop, finished)
		r.State = tr.State
		r.Incomplete = tr.Pending
		if usageErr == nil && len(ledger.Attempts) == 1 {
			r.Usage = ledger.Attempts[0].track(name)
		}
		var texts []string
		for _, p := range passages {
			if p.Track == name {
				r.Finals = append(r.Finals, p)
				if p.Text != "" {
					texts = append(texts, p.Text)
				}
			}
		}
		r.Text = strings.Join(texts, " ")
		if observer != nil {
			r.PhraseChecks = observer.results(name, r.Text)
		}
		result.Tracks[name] = r
		if r.Usage == nil || r.Usage.Written != r.ConfirmedBytes+r.PaddingBytes || r.Usage.Uncertain != 0 ||
			r.PublishedBytes != int64(tracks[name].info.PCMBytes) || r.BacklogAtEnd != 0 {
			usageErr = errors.Join(usageErr, fmt.Errorf("%s: fixture or submission did not fully reconcile", name))
		}
	}
	if status.State != "complete" {
		readErr = errors.Join(readErr, errors.New("transcription did not reach complete status"))
	}
	return result, errors.Join(publishErr, closeErr, finishErr, peerErr, readErr, usageErr)
}

type fixtureOpenAIBackend struct{ url, model string }

func (b fixtureOpenAIBackend) open(ctx context.Context, track string, results turnResults) (turnSession, error) {
	return (openAIBackend{url: b.url + "/" + track, key: "test-key", model: b.model}).open(ctx, track, results)
}

// Convert cumulative confirmed wire bytes back to capture bytes by removing
// expected short-turn padding. The loopback peer independently verifies bytes.
func fixtureBacklog(name string, timeline []fixturePublishRow, confirmed []fixtureConfirmation, turns []fixtureWireTurn, origin, stop, end time.Time) fixtureTrackReport {
	var wireBase, removed int64
	var i int
	for j := range confirmed {
		n := confirmed[j].written
		for i < len(turns) && n >= wireBase+turns[i].Bytes+int64(turns[i].padding) {
			removed += int64(turns[i].padding)
			wireBase += turns[i].Bytes + int64(turns[i].padding)
			i++
		}
		confirmed[j].written -= removed
		if i < len(turns) {
			confirmed[j].written -= max(0, n-wireBase-turns[i].Bytes)
		}
	}
	result := fixtureTrackReport{PaddingBytes: removed}
	if len(confirmed) != 0 {
		result.ConfirmedBytes = confirmed[len(confirmed)-1].written
	}
	var rows []replayRowTiming
	var lags []time.Duration
	i = 0
	for _, r := range timeline {
		if r.track != name || r.available.IsZero() {
			continue
		}
		result.PublishedBytes += int64(r.Bytes)
		for i < len(confirmed) && confirmed[i].written < r.Offset+int64(r.Bytes) {
			i++
		}
		settled := end.Sub(origin) + 1 // unconfirmed rows stay pending at report end
		available := r.available.Sub(origin)
		if i < len(confirmed) {
			settled = confirmed[i].at.Sub(origin)
			lags = append(lags, settled-available)
		}
		rows = append(rows, replayRowTiming{r.Bytes, available, settled})
	}
	result.PeakBacklog, result.BacklogAtStop = replayBacklog(rows, stop.Sub(origin))
	_, result.BacklogAtEnd = replayBacklog(rows, end.Sub(origin))
	if len(lags) != 0 {
		p95 := replayP95(lags).Seconds()
		result.AppendLagP95 = &p95
	}
	return result
}

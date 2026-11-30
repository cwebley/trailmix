package transcription

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/cwebley/trailmix/internal/auth"
)

var fixtureHostedPath = flag.String("replay-hosted-plan", "", "reviewed hosted pricing, privacy and budget JSON; without confirmation this is preflight only")
var fixtureUploadConfirmation = flag.String("replay-confirm-upload", "", "explicitly approve both uploads using the token printed by hosted preflight")

const fixtureHostedPolicy = "trailmix-dual-live-v1"

type fixtureHostedRate struct {
	Model          string `json:"model"`
	Source         string `json:"source"`
	CheckedOn      string `json:"checked_on"`
	Rate           int64  `json:"microusd_per_submitted_minute"`
	SocketExtra    *int64 `json:"extra_microusd_per_socket"`
	PrivacySource  string `json:"privacy_source"`
	PrivacyChecked bool   `json:"privacy_and_region_reviewed"`
	MIPOptOut      bool   `json:"mip_opt_out,omitempty"`
}

type fixtureHostedPlan struct {
	Version      int                          `json:"version"`
	Destinations map[string]fixtureHostedRate `json:"destinations"`
	MillisCap    int64                        `json:"max_submitted_milliseconds"`
	MicroUSDCap  int64                        `json:"max_estimated_microusd"`
}

type fixtureHostedEstimate struct {
	TrackBytes map[string]int64 `json:"max_wire_bytes_by_track"`
	Sockets    int64            `json:"planned_max_sockets"`
	MicroUSD   int64            `json:"estimated_microusd_upper_bound"`
}

type fixtureHostedReview struct {
	Policy          string                           `json:"policy"`
	Plan            fixtureHostedPlan                `json:"plan"`
	Estimates       map[string]fixtureHostedEstimate `json:"estimates"`
	TotalBytes      int64                            `json:"max_planned_wire_bytes"`
	TotalMicroUSD   int64                            `json:"total_estimated_microusd_upper_bound"`
	Fixture         map[string]fixtureReplayIdentity `json:"fixture"`
	ReferenceSHA256 string                           `json:"reference_sha256"`
	PhrasesSHA256   string                           `json:"phrases_sha256"`
}

func readFixtureJSON(path string) ([]byte, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(abs))
	if err != nil {
		return nil, err
	}
	if err := outsideRecording(parent); err != nil {
		return nil, err
	}
	return readFixtureFile(filepath.Join(parent, filepath.Base(abs)), 64<<10)
}

func decodeFixtureJSON(data []byte, dest any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(dest); err != nil {
		return err
	}
	if _, err := d.Token(); err != io.EOF {
		return errors.New("unexpected trailing JSON")
	}
	return nil
}

func fixtureSourceURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.RawQuery == "" && !u.ForceQuery && !strings.Contains(s, "#")
}

func fixtureHostedPreflight(plan fixtureHostedPlan, tracks map[string]fixtureReplayTrack, report fixtureReplayReport, now time.Time) (fixtureHostedReview, error) {
	if plan.Version != 1 || len(plan.Destinations) != 2 || plan.MillisCap <= 0 || plan.MillisCap > 400000 ||
		plan.MicroUSDCap <= 0 || plan.MicroUSDCap > 1_000_000_000 {
		return fixtureHostedReview{}, errors.New("expected a v1 plan naming exactly both destinations with bounded positive aggregate limits")
	}
	if report.ReferenceSHA256 == "" || report.PhrasesSHA256 == "" {
		return fixtureHostedReview{}, errors.New("hosted replay requires human-checked per-track text and aligned phrases")
	}
	r := fixtureHostedReview{Policy: fixtureHostedPolicy, Plan: plan, Estimates: map[string]fixtureHostedEstimate{},
		Fixture: report.Fixture, ReferenceSHA256: report.ReferenceSHA256, PhrasesSHA256: report.PhrasesSHA256}
	for _, pin := range []Intent{OpenAIIntent(""), DeepgramIntent("")} {
		rate := plan.Destinations[pin.Backend]
		date, err := time.Parse(time.DateOnly, rate.CheckedOn)
		if rate.Model != pin.Model || err != nil || date.After(now.UTC()) || now.Sub(date) >= 31*24*time.Hour ||
			rate.Rate <= 0 || rate.Rate > 1_000_000_000 || rate.SocketExtra == nil || *rate.SocketExtra < 0 || *rate.SocketExtra > 1_000_000_000 ||
			!fixtureSourceURL(rate.Source) || !fixtureSourceURL(rate.PrivacySource) || !rate.PrivacyChecked || rate.MIPOptOut != (pin.Backend == "deepgram") {
			return fixtureHostedReview{}, fmt.Errorf("%s: need applicable model rates checked in the last 30 days, explicit socket allowance, privacy/region review and the matching opt-out policy", pin.Backend)
		}
		estimate := fixtureHostedEstimate{TrackBytes: map[string]int64{}, Sockets: 2}
		var wire int64
		for _, name := range fixtureTracks {
			tr := tracks[name]
			n := int64(len(tr.pcm))
			if pin.Backend == "openai" {
				for _, w := range fixtureWireTurns(name, tr) {
					n += int64(w.padding)
				}
			} else {
				for _, row := range tr.rows {
					if row.Discontinuity {
						estimate.Sockets++
					}
				}
			}
			estimate.TrackBytes[name] = n
			wire += n
		}
		const bytesPerMinute = 60 * pcmBytesPerSecond
		estimate.MicroUSD = (wire*rate.Rate+bytesPerMinute-1)/bytesPerMinute + estimate.Sockets*(*rate.SocketExtra)
		r.TotalBytes += wire
		r.TotalMicroUSD += estimate.MicroUSD
		r.Estimates[pin.Backend] = estimate
	}
	if r.TotalBytes > plan.MillisCap*(pcmBytesPerSecond/1000) || r.TotalMicroUSD > plan.MicroUSDCap {
		return r, fmt.Errorf("plan exceeds limits: %d planned wire bytes and %d estimated microUSD including padding and socket allowances", r.TotalBytes, r.TotalMicroUSD)
	}
	return r, nil
}

func (r fixtureHostedReview) token() string {
	data, _ := json.Marshal(r)
	return fixtureDigest(data)
}

func (r fixtureHostedReview) approve(token string) error {
	if token == "" || token != r.token() {
		return errors.New("upload confirmation must match the reviewed plan, fixture and reference hashes")
	}
	return nil
}

// Each validated track ceiling is part of one aggregate plan. Check both the
// new reservation and already confirmed bytes before the real ledger update.
// The ledger runs this check under its mutex before any corresponding send.
func (e fixtureHostedEstimate) permit(attempt usageAttempt) error {
	for _, name := range fixtureTracks {
		u := attempt.track(name)
		cap := e.TrackBytes[name]
		if cap <= 0 || u.Written > cap || u.Uncertain > cap-u.Written {
			return errors.New("hosted replay wire limit reached; no further audio for this track")
		}
	}
	return nil
}

func (e fixtureHostedEstimate) guardWrite(write func(string, any) error) func(string, any) error {
	return func(path string, value any) error {
		if err := e.permit(value.(usageData).Attempts[0]); err != nil {
			return err
		}
		return write(path, value)
	}
}

// Disable OpenAI renewal/replay with a one-open allowance for each track. Once
// used, even a failed dial does not restore the allowance.
type fixtureHostedOpenAI struct {
	mu     sync.Mutex
	opened map[string]bool
	wire   openAIBackend
}

func (b *fixtureHostedOpenAI) open(ctx context.Context, track string, results turnResults) (turnSession, error) {
	b.mu.Lock()
	if b.opened[track] {
		b.mu.Unlock()
		return nil, errors.New("OpenAI hosted replay does not reopen a track")
	}
	b.opened[track] = true
	b.mu.Unlock()
	return b.wire.open(ctx, track, results)
}

func fixtureHostedKeys() (map[string]string, error) {
	openAI, err := auth.APIKey()
	if err != nil || openAI == "" {
		return nil, errors.New("saved OpenAI credential is unavailable; use trailmix auth")
	}
	deepgram, err := auth.DeepgramAPIKey()
	if err != nil || deepgram == "" {
		return nil, errors.New("saved Deepgram credential is unavailable; use trailmix auth deepgram")
	}
	return map[string]string{"openai": openAI, "deepgram": deepgram}, nil
}

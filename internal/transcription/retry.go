package transcription

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/cwebley/trailmix/internal/meeting"
)

const recoveredFile = "recovered.json"

type RetryKeys struct {
	OpenAI, Deepgram func() (string, error)
}

type replayEndpoints struct{ openAI, deepgram string }

// Retry retranscribes the complete saved recording using its pinned backend.
// The recorder holds the global and native capture guards; Retry owns the writer lock.
func Retry(ctx context.Context, dir string, keys RetryKeys, prepare func(context.Context) error) (Status, error) {
	return retry(ctx, dir, keys, prepare, meeting.WriteJSON, replayEndpoints{openAI: endpoint, deepgram: deepgramEndpoint})
}

func retry(ctx context.Context, dir string, keys RetryKeys, prepare func(context.Context) error, write func(string, any) error, urls replayEndpoints) (Status, error) {
	pin, guard, err := admitIntent(dir, true, write)
	if err != nil {
		return Status{}, err
	}
	defer guard.Close()
	r := &Runner{dir: dir, replay: true, captureDone: make(chan struct{})}
	close(r.captureDone)
	track, err := configureReplay(r, pin, keys, urls)
	if err != nil {
		return Status{}, err
	}
	if err := prepare(ctx); err != nil {
		return Status{}, err
	}
	if err := ctx.Err(); err != nil {
		return Status{}, err
	}
	return retryRecording(ctx, r, pin, guard, track)
}

// Each backend only supplies a track worker. It reads the prepared PCM and
// writes timestamped passages to the staged store. Publication is shared.
func configureReplay(r *Runner, pin Intent, keys RetryKeys, urls replayEndpoints) (func(string) error, error) {
	switch pin.Backend {
	case "openai":
		key, err := replayKey(keys.OpenAI, "no saved OpenAI API key; run trailmix auth before retrying")
		if err != nil {
			return nil, err
		}
		r.backend = openAIBackend{url: urls.openAI, key: key, model: pin.Model}
		return r.track, nil
	case "deepgram":
		key, err := replayKey(keys.Deepgram, "no saved Deepgram API key; run trailmix auth deepgram before retrying")
		if err != nil {
			return nil, err
		}
		r.deepgramURL, r.deepgramKey = urls.deepgram, key
		return r.trackDeepgram, nil
	default:
		return nil, fmt.Errorf("retry is not supported for backend %q", pin.Backend)
	}
}

func replayKey(lookup func() (string, error), missing string) (string, error) {
	if lookup == nil {
		return "", errors.New(missing)
	}
	key, err := lookup()
	if key == "" && err == nil {
		err = errors.New(missing)
	}
	return key, err
}

// CitationAnchor locates a superseded passage without keeping its text.
type CitationAnchor struct {
	Track string  `json:"track"`
	Start float64 `json:"start_seconds"`
}

type recoveredTranscript struct {
	Version  int                       `json:"version"`
	Status   Status                    `json:"status"`
	Passages []Passage                 `json:"passages"`
	Anchors  map[string]CitationAnchor `json:"citation_anchors,omitempty"`
}

func readRecovered(root string) (recoveredTranscript, error) {
	var result recoveredTranscript
	data, err := os.ReadFile(filepath.Join(root, recoveredFile))
	if err != nil {
		return result, err
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return result, fmt.Errorf("read recovered transcript: %w", err)
	}
	if result.Version != 1 || !meeting.ValidID(result.Status.MeetingID) || result.Status.Backend == "" || result.Status.Model == "" {
		return result, errors.New("invalid recovered transcript metadata")
	}
	// Attempts that fail or are canceled still count toward submitted audio,
	// but cannot replace the published coverage or its finalization state.
	u, err := readUsage(root)
	if err != nil || u.MeetingID != result.Status.MeetingID || u.Backend != result.Status.Backend || u.Model != result.Status.Model {
		result.Status.UsageUnavailable = true
	} else {
		applySavedUsage(u, &result.Status)
	}
	return result, nil
}

// ReadWithCitationAnchors returns a single published transcript snapshot.
func ReadWithCitationAnchors(dir string) ([]Passage, Status, map[string]CitationAnchor, error) {
	passages, state, anchors, _, err := ReadPublished(dir)
	return passages, state, anchors, err
}

// ReadPublished also reports whether the same snapshot came from recovered.json.
func ReadPublished(dir string) ([]Passage, Status, map[string]CitationAnchor, bool, error) {
	root := filepath.Join(dir, "transcription")
	recovered, err := readRecovered(root)
	if !errors.Is(err, os.ErrNotExist) {
		return recovered.Passages, recovered.Status, recovered.Anchors, true, err
	}
	state, err := readStatus(root)
	var passages []Passage
	if err == nil {
		passages, err = legacyPassages(root)
	}
	// The first replacement may publish and remove the original files while
	// an editor refresh was reading them. Prefer the atomic snapshot if so.
	if replacement, replacementErr := readRecovered(root); !errors.Is(replacementErr, os.ErrNotExist) {
		return replacement.Passages, replacement.Status, replacement.Anchors, true, replacementErr
	}
	return passages, state, nil, false, err
}

func retryRecording(ctx context.Context, r *Runner, pin Intent, guard *os.File, track func(string) error) (Status, error) {
	root := filepath.Join(r.dir, "transcription")
	previous, err := readRecovered(root)
	if errors.Is(err, os.ErrNotExist) {
		previous.Passages, err = legacyPassages(root)
	} else if err == nil && (previous.Status.MeetingID != pin.MeetingID || previous.Status.Backend != pin.Backend || previous.Status.Model != pin.Model) {
		return Status{}, errors.New("recovered transcript does not match the recording pin")
	}
	if err != nil {
		return Status{}, err
	}
	if previous.Anchors == nil {
		previous.Anchors = make(map[string]CitationAnchor)
	}
	previousText := make(map[string]bool, 2)
	for _, p := range previous.Passages {
		if p.MeetingID != pin.MeetingID || p.ID == "" || p.Start < 0 || p.End < p.Start || (p.Track != "microphone" && p.Track != "system") {
			return Status{}, errors.New("invalid existing passage")
		}
		if strings.TrimSpace(p.Text) != "" {
			previousText[p.Track] = true
			previous.Anchors[p.ID] = CitationAnchor{Track: p.Track, Start: p.Start}
		}
	}

	s, err := openStoreMode(r.dir, pin, guard, true)
	if err != nil {
		return Status{}, err
	}
	replayCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	r.ctx, r.store = replayCtx, s
	started := time.Now()
	results := make(chan error, 2)
	for _, name := range []string{"microphone", "system"} {
		go func() {
			if err := track(name); err != nil {
				results <- fmt.Errorf("%s: %w", name, err)
			} else {
				results <- nil
			}
		}()
	}
	var replayErr error
	for range 2 {
		if err := <-results; err != nil {
			replayErr = errors.Join(replayErr, err)
			cancel()
		}
	}
	if err := errors.Join(replayErr, ctx.Err(), s.usage.finish()); err != nil {
		return Status{}, fmt.Errorf("retry did not replace the transcript: %w", err)
	}

	s.finalizedIn(time.Since(started).Seconds())
	state := s.snapshot()
	if state.State != "complete" {
		return Status{}, errors.New("retry left incomplete ranges; existing transcript was kept")
	}
	passages := make([]Passage, 0, len(s.finals))
	for _, p := range s.finals {
		p.ID = "retry-" + state.AttemptID + "-" + p.ID
		passages = append(passages, p)
		if strings.TrimSpace(p.Text) != "" {
			delete(previousText, p.Track)
		}
	}
	// A textless final covers audio, but must not wipe out an entire track's text.
	for _, name := range []string{"microphone", "system"} {
		if previousText[name] {
			return Status{}, fmt.Errorf("retry returned no text for %s; existing transcript was kept", name)
		}
	}
	sortPassages(passages)
	if err := ctx.Err(); err != nil {
		return Status{}, err
	}
	replacement := recoveredTranscript{Version: 1, Status: state, Passages: passages, Anchors: previous.Anchors}
	if err := atomicJSON(filepath.Join(root, recoveredFile), replacement); err != nil {
		return Status{}, fmt.Errorf("publish recovered transcript: %w", err)
	}
	// The replacement contains all citation anchors. No old text is needed.
	entries, err := os.ReadDir(root)
	removed := false
	for _, entry := range entries {
		if !entry.IsDir() && (strings.HasSuffix(entry.Name(), ".passage.json") || strings.HasSuffix(entry.Name(), ".turn.json")) {
			err = errors.Join(err, os.Remove(filepath.Join(root, entry.Name())))
			removed = true
		}
	}
	if removed {
		err = errors.Join(err, meeting.SyncDir(root))
	}
	if err != nil {
		return state, fmt.Errorf("recovered transcript published but could not remove old passage files: %w", err)
	}
	return state, nil
}

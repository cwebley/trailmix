package transcription

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cwebley/trailmix/internal/meeting"
)

const fixtureID = "0123456789abcdef0123456789abcdef"
const otherID = "fedcba9876543210fedcba9876543210"

const sessionFields = `"meeting_id":"` + fixtureID + `","state":"stopped","live":false,"directory":"/old/path/recording","started_at":"2025-04-15T15:42:03Z","elapsed_seconds":9`
const legacySession = `{` + sessionFields + `}`
const v2Fields = `"recording_format_version":2,"transcription_pin_required":true`
const v2Session = `{` + v2Fields + `,` + sessionFields + `}`
const v2Marker = `{` + v2Fields + `,"meeting_id":"` + fixtureID + `"}`
const fixturePin = `{"version":1,"meeting_id":"` + fixtureID + `","backend":"openai","model":"gpt-live-transcribe","segmentation_version":1}`
const legacyMetadata = `{"id":"` + fixtureID + `","segmentation_version":1}`
const transcriptMetadataFile = "transcription/meeting.json"

func writeIntentFixture(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		path := filepath.Join(dir, name)
		if body == "" {
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func readIntentFixture(t *testing.T, dir, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestRetryRejectsAmbiguousIntentBeforePrerequisitesOrPreparation(t *testing.T) {
	for _, tc := range []struct {
		name  string
		files map[string]string
	}{
		{"missing session", map[string]string{"session.json": ""}},
		{"missing identity", map[string]string{"meeting.json": ""}},
		{"partial session", map[string]string{"session.json": `{"meeting_id":"` + fixtureID + `"}`}},
		{"wrong session identity", map[string]string{"session.json": strings.Replace(legacySession, fixtureID, otherID, 1)}},
		{"null session", map[string]string{"session.json": `null`}},
		{"wrong transcription identity", map[string]string{transcriptMetadataFile: strings.Replace(legacyMetadata, fixtureID, otherID, 1)}},
		{"null transcription identity", map[string]string{transcriptMetadataFile: `null`}},
		{"unsupported legacy segmentation", map[string]string{transcriptMetadataFile: strings.Replace(legacyMetadata, `:1`, `:9`, 1)}},
		{"claim in legacy transcription metadata", map[string]string{transcriptMetadataFile: `{"backend":"other",` + legacyMetadata[1:]}},
		{"malformed marker", map[string]string{RecordingMarkerFile: `{`}},
		{"null marker", map[string]string{RecordingMarkerFile: `null`}},
		{"marker before session", map[string]string{RecordingMarkerFile: v2Marker, "session.json": ""}},
		{"marker paired with old session", map[string]string{RecordingMarkerFile: v2Marker}},
		{"v2 session without marker or pin", map[string]string{"session.json": v2Session}},
		{"v2 session without marker", map[string]string{"session.json": v2Session, IntentFile: fixturePin}},
		{"v2 session with corrupt marker", map[string]string{"session.json": v2Session, RecordingMarkerFile: `null`, IntentFile: fixturePin}},
		{"null format claim", map[string]string{"session.json": `{"recording_format_version":null,` + legacySession[1:]}},
		{"false pin-required claim", map[string]string{"session.json": `{"transcription_pin_required":false,` + legacySession[1:]}},
		{"unsupported recording format", map[string]string{"session.json": strings.Replace(v2Session, `:2`, `:9`, 1), RecordingMarkerFile: v2Marker}},
		{"case alias", map[string]string{"session.json": `{"RECORDING_FORMAT_VERSION":2,` + legacySession[1:]}},
		{"duplicate format claim", map[string]string{"session.json": `{"recording_format_version":2,` + v2Session[1:]}},
		{"v2 session and marker without pin", map[string]string{"session.json": v2Session, RecordingMarkerFile: v2Marker}},
		{"wrong marker identity", map[string]string{"session.json": v2Session, RecordingMarkerFile: strings.Replace(v2Marker, fixtureID, otherID, 1), IntentFile: fixturePin}},
		{"torn pin", map[string]string{IntentFile: `{"version":`}},
		{"null pin", map[string]string{IntentFile: `null`}},
		{"wrong pin identity", map[string]string{IntentFile: strings.Replace(fixturePin, fixtureID, otherID, 1)}},
		{"unsupported backend", map[string]string{"session.json": v2Session, RecordingMarkerFile: v2Marker, IntentFile: strings.Replace(fixturePin, `"openai"`, `"whisper"`, 1)}},
		{"unsupported model", map[string]string{IntentFile: strings.Replace(fixturePin, `"gpt-live-transcribe"`, `"other"`, 1)}},
		{"unsupported pin version", map[string]string{IntentFile: strings.Replace(fixturePin, `"version":1`, `"version":2`, 1)}},
		{"unsupported pinned segmentation", map[string]string{IntentFile: strings.Replace(fixturePin, `"segmentation_version":1`, `"segmentation_version":2`, 1)}},
		{"duplicate backend", map[string]string{IntentFile: `{"backend":"whisper",` + fixturePin[1:]}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeIntentFixture(t, dir, map[string]string{"session.json": legacySession, "meeting.json": `{"id":"` + fixtureID + `"}`})
			writeIntentFixture(t, dir, tc.files)
			_, err := Retry(context.Background(), dir, RetryKeys{OpenAI: func() (string, error) {
				t.Fatal("read credentials for rejected intent")
				return "", nil
			}}, func(context.Context) error {
				t.Fatal("prepared audio for rejected intent")
				return nil
			})
			if err == nil || !strings.Contains(err.Error(), "cannot resolve recording transcription intent") {
				t.Fatalf("unexpected rejection: %v", err)
			}
			if _, err := os.Stat(filepath.Join(dir, "transcription", "writer.lock")); !os.IsNotExist(err) {
				t.Fatalf("rejected initial inspection touched writer lock: %v", err)
			}
			for name, body := range tc.files {
				if body != "" && string(readIntentFixture(t, dir, name)) != body {
					t.Fatalf("rejection rewrote %s", name)
				}
			}
		})
	}
}

func TestRetryPinsVerifiedLegacyBeforeReadingKey(t *testing.T) {
	for _, source := range []string{"capture only", "legacy transcript", "transcription-owned identity"} {
		t.Run(source, func(t *testing.T) {
			dir := t.TempDir()
			files := map[string]string{"session.json": legacySession, "meeting.json": `{"id":"` + fixtureID + `"}`}
			if source != "capture only" {
				files[transcriptMetadataFile] = legacyMetadata
			}
			if source == "transcription-owned identity" {
				delete(files, "meeting.json")
			}
			writeIntentFixture(t, dir, files)
			// Retry does not read today's settings, even if a future provider
			// setting is unknown to this binary.
			settingsDir := t.TempDir()
			t.Setenv("XDG_CONFIG_HOME", settingsDir)
			writeIntentFixture(t, settingsDir, map[string]string{"trailmix/settings.json": `{"transcription":{"provider":"whisper"}}`})
			prepared := false
			stop := errors.New("stop synthetic preparation")
			_, err := Retry(context.Background(), dir, RetryKeys{OpenAI: func() (string, error) {
				var pin Intent
				if err := json.Unmarshal(readIntentFixture(t, dir, IntentFile), &pin); err != nil || pin != OpenAIIntent(fixtureID) {
					t.Fatalf("pin before key lookup: %+v, %v", pin, err)
				}
				return "fake-key", nil
			}}, func(context.Context) error {
				prepared = true
				if g, err := lockWriter(dir); err == nil {
					g.Close()
					t.Fatal("writer lock released during preparation")
				}
				return stop
			})
			if !errors.Is(err, stop) || !prepared {
				t.Fatalf("verified retry did not reach preparation: %v", err)
			}
			for name, contents := range files {
				if !bytes.Equal(readIntentFixture(t, dir, name), []byte(contents)) {
					t.Fatalf("legacy retry rewrote %s", name)
				}
			}
			if g, err := lockWriter(dir); err != nil {
				t.Fatalf("failed preparation leaked writer lock: %v", err)
			} else {
				g.Close()
			}
		})
	}
}

func TestLegacyPinWriteFailureStopsBeforePrerequisitesAndCanRetry(t *testing.T) {
	for _, renamed := range []bool{false, true} {
		t.Run(map[bool]string{false: "before rename", true: "visible rename"}[renamed], func(t *testing.T) {
			dir := t.TempDir()
			writeIntentFixture(t, dir, map[string]string{"session.json": legacySession, "meeting.json": `{"id":"` + fixtureID + `"}`})
			failure := errors.New("injected pin persistence failure")
			_, err := retry(context.Background(), dir, RetryKeys{OpenAI: func() (string, error) {
				t.Fatal("read credentials after failed persistence")
				return "", nil
			}}, func(context.Context) error {
				t.Fatal("prepared audio after failed persistence")
				return nil
			}, func(path string, value any) error {
				if renamed {
					if err := meeting.WriteJSON(path, value); err != nil {
						t.Fatal(err)
					}
				}
				return failure
			}, replayEndpoints{})
			if !errors.Is(err, failure) {
				t.Fatalf("expected persistence failure, got %v", err)
			}
			pin, guard, err := admitIntent(dir, true, meeting.WriteJSON)
			if err != nil {
				t.Fatal(err)
			}
			defer guard.Close()
			if pin != OpenAIIntent(fixtureID) {
				t.Fatalf("unexpected pin after restart: %+v", pin)
			}
		})
	}
}

func TestLiveStartRequiresPersistedV2IntentBeforeKeyLookup(t *testing.T) {
	dir := t.TempDir()
	writeIntentFixture(t, dir, map[string]string{"session.json": legacySession, "meeting.json": `{"id":"` + fixtureID + `"}`})
	noKey := func() (string, error) { t.Fatal("read credentials without v2 and pin"); return "", nil }
	if _, err := Start(dir, noKey); err == nil {
		t.Fatal("live start accepted legacy session")
	}
	writeIntentFixture(t, dir, map[string]string{"session.json": v2Session, RecordingMarkerFile: v2Marker})
	if _, err := Start(dir, noKey); err == nil {
		t.Fatal("live start accepted missing pin")
	}
	writeIntentFixture(t, dir, map[string]string{IntentFile: fixturePin})
	missing := errors.New("synthetic unavailable key")
	if _, err := Start(dir, func() (string, error) { return "", missing }); !errors.Is(err, missing) {
		t.Fatalf("valid live intent did not reach prerequisites: %v", err)
	}
}

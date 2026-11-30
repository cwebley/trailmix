package recorder

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/cwebley/trailmix/internal/meeting"
	"github.com/cwebley/trailmix/internal/transcription"
)

func TestRecordingIntentStartupBoundaries(t *testing.T) {
	files := []string{transcription.RecordingMarkerFile, "session.json", transcription.IntentFile}
	for _, tc := range []struct {
		name       string
		fail       string
		written    bool
		transcribe bool
	}{
		{name: "marker write fails", fail: files[0], transcribe: true},
		{name: "initial session write fails", fail: files[1], transcribe: true},
		{name: "pin write fails", fail: files[2], transcribe: true},
		{name: "pin write reports failure after rename", fail: files[2], written: true, transcribe: true},
		{name: "capture only still pins intent"},
		{name: "capture-only pin failure is visible", fail: files[2]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := testPaths(t)
			p.transcribe = tc.transcribe
			t.Setenv("TRAILMIX_TEST_HELPER", "origin-started") // One-shot synthetic capture.
			dir := filepath.Join(p.home, "recording")
			failure := errors.New("injected startup persistence error")
			var attempted []string
			err := serveWithRecordingWriter(p, dir, "", func(path string, value any) error {
				name := filepath.Base(path)
				attempted = append(attempted, name)
				if _, err := os.Stat(filepath.Join(dir, "capture.log")); !os.IsNotExist(err) {
					t.Fatalf("entered capture before persisting %s: %v", name, err)
				}
				if name == tc.fail && !tc.written {
					return failure
				}
				if err := meeting.WriteJSON(path, value); err != nil {
					return err
				}
				if name == tc.fail {
					return failure
				}
				return nil
			})
			if tc.fail == files[0] || tc.fail == files[1] {
				if !errors.Is(err, failure) || !slices.Equal(attempted, files[:slices.Index(files, tc.fail)+1]) {
					t.Fatalf("startup advanced past the discriminator failure: %v, %v", attempted, err)
				}
				assertTitleAbsent(t, filepath.Join(dir, "capture.log"))
			} else {
				if err != nil || !slices.Equal(attempted, files) {
					t.Fatalf("capture after pin attempt: %v, %v", attempted, err)
				}
				_ = readTitleTest(t, filepath.Join(dir, "capture.json"))
				state, err := lastStatus(p)
				if err != nil || state.State != "stopped" || state.RecordingFormatVersion != 2 || !state.TranscriptionPinRequired {
					t.Fatalf("status lost format on rewrite: %+v, %v", state, err)
				}
				if tc.fail != "" {
					if state.Transcription == nil || !strings.Contains(state.Transcription.Tracks["microphone"].Error, failure.Error()) {
						t.Fatalf("pin write failure is not visible: %+v", state.Transcription)
					}
				} else if state.Transcription != nil {
					t.Fatal("capture-only recording started transcription")
				}
			}
			// No live runner may start in any of these cases, including a pin
			// write reported failed after a valid file became visible.
			assertTitleAbsent(t, filepath.Join(dir, "transcription", "writer.lock"))
			if tc.fail != "" && !tc.written {
				_, err := transcription.Retry(context.Background(), dir, transcription.RetryKeys{OpenAI: func() (string, error) {
					t.Fatal("retry read credentials after interrupted startup")
					return "", nil
				}}, func(context.Context) error {
					t.Fatal("retry prepared audio after interrupted startup")
					return nil
				})
				if err == nil {
					t.Fatal("retry accepted incomplete intent")
				}
				assertTitleAbsent(t, filepath.Join(dir, transcription.IntentFile))
				return
			}
			var pin transcription.Intent
			if err := json.Unmarshal(readTitleTest(t, filepath.Join(dir, transcription.IntentFile)), &pin); err != nil {
				t.Fatal(err)
			}
			id, err := meeting.Read(dir)
			if err != nil || id == "" || pin != transcription.OpenAIIntent(id) {
				t.Fatalf("unexpected pin: %+v, identity %q (%v)", pin, id, err)
			}
			missing := errors.New("synthetic missing key")
			_, err = transcription.Retry(context.Background(), dir, transcription.RetryKeys{OpenAI: func() (string, error) { return "", missing }}, func(context.Context) error {
				t.Fatal("retry prepared audio without credentials")
				return nil
			})
			if !errors.Is(err, missing) {
				t.Fatalf("retry could not read the pin after restart: %v", err)
			}
		})
	}
}

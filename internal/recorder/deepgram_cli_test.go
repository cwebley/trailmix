package recorder

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cwebley/trailmix/internal/meeting"
	"github.com/cwebley/trailmix/internal/transcription"
)

func TestRecordBackendRequiresTranscription(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--backend", "deepgram"}, "--backend requires --transcribe"},
		{[]string{"--transcribe=false", "--backend=openai"}, "--backend requires --transcribe"},
		{[]string{"--transcribe", "--backend="}, "--backend must be openai or deepgram"},
		{[]string{"--transcribe", "--backend=unexpected"}, "--backend must be openai or deepgram"},
	} {
		for _, name := range []string{"record", "_record"} {
			if err := recordCommand(paths{}, append([]string{name}, tc.args...)); err == nil || err.Error() != tc.want {
				t.Errorf("%s %v: got %v, want %q", name, tc.args, err, tc.want)
			}
		}
	}
}

func TestDetachedDeepgramSelectionDoesNotFallBack(t *testing.T) {
	p := testPaths(t)
	executable := filepath.Join(p.home, "trailmix")
	build := exec.Command("go", "build", "-o", executable, "./cmd/trailmix")
	build.Dir = filepath.Join("..", "..")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build test CLI: %v\n%s", err, output)
	}
	// The fake helper runs without a microphone and creates no PCM queues.
	// It also checks what the real detached launcher gives the capture process.
	helper := filepath.Join(p.home, "capture-wrapper")
	if err := os.WriteFile(helper, []byte(`#!/bin/sh
if [ "${DEEPGRAM_API_KEY+x}" = x ]; then
  echo 'capture helper inherited a Deepgram credential' >&2
  exit 1
fi
if [ "$1" = record ] && [ ! -s "$3/transcription-pin.json" ]; then
  echo 'capture started without a transcription pin' >&2
  exit 1
fi
exec "$TRAILMIX_TEST_UNWRAPPED_HELPER" "$@"
`), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TRAILMIX_HOME", p.home)
	t.Setenv("TRAILMIX_CAPTURE_HELPER", helper)
	t.Setenv("TRAILMIX_TEST_UNWRAPPED_HELPER", p.helper)
	t.Setenv("TRAILMIX_TEST_HELPER", "normal")
	t.Setenv("DEEPGRAM_API_KEY", "ignored-shell-secret")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:9")
	t.Setenv("NO_PROXY", "")
	t.Cleanup(func() { _, _ = request(p.socket, "stop") })

	credentialDir := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "trailmix")
	openAIPath := filepath.Join(credentialDir, "credentials.json")
	if err := os.WriteFile(openAIPath, []byte(`{"openai_api_key":"openai-test-secret"}`), 0600); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) (string, error) {
		t.Helper()
		output, err := exec.Command(executable, args...).CombinedOutput()
		text := string(output)
		for _, secret := range []string{"openai-test-secret", "deepgram-test-secret", "ignored-shell-secret"} {
			if strings.Contains(text, secret) {
				t.Fatalf("%s printed a credential", args[0])
			}
		}
		return text, err
	}
	start := func(args ...string) status {
		t.Helper()
		if output, err := run(append([]string{"record", "--transcribe"}, args...)...); err != nil {
			t.Fatalf("detached Deepgram start: %v\n%s", err, output)
		}
		s := awaitStatus(t, p, func(s status) bool { return s.State == "recording" })
		if s.Transcription == nil || s.Transcription.Backend != deepgramBackend || s.Transcription.Model != transcription.DeepgramModel {
			t.Fatalf("Deepgram selection did not reach the detached recorder: %+v", s.Transcription)
		}
		var pin transcription.Intent
		if err := json.Unmarshal(readTitleTest(t, filepath.Join(s.Directory, transcription.IntentFile)), &pin); err != nil || pin != transcription.DeepgramIntent(s.MeetingID) {
			t.Fatalf("wrong Deepgram pin: %+v, %v", pin, err)
		}
		return s
	}
	stop := func() {
		t.Helper()
		if _, err := request(p.socket, "stop"); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if guard, err := lock(p); err == nil {
				guard.Close()
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("detached recorder did not release its lock")
	}

	if output, err := run("config", "set", "transcription.backend", "deepgram"); err == nil || !strings.Contains(output, "trailmix auth deepgram") {
		t.Fatalf("configured an unauthenticated default: %v\n%s", err, output)
	}
	withoutKey := start("--backend", "deepgram")
	if withoutKey.Transcription.State != "degraded" || !strings.Contains(withoutKey.Transcription.Tracks["microphone"].Error, "trailmix auth deepgram") {
		t.Fatalf("missing Deepgram key did not degrade capture without fallback: %+v", withoutKey.Transcription)
	}
	if output, err := run("record", "--transcribe", "--backend", "openai"); err == nil || !strings.Contains(output, "recording is active") {
		t.Fatalf("backend selection claimed to switch an active recording: %v\n%s", err, output)
	}
	stop()

	if err := os.WriteFile(openAIPath, []byte(`{"openai_api_key":"openai-test-secret`), 0600); err != nil {
		t.Fatal(err)
	}
	deepgramPath := filepath.Join(credentialDir, "deepgram-credentials.json")
	if err := os.WriteFile(deepgramPath, []byte(`{"deepgram_api_key":"deepgram-test-secret"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if output, err := run("auth", "deepgram", "status"); err != nil || !strings.Contains(output, `"configured": true`) {
		t.Fatalf("Deepgram auth dispatch: %v\n%s", err, output)
	}
	if output, err := run("config", "set", "transcription.backend", "deepgram"); err != nil {
		t.Fatalf("did not set an authenticated default: %v\n%s", err, output)
	}
	withKey := start()
	if withKey.Transcription.State == "degraded" || withKey.Transcription.AttemptID == "" {
		t.Fatalf("saved Deepgram key did not start the runner: %+v", withKey.Transcription)
	}
	stop()
	if err := os.WriteFile(filepath.Join(withKey.Directory, "capture.lock"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if output, err := run("retry", "--output", withKey.Directory); err == nil || !strings.Contains(output, "Retry will retranscribe both saved audio tracks") || !strings.Contains(output, "prepared_stream") || !strings.Contains(output, "PCM queue unavailable") {
		t.Fatalf("retry did not select Deepgram and prepare the recording before finding the missing test audio: %v\n%s", err, output)
	}
}

func TestDeepgramPinWriteFailureStillCaptures(t *testing.T) {
	p := testPaths(t)
	p.transcribe, p.backend = true, deepgramBackend
	t.Setenv("TRAILMIX_TEST_HELPER", "origin-started")
	dir := filepath.Join(p.home, "recording")
	pinWriteErr := errors.New("synthetic pin write failure")
	if err := serveWithRecordingWriter(p, dir, "", func(path string, value any) error {
		if filepath.Base(path) == transcription.IntentFile {
			pin, ok := value.(transcription.Intent)
			if !ok || pin != transcription.DeepgramIntent(pin.MeetingID) {
				t.Fatalf("wrong Deepgram intent before capture: %+v", value)
			}
			return pinWriteErr
		}
		return meeting.WriteJSON(path, value)
	}); err != nil {
		t.Fatal(err)
	}
	s, err := lastStatus(p)
	if err != nil || s.State != "stopped" || s.Transcription == nil || s.Transcription.Model != transcription.DeepgramModel || !strings.Contains(s.Transcription.Tracks["system"].Error, pinWriteErr.Error()) {
		t.Fatalf("pin error did not preserve capture and identify Deepgram: %+v, %v", s, err)
	}
	assertTitleAbsent(t, filepath.Join(dir, "transcription", "writer.lock"))
}

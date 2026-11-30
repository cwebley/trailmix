package transcription

import (
	"context"
	"encoding/binary"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cwebley/trailmix/internal/meeting"
	"github.com/gorilla/websocket"
)

func pinDeepgramFixture(t *testing.T, dir string) {
	t.Helper()
	writeIntentFixture(t, dir, map[string]string{
		"session.json": v2Session, "meeting.json": `{"id":"` + fixtureID + `"}`,
		RecordingMarkerFile: v2Marker,
	})
	if err := meeting.WriteJSON(filepath.Join(dir, IntentFile), DeepgramIntent(fixtureID)); err != nil {
		t.Fatal(err)
	}
}

func TestDeepgramPinDoesNotAdmitOpenAIOrRetry(t *testing.T) {
	dir := t.TempDir()
	pinDeepgramFixture(t, dir)
	key := func() (string, error) {
		t.Fatal("looked up a key on a rejected path")
		return "", nil
	}
	if _, err := Start(dir, key); err == nil || !strings.Contains(err.Error(), "not pinned to OpenAI") {
		t.Fatalf("OpenAI failed to reject Deepgram pin: %v", err)
	}
	if _, err := Retry(context.Background(), dir, key, func(context.Context) error {
		t.Fatal("retry prepared a Deepgram recording")
		return nil
	}); err == nil || !strings.Contains(err.Error(), "retry is not supported") {
		t.Fatalf("retry failed to reject Deepgram pin: %v", err)
	}
}

func TestDeepgramLiveRunnerKeepsUnmentionedAudioPending(t *testing.T) {
	dir := t.TempDir()
	pinDeepgramFixture(t, dir)
	mic := queue(t, dir, "microphone")
	mic.chunk(t, 1, .1, true, false)
	mic.chunk(t, 3, .1, true, true)
	queue(t, dir, "system").chunk(t, 2, .1, false, false)

	var peers sync.WaitGroup
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		peers.Add(1)
		defer peers.Done()
		if req.Header.Get("Authorization") != "Token synthetic-key" || req.URL.Path != "/v1/listen" || req.URL.Query().Get("mip_opt_out") != "true" {
			t.Error("unexpected Deepgram credentials, endpoint, or opt-out setting")
			http.Error(w, "bad test handshake", http.StatusBadRequest)
			return
		}
		conn, err := (&websocket.Upgrader{}).Upgrade(w, req, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
		_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		var pcm []byte
		for {
			kind, payload, err := conn.ReadMessage()
			if err != nil {
				t.Error(err)
				return
			}
			if kind == websocket.BinaryMessage {
				pcm = append(pcm, payload...)
				continue
			}
			if !strings.Contains(string(payload), `"CloseStream"`) || len(pcm) != 4800 {
				t.Errorf("wrong control or audio size: %q, %d bytes", payload, len(pcm))
				return
			}
			duration, transcript := .06, "synthetic final"
			if binary.LittleEndian.Uint16(pcm) == 0 {
				duration, transcript = .1, ""
			}
			result := fmt.Sprintf(`{"type":"Results","channel_index":[0,1],"start":0,"duration":%g,"is_final":true,"channel":{"alternatives":[{"transcript":%q}]}}`, duration, transcript)
			if err := conn.WriteMessage(websocket.TextMessage, []byte(result)); err != nil {
				t.Error(err)
				return
			}
			if err := conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"Metadata","duration":0.1}`)); err != nil {
				t.Error(err)
				return
			}
			if err := conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second)); err != nil {
				t.Error(err)
			}
			return
		}
	}))
	t.Cleanup(func() { server.Close(); peers.Wait() })
	url := "ws" + strings.TrimPrefix(server.URL, "http") + "/v1/listen"
	runner, err := startDeepgramAt(dir, func() (string, error) { return "synthetic-key", nil }, url)
	if err != nil {
		t.Fatal(err)
	}
	key := func() (string, error) {
		t.Fatal("looked up a Deepgram key when another run was not permitted")
		return "", nil
	}
	t.Cleanup(func() { _ = runner.Finish() })
	if next, err := startDeepgramAt(dir, key, url); err == nil {
		_ = next.Finish()
		t.Fatal("a concurrent Deepgram writer was admitted")
	}
	if err := runner.Finish(); err != nil {
		t.Fatal(err)
	}
	if next, err := startDeepgramAt(dir, key, url); err == nil {
		_ = next.Finish()
		t.Fatal("an existing Deepgram recording was admitted for new submission")
	}
	passages, state, err := Read(dir)
	if err != nil || len(passages) != 3 || state.Model != DeepgramModel || state.State != "degraded" || state.UsageUnavailable || !state.CostEstimateUnavailable {
		t.Fatalf("Deepgram output: %v, %+v, %v", passages, state, err)
	}
	for i, want := range []struct {
		track         string
		offset, bytes int64
		start, end    float64
		text          string
	}{
		{"microphone", 0, 2880, 1, 1.06, "synthetic final"},
		{"system", 0, 4800, 2, 2.1, ""},
		{"microphone", 4800, 2880, 3, 3.06, "synthetic final"},
	} {
		p := passages[i]
		if p.Track != want.track || p.Offset != want.offset || p.Bytes != want.bytes || p.Start != want.start || p.End != want.end || p.Text != want.text || p.Model != DeepgramModel {
			t.Fatalf("passage %d has wrong ownership: %+v", i, p)
		}
	}
	m, s := state.Tracks["microphone"], state.Tracks["system"]
	if len(m.Pending) != 2 || m.Pending[0].Offset != 2880 || m.Pending[0].Bytes != 1920 || m.Pending[1].Offset != 7680 || m.Pending[1].Bytes != 1920 ||
		m.SubmittedSeconds != .2 || m.UncertainSubmissionSeconds != 0 || m.Finals != 2 ||
		len(s.Pending) != 0 || s.SubmittedSeconds != .1 || s.UncertainSubmissionSeconds != 0 || s.EmptyFinals != 1 {
		t.Fatalf("bad Deepgram coverage or ledger: %+v", state.Tracks)
	}
}

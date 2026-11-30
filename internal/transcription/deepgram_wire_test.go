package transcription

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

const deepgramWireKey = "test-secret-deepgram"

func deepgramWirePeer(t *testing.T, serve func(*websocket.Conn) error) string {
	t.Helper()
	finished := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(finished)
		if r.URL.Path != "/v1/listen" || r.Header.Get("Authorization") != "Token "+deepgramWireKey {
			t.Error("unexpected Deepgram listen path or auth header")
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		want := url.Values{
			"model": {"nova-3"}, "language": {"en"}, "encoding": {"linear16"},
			"sample_rate": {"24000"}, "channels": {"1"}, "interim_results": {"true"}, "mip_opt_out": {"true"},
		}
		if !reflect.DeepEqual(r.URL.Query(), want) {
			t.Error("unexpected Deepgram query")
		}
		c, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer c.Close()
		_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
		_ = c.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if err := serve(c); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(func() {
		srv.Close()
		select {
		case <-finished:
		case <-time.After(5 * time.Second):
			t.Error("Deepgram WebSocket test peer did not finish")
		}
	})
	return "ws" + strings.TrimPrefix(srv.URL, "http")
}

func openDeepgramWireTest(t *testing.T, ctx context.Context, endpoint string, cb func(deepgramResult) error) *deepgramSession {
	t.Helper()
	s, err := openDeepgram(ctx, endpoint, deepgramWireKey, cb)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.close)
	return s
}

func expectDeepgramWireFrame(c *websocket.Conn, kind int, want []byte) error {
	gotKind, got, err := c.ReadMessage()
	if err != nil {
		return err
	}
	if gotKind != kind || !bytes.Equal(got, want) {
		return fmt.Errorf("unexpected frame: kind %d, payload %q; want kind %d, payload %q", gotKind, got, kind, want)
	}
	return nil
}

func deepgramWireText(c *websocket.Conn, message string) error {
	return c.WriteMessage(websocket.TextMessage, []byte(message))
}

func deepgramWireClose(c *websocket.Conn, code int, reason string) error {
	return c.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(code, reason), time.Now().Add(time.Second))
}

func TestDeepgramWireStreamsAndDrains(t *testing.T) {
	first := []byte{1, 2, 3, 4}
	second := []byte{5, 6}
	endpoint := deepgramWirePeer(t, func(c *websocket.Conn) error {
		if err := expectDeepgramWireFrame(c, websocket.BinaryMessage, first); err != nil {
			return err
		}
		if err := deepgramWireText(c, `{"type":"Results","start":0,"duration":0.00008,"channel_index":[0,1],"speech_final":true,"from_finalize":true,"channel":{"alternatives":[{"transcript":"preview"}]}}`); err != nil {
			return err
		}
		if err := expectDeepgramWireFrame(c, websocket.TextMessage, []byte(`{"type":"KeepAlive"}`)); err != nil {
			return err
		}
		if err := expectDeepgramWireFrame(c, websocket.BinaryMessage, second); err != nil {
			return err
		}
		if err := expectDeepgramWireFrame(c, websocket.TextMessage, []byte(`{"type":"CloseStream"}`)); err != nil {
			return err
		}
		for _, msg := range []string{
			`{"type":"Results","start":0,"duration":0.00008,"channel_index":[0,1],"is_final":true,"channel":{"alternatives":[{"transcript":""}]}}`,
			`{"type":"Results","start":0.00008,"duration":0.00004,"channel_index":[0,1],"is_final":true,"channel":{"alternatives":[{}]}}`,
			`{"type":"Metadata","duration":0.000125}`,
		} {
			if err := deepgramWireText(c, msg); err != nil {
				return err
			}
		}
		return deepgramWireClose(c, websocket.CloseNormalClosure, "")
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	results := make(chan deepgramResult, 4)
	s := openDeepgramWireTest(t, ctx, endpoint, func(r deepgramResult) error { results <- r; return nil })
	if err := s.keepAlive(); err != nil {
		t.Fatal(err)
	}
	if err := s.append(first[:1]); err == nil {
		t.Fatal("accepted a partial PCM16 sample")
	}
	if err := s.append(first); err != nil {
		t.Fatal(err)
	}
	select {
	case r := <-results:
		want := deepgramResult{Duration: 0.00008, Text: "preview", HasText: true}
		if r != want {
			t.Fatalf("live result = %+v, want %+v", r, want)
		}
	case <-ctx.Done():
		t.Fatal("no live interim result")
	}
	if err := s.keepAlive(); err != nil { // throttled after audio
		t.Fatal(err)
	}
	s.lastSend = time.Now().Add(-deepgramKeepInterval)
	if err := s.keepAlive(); err != nil { // due after an idle interval
		t.Fatal(err)
	}
	if err := s.keepAlive(); err != nil { // throttled after KeepAlive
		t.Fatal(err)
	}
	if err := s.append(second); err != nil {
		t.Fatal(err)
	}
	if err := s.drain(ctx); err != nil {
		t.Fatal(err)
	}
	if got := len(results); got != 2 {
		t.Fatalf("drain delivered %d results, want two explicit finals", got)
	}
	if r, want := <-results, (deepgramResult{Duration: 0.00008, Final: true, HasText: true}); r != want {
		t.Fatalf("empty transcript = %+v, want %+v", r, want)
	}
	if r, want := <-results, (deepgramResult{Start: 0.00008, Duration: 0.00004, Final: true}); r != want {
		t.Fatalf("missing transcript = %+v, want %+v", r, want)
	}
}

func TestDeepgramWireDrainTerminalRules(t *testing.T) {
	const metadata = `{"type":"Metadata","duration":0.01}`
	for _, tc := range []struct {
		name, event string
		code        int // zero is transport EOF
		wantError   string
	}{
		{"metadata only creates no finals", metadata, websocket.CloseNormalClosure, ""},
		{"close without metadata", "", websocket.CloseNormalClosure, "without trailing Metadata"},
		{"metadata without close frame", metadata, 0, "stream closed"},
		{"provider error", `{"type":"Error","message":"` + deepgramWireKey + `"}`, 0, "reported a stream error"},
		{"abnormal close", metadata, websocket.ClosePolicyViolation, "WebSocket code 1008"},
		{"invalid mono channel", `{"type":"Results","channel_index":[null,1],"start":0,"duration":1}`, 0, "invalid Deepgram result"},
		{"missing start", `{"type":"Results","channel_index":[0,1],"duration":1}`, 0, "invalid Deepgram result"},
		{"negative duration", `{"type":"Results","channel_index":[0,1],"start":0,"duration":-1}`, 0, "invalid Deepgram result"},
		{"overflowing end", `{"type":"Results","channel_index":[0,1],"start":1e308,"duration":1e308}`, 0, "invalid Deepgram result"},
		{"malformed event", `{"type":"` + deepgramWireKey, 0, "invalid Deepgram event"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			endpoint := deepgramWirePeer(t, func(c *websocket.Conn) error {
				if err := expectDeepgramWireFrame(c, websocket.TextMessage, []byte(`{"type":"CloseStream"}`)); err != nil {
					return err
				}
				if tc.event != "" {
					if err := deepgramWireText(c, tc.event); err != nil {
						return err
					}
				}
				if tc.code != 0 {
					return deepgramWireClose(c, tc.code, deepgramWireKey)
				}
				return nil
			})
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			var results []deepgramResult
			s := openDeepgramWireTest(t, ctx, endpoint, func(r deepgramResult) error { results = append(results, r); return nil })
			err := s.drain(ctx)
			s.close()
			if tc.wantError == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.wantError) || strings.Contains(err.Error(), deepgramWireKey) {
				t.Fatalf("drain error = %v, want %q without credentials", err, tc.wantError)
			}
			if len(results) != 0 {
				t.Fatalf("delivered results without valid explicit Results: %+v", results)
			}
		})
	}
}

func TestDeepgramWireMetadataAloneDoesNotEndDrain(t *testing.T) {
	endpoint := deepgramWirePeer(t, func(c *websocket.Conn) error {
		if err := expectDeepgramWireFrame(c, websocket.TextMessage, []byte(`{"type":"CloseStream"}`)); err != nil {
			return err
		}
		if err := deepgramWireText(c, `{"type":"Metadata"}`); err != nil {
			return err
		}
		_, _, err := c.ReadMessage()
		if err == nil {
			return errors.New("expected the client to disconnect on drain timeout")
		}
		return nil
	})
	s := openDeepgramWireTest(t, context.Background(), endpoint, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	if err := s.drain(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("drain error = %v, want deadline exceeded", err)
	}
}

func TestDeepgramWireEarlyExit(t *testing.T) {
	endpoint := deepgramWirePeer(t, func(c *websocket.Conn) error {
		return deepgramWireClose(c, websocket.CloseNormalClosure, "")
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s := openDeepgramWireTest(t, ctx, endpoint, nil)
	select {
	case <-s.done:
	case <-ctx.Done():
		t.Fatal("reader did not report early close")
	}
	if err := s.health(); err == nil || !strings.Contains(err.Error(), "before CloseStream") {
		t.Fatalf("health after early peer close = %v", err)
	}
}

func TestDeepgramWireParentCancellation(t *testing.T) {
	endpoint := deepgramWirePeer(t, func(c *websocket.Conn) error {
		_, _, err := c.ReadMessage()
		if err == nil {
			return errors.New("expected the client to disconnect on parent cancellation")
		}
		return nil
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := openDeepgramWireTest(t, ctx, endpoint, nil)
	cancel()
	select {
	case <-s.done:
	case <-time.After(2 * time.Second):
		t.Fatal("reader did not stop after parent cancellation")
	}
	if err := s.health(); !errors.Is(err, context.Canceled) {
		t.Fatalf("health after cancel = %v, want context.Canceled", err)
	}
}

func TestDeepgramWireCloseWaitsForInFlightCallbackAfterCancel(t *testing.T) {
	callbackStarted := make(chan struct{})
	releaseCallback := make(chan struct{})
	release := sync.OnceFunc(func() { close(releaseCallback) })
	defer release()
	endpoint := deepgramWirePeer(t, func(c *websocket.Conn) error {
		return deepgramWireText(c, `{"type":"Results","channel_index":[0,1],"start":0,"duration":1}`)
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := openDeepgramWireTest(t, ctx, endpoint, func(deepgramResult) error {
		close(callbackStarted)
		<-releaseCallback
		return nil
	})
	select {
	case <-callbackStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("callback did not start")
	}
	cancel()
	closed := make(chan struct{})
	go func() {
		s.close()
		close(closed)
	}()
	select {
	case <-closed:
		t.Fatal("close returned while the callback was still running")
	case <-time.After(20 * time.Millisecond):
	}
	release()
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("close did not return after the callback finished")
	}
}

func TestDeepgramWireCallbackError(t *testing.T) {
	endpoint := deepgramWirePeer(t, func(c *websocket.Conn) error {
		return deepgramWireText(c, `{"type":"Results","channel_index":[0,1],"start":0,"duration":1}`)
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	callbackErr := errors.New("synthetic result handler error")
	s := openDeepgramWireTest(t, ctx, endpoint, func(deepgramResult) error { return callbackErr })
	select {
	case <-s.done:
	case <-ctx.Done():
		t.Fatal("reader did not stop after callback error")
	}
	if err := s.health(); !errors.Is(err, callbackErr) {
		t.Fatalf("health after callback error = %v, want %v", err, callbackErr)
	}
}

func TestDeepgramWireEndpointAdmissionAndHandshakeRedaction(t *testing.T) {
	for _, endpoint := range []string{
		"ws://api.deepgram.com", "wss://api.deepgram.com:443/v1/listen", "wss://127.0.0.1", "ws://localhost",
		"ws://127.0.0.1?" + deepgramWireKey, "ws://" + deepgramWireKey + "@127.0.0.1", "ws://127.0.0.1#" + deepgramWireKey,
	} {
		if _, err := openDeepgram(context.Background(), endpoint, deepgramWireKey, nil); err == nil || err.Error() != "invalid Deepgram endpoint" {
			t.Fatalf("expected redacted endpoint error, got %v", err)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, deepgramWireKey, http.StatusUnauthorized)
	}))
	defer srv.Close()
	endpoint := "ws" + strings.TrimPrefix(srv.URL, "http")
	if _, err := openDeepgram(context.Background(), endpoint, deepgramWireKey, nil); err == nil || err.Error() != "Deepgram handshake failed: HTTP 401" {
		t.Fatalf("expected redacted handshake error, got %v", err)
	}
}

package transcription

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

const (
	deepgramEndpoint = "wss://api.deepgram.com/v1/listen"
	DeepgramModel    = "nova-3"

	deepgramWriteTimeout = 3 * time.Second
	deepgramKeepInterval = 5 * time.Second
)

// deepgramResult times are in seconds from the start of this provider stream.
// HasText distinguishes an explicit empty transcript from a missing transcript.
type deepgramResult struct {
	Start, Duration float64
	Final           bool
	Text            string
	HasText         bool
}

// The caller serializes writes. The reader delivers callbacks in wire order;
// callbacks must return before close can finish.
type deepgramSession struct {
	conn     *websocket.Conn
	ctx      context.Context
	done     chan struct{}
	lastSend time.Time // writer only
	draining atomic.Bool
	readErr  error // published by closing done
}

func openDeepgram(ctx context.Context, endpoint, key string, onResult func(deepgramResult) error) (*deepgramSession, error) {
	u, err := url.Parse(endpoint)
	// Production always passes the fixed WSS URL. Only private callers in
	// tests can inject a literal loopback endpoint.
	if err != nil || (endpoint != deepgramEndpoint && (u.Scheme != "ws" || !net.ParseIP(u.Hostname()).IsLoopback() ||
		u.User != nil || u.Opaque != "" || u.RawQuery != "" || u.ForceQuery || strings.Contains(endpoint, "#"))) {
		return nil, errors.New("invalid Deepgram endpoint")
	}
	if key == "" {
		return nil, errors.New("no saved Deepgram API key; run trailmix auth deepgram")
	}
	u.Path, u.RawPath = "/v1/listen", ""
	u.RawQuery = url.Values{
		"model": {DeepgramModel}, "language": {"en"}, "encoding": {"linear16"},
		"sample_rate": {"24000"}, "channels": {"1"}, "interim_results": {"true"}, "mip_opt_out": {"true"},
	}.Encode()
	dial := websocket.Dialer{HandshakeTimeout: 5 * time.Second}
	if endpoint == deepgramEndpoint {
		dial.Proxy = http.ProxyFromEnvironment
	}
	conn, resp, err := dial.DialContext(ctx, u.String(), http.Header{"Authorization": {"Token " + key}})
	if err != nil {
		if resp != nil {
			_ = resp.Body.Close()
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if resp != nil {
			return nil, fmt.Errorf("Deepgram handshake failed: HTTP %d", resp.StatusCode)
		}
		return nil, errors.New("Deepgram handshake failed")
	}
	if err := ctx.Err(); err != nil {
		_ = conn.Close()
		return nil, err
	}
	conn.SetReadLimit(2 << 20)
	s := &deepgramSession{conn: conn, ctx: ctx, done: make(chan struct{}), lastSend: time.Now()}
	stopCancel := context.AfterFunc(ctx, func() { _ = conn.Close() })
	go func() {
		defer close(s.done)
		defer stopCancel()
		defer conn.Close()
		s.readErr = s.receive(key, onResult)
	}()
	return s, nil
}

func (s *deepgramSession) health() error {
	if err := s.ctx.Err(); err != nil {
		return err
	}
	select {
	case <-s.done:
		if s.readErr != nil {
			return s.readErr
		}
		return errors.New("Deepgram stream is closed")
	default:
		return nil
	}
}

func (s *deepgramSession) append(pcm []byte) error {
	if err := s.readyToSend(); err != nil {
		return err
	}
	if len(pcm) == 0 || len(pcm)%2 != 0 {
		return errors.New("Deepgram append requires whole PCM16 samples")
	}
	return s.write(websocket.BinaryMessage, pcm)
}

func (s *deepgramSession) keepAlive() error {
	if err := s.readyToSend(); err != nil {
		return err
	}
	if time.Since(s.lastSend) < deepgramKeepInterval {
		return nil
	}
	return s.write(websocket.TextMessage, []byte(`{"type":"KeepAlive"}`))
}

func (s *deepgramSession) readyToSend() error {
	if err := s.health(); err != nil {
		return err
	}
	if s.draining.Load() {
		return errors.New("Deepgram stream is draining")
	}
	return nil
}

func (s *deepgramSession) write(kind int, payload []byte) error {
	_ = s.conn.SetWriteDeadline(time.Now().Add(deepgramWriteTimeout))
	if err := s.conn.WriteMessage(kind, payload); err != nil {
		_ = s.conn.Close()
		if err := s.health(); err != nil {
			return err
		}
		return errors.New("Deepgram write failed")
	}
	s.lastSend = time.Now()
	return nil
}

func (s *deepgramSession) drain(ctx context.Context) error {
	if err := s.readyToSend(); err != nil {
		return err
	}
	// Set this before the write: the reader can see the reply before the
	// writer returns from sending CloseStream.
	s.draining.Store(true)
	stopCancel := context.AfterFunc(ctx, func() { _ = s.conn.Close() })
	defer stopCancel()
	if err := ctx.Err(); err != nil {
		_ = s.conn.Close()
		return err
	}
	if err := s.write(websocket.TextMessage, []byte(`{"type":"CloseStream"}`)); err != nil {
		if ctx.Err() != nil {
			return ctx.Err() // write already closed the connection
		}
		return err
	}
	select {
	case <-ctx.Done():
		_ = s.conn.Close()
		return ctx.Err()
	case <-s.ctx.Done():
		return s.ctx.Err()
	case <-s.done:
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := s.ctx.Err(); err != nil {
			return err
		}
		return s.readErr
	}
}

func (s *deepgramSession) close() {
	_ = s.conn.Close()
	<-s.done
}

func (s *deepgramSession) receive(key string, onResult func(deepgramResult) error) error {
	metadata := false
	for {
		kind, payload, err := s.conn.ReadMessage()
		if err != nil {
			var closed *websocket.CloseError
			if errors.As(err, &closed) {
				if closed.Code == websocket.CloseNormalClosure {
					if !s.draining.Load() {
						return errors.New("Deepgram closed before CloseStream")
					}
					if !metadata {
						return errors.New("Deepgram closed without trailing Metadata")
					}
					return nil
				}
				// Close reasons, like provider errors, can contain sensitive data.
				return fmt.Errorf("Deepgram stream closed: WebSocket code %d", closed.Code)
			}
			return errors.New("Deepgram stream read failed")
		}
		var event deepgramEvent
		if kind != websocket.TextMessage || json.Unmarshal(payload, &event) != nil || event.Type == "" {
			return errors.New("invalid Deepgram event")
		}
		if err := s.ctx.Err(); err != nil {
			return err
		}
		switch event.Type {
		case "Results":
			r, valid := event.result()
			if metadata || !valid {
				return errors.New("invalid Deepgram result interval, channel, or order")
			}
			if onResult != nil {
				if err := onResult(r); err != nil {
					if msg := err.Error(); strings.Contains(msg, key) {
						return fmt.Errorf("apply Deepgram result: %s", strings.ReplaceAll(msg, key, "[redacted]"))
					}
					return fmt.Errorf("apply Deepgram result: %w", err)
				}
			}
		case "Metadata":
			if !s.draining.Load() {
				return errors.New("Deepgram sent trailing Metadata before CloseStream")
			}
			metadata = true
		case "Error":
			return errors.New("Deepgram reported a stream error")
		}
	}
}

type deepgramEvent struct {
	Type         string   `json:"type"`
	Start        *float64 `json:"start"`
	Duration     *float64 `json:"duration"`
	IsFinal      bool     `json:"is_final"`
	ChannelIndex []*int   `json:"channel_index"`
	Channel      struct {
		Alternatives []struct {
			Transcript *string `json:"transcript"`
		} `json:"alternatives"`
	} `json:"channel"`
}

func (e deepgramEvent) result() (deepgramResult, bool) {
	ch := e.ChannelIndex
	if len(ch) != 2 || ch[0] == nil || ch[1] == nil || *ch[0] != 0 || *ch[1] != 1 ||
		e.Start == nil || e.Duration == nil || *e.Start < 0 || *e.Duration < 0 || math.IsInf(*e.Start+*e.Duration, 0) {
		return deepgramResult{}, false
	}
	r := deepgramResult{Start: *e.Start, Duration: *e.Duration, Final: e.IsFinal}
	if alternatives := e.Channel.Alternatives; len(alternatives) != 0 && alternatives[0].Transcript != nil {
		r.Text, r.HasText = *alternatives[0].Transcript, true
	}
	return r, true
}

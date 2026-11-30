package transcription

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// The peer verifies each production turn against the selected PCM, plus the
// exact wire-only padding expected from the commit policy. No audio is decoded.
type fixtureWireTurn struct {
	turn
	pcm     []byte
	padding int
}

func fixtureWireTurns(name string, track fixtureReplayTrack) []fixtureWireTurn {
	var turns []fixtureWireTurn
	var seg segmenter
	flush := func() {
		if seg.current.Bytes == 0 {
			return
		}
		tr := seg.take()
		w := fixtureWireTurn{turn: tr, pcm: track.pcm[tr.Offset : tr.Offset+tr.Bytes]}
		if !tr.Silence {
			w.padding = max(0, 4800-len(w.pcm))
		}
		turns = append(turns, w)
	}
	for _, r := range track.rows {
		if r.Discontinuity {
			flush()
		}
		seg.add(name, r.row, track.pcm[r.Offset:r.Offset+int64(r.Bytes)])
		if seg.boundary() {
			flush()
		}
	}
	flush()
	return turns
}

func serveFixtureOpenAI(c *websocket.Conn, turns []fixtureWireTurn) error {
	_ = c.SetReadDeadline(time.Now().Add(fixtureReplayLimit + 15*time.Second))
	for _, tr := range turns {
		var f struct {
			Type, Audio string
			EventID     string `json:"event_id"`
		}
		readAppend := func() ([]byte, error) {
			if err := c.ReadJSON(&f); err != nil {
				return nil, err
			}
			b, err := base64.StdEncoding.DecodeString(f.Audio)
			if err != nil || len(b) == 0 || f.Type != "input_audio_buffer.append" {
				return nil, errors.New("expected an OpenAI PCM append")
			}
			return b, nil
		}
		for offset := 0; offset < len(tr.pcm); {
			b, err := readAppend()
			if err != nil {
				return err
			}
			if !bytes.HasPrefix(tr.pcm[offset:], b) {
				return errors.New("OpenAI peer received different PCM")
			}
			offset += len(b)
		}
		if tr.padding > 0 {
			b, err := readAppend()
			if err != nil || len(b) != tr.padding || !bytes.Equal(b, make([]byte, tr.padding)) {
				return errors.New("OpenAI peer received unexpected short-turn padding")
			}
		}
		f.EventID = ""
		if err := c.ReadJSON(&f); err != nil {
			return err
		}
		if tr.Silence {
			if f.Type != "input_audio_buffer.clear" {
				return errors.New("OpenAI peer expected silence clear")
			}
			continue
		}
		if f.Type != "input_audio_buffer.commit" || f.EventID != tr.ID {
			return errors.New("OpenAI peer received unexpected commit")
		}
		if err := c.WriteJSON(openAIEvent{Type: "input_audio_buffer.committed", ItemID: tr.ID}); err != nil {
			return err
		}
		if err := c.WriteJSON(openAIEvent{Type: "conversation.item.input_audio_transcription.completed", ItemID: tr.ID, Transcript: "scripted loopback final"}); err != nil {
			return err
		}
	}
	if _, _, err := c.ReadMessage(); err == nil {
		return errors.New("unexpected OpenAI frame after final turn")
	}
	return nil
}

func fixtureDeepgramEpochs(tracks map[string]fixtureReplayTrack) map[string]int {
	epochs := map[string]int{}
	for _, tr := range tracks {
		var from int64
		for _, r := range tr.rows {
			if r.Discontinuity {
				epochs[fixtureDigest(tr.pcm[from:r.Offset])]++
				from = r.Offset
			}
		}
		epochs[fixtureDigest(tr.pcm[from:])]++
	}
	return epochs
}

func fixtureDeepgramPeer(t *testing.T, tracks map[string]fixtureReplayTrack) (string, func() error) {
	t.Helper()
	epochs := fixtureDeepgramEpochs(tracks)
	var mu sync.Mutex
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path != "/v1/listen" || req.URL.Query().Get("mip_opt_out") != "true" || req.Header.Get("Authorization") != "Token fixture-replay" {
			http.Error(w, "bad loopback handshake", http.StatusBadRequest)
			return
		}
		c, err := (&websocket.Upgrader{}).Upgrade(w, req, nil)
		if err != nil {
			return
		}
		defer c.Close()
		_ = c.SetReadDeadline(time.Now().Add(fixtureReplayLimit + 15*time.Second))
		var pcm bytes.Buffer
		for {
			kind, data, err := c.ReadMessage()
			if err != nil {
				return
			}
			if kind == websocket.BinaryMessage && pcm.Len()+len(data) <= int(fixtureReplayLimit.Seconds())*pcmBytesPerSecond {
				_, _ = pcm.Write(data)
				continue
			}
			if kind != websocket.TextMessage {
				return
			}
			if string(data) == `{"type":"KeepAlive"}` {
				continue
			}
			if string(data) != `{"type":"CloseStream"}` {
				return
			}
			break
		}
		digest := fixtureDigest(pcm.Bytes())
		mu.Lock()
		ok := epochs[digest] > 0
		if ok {
			epochs[digest]--
		}
		mu.Unlock()
		if !ok {
			return
		}
		_ = c.SetWriteDeadline(time.Now().Add(time.Second))
		if err := c.WriteJSON(map[string]any{"type": "Results", "is_final": true, "start": 0,
			"duration": float64(pcm.Len()) / pcmBytesPerSecond, "channel_index": []int{0, 1},
			"channel": map[string]any{"alternatives": []map[string]string{{"transcript": "scripted loopback final"}}}}); err != nil {
			return
		}
		if err := c.WriteJSON(map[string]string{"type": "Metadata"}); err != nil {
			return
		}
		_ = c.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second))
	}))
	t.Cleanup(s.Close)
	return "ws" + strings.TrimPrefix(s.URL, "http"), func() error {
		mu.Lock()
		defer mu.Unlock()
		for _, remaining := range epochs {
			if remaining != 0 {
				return fmt.Errorf("Deepgram peer did not validate all expected PCM epochs: %w", io.ErrUnexpectedEOF)
			}
		}
		return nil
	}
}

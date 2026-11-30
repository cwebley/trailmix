package transcription

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

type deepgramReplayEpoch struct {
	rows    []*replayRow
	pcm     []byte
	claimed atomic.Bool
	done    chan replayPeer
}

func TestPacedDeepgramReplay(t *testing.T) {
	dir := t.TempDir()
	capture := preparePacedReplay(t, dir, DeepgramIntent(fixtureID))
	// Deepgram opens a new mono socket at a declared gap. Identify each
	// expected epoch by its distinct synthetic first sample, not a URL option.
	epochs := make(map[uint16]*deepgramReplayEpoch)
	for _, tr := range capture.tracks {
		for _, span := range tr.turns {
			rows := tr.rows[span.first:span.end]
			e := &deepgramReplayEpoch{rows: rows, done: make(chan replayPeer, 1)}
			for _, r := range rows {
				e.pcm = append(e.pcm, r.pcm...)
			}
			key := binary.LittleEndian.Uint16(e.pcm)
			if epochs[key] != nil {
				t.Fatal("fixture first samples must distinguish epochs")
			}
			epochs[key] = e
		}
	}

	var peers sync.WaitGroup
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		peers.Add(1)
		defer peers.Done()
		if req.URL.Path != "/v1/listen" || req.Header.Get("Authorization") != "Token synthetic-replay" {
			t.Error("unexpected Deepgram replay transport")
			http.Error(w, "bad replay handshake", http.StatusBadRequest)
			return
		}
		c, err := (&websocket.Upgrader{}).Upgrade(w, req, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer c.Close()
		_ = c.SetReadDeadline(time.Now().Add(replayEnd + 20*time.Second))
		_ = c.SetWriteDeadline(time.Now().Add(replayEnd + 20*time.Second))
		if err := serveDeepgramReplay(c, epochs); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(func() { server.Close(); peers.Wait() })
	url := "ws" + strings.TrimPrefix(server.URL, "http")
	runner, err := startDeepgramAt(dir, func() (string, error) { return "synthetic-replay", nil }, url)
	if err != nil {
		t.Fatal(err)
	}
	origin, stop, finished, publishLate := capture.play(t, runner)
	verifyReplayFixture(t, dir)
	passages, status, err := Read(dir)
	if err != nil || status.State != "complete" || status.Model != DeepgramModel || len(passages) != len(epochs) {
		t.Fatalf("Deepgram replay did not finalize: %+v, %+v, %v", passages, status, err)
	}
	usage, err := readUsage(runner.store.dir)
	if err != nil || len(usage.Attempts) != 1 || usage.Attempts[0].State != "closed" || usage.Attempts[0].ID != status.AttemptID || status.UsageUnavailable {
		t.Fatalf("bad Deepgram replay ledger: %+v, %v", usage, err)
	}
	for _, tr := range capture.tracks {
		var timings []replayRowTiming
		var lags []time.Duration
		var wireBytes int64
		for _, span := range tr.turns {
			e := epochs[binary.LittleEndian.Uint16(tr.rows[span.first].pcm)]
			var peer replayPeer
			select {
			case peer = <-e.done:
			case <-time.After(5 * time.Second):
				t.Fatalf("no peer observation for %s", span.rangeWant.ID)
			}
			if peer.err != nil {
				t.Fatal(peer.err)
			}
			i := 0
			for _, a := range peer.appends {
				n := a.size / e.rows[0].Bytes
				for _, r := range e.rows[i : i+n] {
					lag := a.at.Sub(r.available)
					if lag < 0 {
						t.Fatalf("%s append precedes publication", tr.name)
					}
					timings = append(timings, replayRowTiming{r.Bytes, r.available.Sub(origin), a.at.Sub(origin)})
					lags = append(lags, lag)
				}
				wireBytes += int64(a.size)
				i += n
			}
			idx := slices.IndexFunc(passages, func(p Passage) bool { return p.Range == span.rangeWant })
			if i != len(e.rows) || idx < 0 || passages[idx].Text != "synthetic final" || passages[idx].CaptureToFinalSeconds == nil {
				t.Fatalf("missing or changed Deepgram final for %+v: %+v", span.rangeWant, passages)
			}
			t.Logf("deepgram %s: capture_end_to_final_event=%s", span.rangeWant.ID, time.Duration(*passages[idx].CaptureToFinalSeconds*float64(time.Second)))
		}
		account := usage.Attempts[0].track(tr.name)
		track := status.Tracks[tr.name]
		if account.Written != wireBytes || account.Uncertain != 0 || track.SubmittedSeconds != float64(wireBytes)/48000 || track.UncertainSubmissionSeconds != 0 || len(track.Pending) != 0 {
			t.Fatalf("%s wire/usage mismatch: %d, %+v, %+v", tr.name, wireBytes, account, track)
		}
		peak, atStop := replayBacklog(timings, stop.Sub(origin))
		_, atEnd := replayBacklog(timings, finished.Sub(origin))
		if atEnd != 0 {
			t.Fatalf("%s still pending after Deepgram drain", tr.name)
		}
		t.Logf("deepgram %s peer: append_lag_p95=%s backlog_bytes_peak=%d stop=%d end=%d submitted_bytes=%d uncertain_bytes=%d",
			tr.name, replayP95(lags), peak, atStop, atEnd, wireBytes, account.Uncertain)
	}
	t.Logf("deepgram paced loopback: timeline=%s max_publish_late=%s stop_to_drain=%s",
		replayEnd, publishLate, time.Duration(status.FinalizationSeconds*float64(time.Second)))
}

func serveDeepgramReplay(c *websocket.Conn, epochs map[uint16]*deepgramReplayEpoch) (err error) {
	kind, data, err := c.ReadMessage()
	at := time.Now()
	if err != nil || kind != websocket.BinaryMessage || len(data) < 2 {
		return fmt.Errorf("Deepgram replay expected binary PCM: type=%d bytes=%d error=%v", kind, len(data), err)
	}
	e := epochs[binary.LittleEndian.Uint16(data)]
	if e == nil {
		return fmt.Errorf("unexpected first sample from Deepgram replay")
	}
	if e.claimed.Swap(true) {
		return fmt.Errorf("duplicate Deepgram connection for an already submitted epoch")
	}
	peer := replayPeer{}
	defer func() {
		peer.err = err
		e.done <- peer
	}()
	result := func(n int, final bool, text string) error {
		return c.WriteJSON(map[string]any{"type": "Results", "is_final": final, "start": 0,
			"duration": float64(n) / 48000, "channel_index": []int{0, 1},
			"channel": map[string]any{"alternatives": []map[string]string{{"transcript": text}}}})
	}
	offset := 0
	for kind == websocket.BinaryMessage {
		n := len(data)
		if n == 0 || n%e.rows[0].Bytes != 0 || n > appendBatchBytes || offset+n > len(e.pcm) || !bytes.Equal(data, e.pcm[offset:offset+n]) {
			return fmt.Errorf("wrong Deepgram PCM at byte %d: %d bytes", offset, n)
		}
		peer.appends = append(peer.appends, replayAppend{at, n})
		if offset == 0 {
			if err := result(n, false, "synthetic preview"); err != nil {
				return err
			}
		}
		offset += n
		kind, data, err = c.ReadMessage()
		at = time.Now()
		if err != nil {
			return err
		}
	}
	var msg struct{ Type string }
	if kind != websocket.TextMessage || json.Unmarshal(data, &msg) != nil || msg.Type != "CloseStream" || offset != len(e.pcm) {
		return fmt.Errorf("wrong Deepgram stop: type=%d control=%q PCM bytes=%d/%d", kind, data, offset, len(e.pcm))
	}
	time.Sleep(replayFinalDelay)
	if err := result(offset, true, "synthetic final"); err != nil {
		return err
	}
	if err := c.WriteJSON(map[string]string{"type": "Metadata"}); err != nil {
		return err
	}
	return c.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second))
}

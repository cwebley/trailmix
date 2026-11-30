package transcription

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cwebley/trailmix/internal/meeting"
	"github.com/gorilla/websocket"
)

func TestDeepgramRetryReplacesBothTracksAndKeepsCitationAnchors(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Meeting [Q3]")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	pinDeepgramFixture(t, dir)
	root := filepath.Join(dir, "transcription")
	for index, name := range []string{"microphone", "system"} {
		start := float64(4 + 3*index)
		q := queue(t, dir, name)
		q.chunk(t, start, .1, true, false)
		q.chunk(t, start+.1, .1, true, false)
	}
	guard, err := lockWriter(dir)
	if err != nil {
		t.Fatal(err)
	}
	s, err := openStore(dir, DeepgramIntent(fixtureID), guard)
	if err != nil {
		guard.Close()
		t.Fatal(err)
	}
	for index, name := range []string{"microphone", "system"} {
		start := float64(4 + 3*index)
		s.state(name, "degraded", errors.New("synthetic live disconnect"))
		s.setDeepgramPending(name, []Range{{ID: name + "-pending", Track: name, Offset: 2400, Bytes: 7200, Start: start + .05, End: start + .2}})
		span := Range{ID: name + "-live", Track: name, Bytes: 2400, Start: start, End: start + .05}
		if err := s.finalize(turn{Range: span}, finalResult{text: "old text"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(s.usage.finish(), atomicJSON(filepath.Join(root, "status.json"), s.snapshot()), guard.Close()); err != nil {
		t.Fatal(err)
	}

	newPeer := func(finish func(*websocket.Conn, int)) string {
		peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if req.Header.Get("Authorization") != "Token retry-key" || req.URL.Query().Get("mip_opt_out") != "true" || req.URL.Query().Get("model") != DeepgramModel {
				t.Error("incorrect Deepgram replay configuration")
				http.Error(w, "bad replay config", http.StatusBadRequest)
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
			var bytes int
			for {
				kind, payload, err := conn.ReadMessage()
				if err != nil {
					return
				}
				if kind == websocket.BinaryMessage {
					bytes += len(payload)
				} else if strings.Contains(string(payload), `"CloseStream"`) {
					finish(conn, bytes)
					return
				}
			}
		}))
		t.Cleanup(peer.Close)
		return "ws" + strings.TrimPrefix(peer.URL, "http")
	}
	run := func(ctx context.Context, url string) (Status, error) {
		return retry(ctx, dir, RetryKeys{
			OpenAI:   func() (string, error) { t.Fatal("read OpenAI credentials"); return "", nil },
			Deepgram: func() (string, error) { return "retry-key", nil },
		}, func(context.Context) error {
			if guard, err := lockWriter(dir); err == nil {
				guard.Close()
				t.Fatal("replay did not lock the recording through preparation")
			}
			return nil
		}, meeting.WriteJSON, replayEndpoints{deepgram: url})
	}
	goodPeer := func(text string, duration float64, blankOneTrack bool) string {
		var blankSent atomic.Bool
		return newPeer(func(conn *websocket.Conn, bytes int) {
			if bytes != 9600 {
				t.Errorf("replay did not send the whole track: %d bytes", bytes)
			}
			transcript := text
			if blankOneTrack && !blankSent.Swap(true) {
				transcript = ""
			}
			for _, frame := range []string{
				fmt.Sprintf(`{"type":"Results","channel_index":[0,1],"start":0,"duration":%g,"is_final":true,"channel":{"alternatives":[{"transcript":%q}]}}`, duration, transcript),
				`{"type":"Metadata","duration":0.2}`,
			} {
				if err := conn.WriteMessage(websocket.TextMessage, []byte(frame)); err != nil {
					t.Error(err)
					return
				}
			}
			if err := conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second)); err != nil {
				t.Error(err)
			}
		})
	}

	if state, err := run(context.Background(), goodPeer("partial recovery", .15, false)); err == nil || !strings.Contains(err.Error(), "incomplete ranges") || state.MeetingID != "" {
		t.Fatalf("partial retry should not publish: %+v, %v", state, err)
	}
	if _, err := os.Stat(filepath.Join(root, recoveredFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("partial retry wrote a replacement: %v", err)
	}
	original, state, anchors, err := ReadWithCitationAnchors(dir)
	if err != nil || state.State != "degraded" || len(original) != 2 || original[0].Text != "old text" || original[1].Text != "old text" || len(anchors) != 0 {
		t.Fatalf("partial retry changed the original transcript: %+v, %+v, %+v, %v", original, state, anchors, err)
	}

	if state, err := run(context.Background(), goodPeer("first recovery", .2, false)); err != nil || state.State != "complete" {
		t.Fatalf("first complete retry: %+v, %v", state, err)
	}
	first, state, anchors, err := ReadWithCitationAnchors(dir)
	if err != nil || len(first) != 2 || state.Tracks["microphone"].SubmittedSeconds != .4 || len(anchors) != 2 {
		t.Fatalf("first publication: %+v, %+v, %+v, %v", first, state, anchors, err)
	}
	for i, p := range first {
		start := float64(4 + 3*i)
		if p.Start != start || math.Abs(p.End-(start+.2)) > 1e-10 || p.Text != "first recovery" || anchors[p.Track+"-live"] != (CitationAnchor{Track: p.Track, Start: start}) {
			t.Fatalf("wrong capture mapping: %+v, anchors: %+v", p, anchors)
		}
		if _, err := os.Stat(filepath.Join(root, p.Track+"-live.passage.json")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("superseded passage file still present: %v", err)
		}
	}
	if state, err := run(context.Background(), goodPeer("second recovery", .2, false)); err != nil || state.State != "complete" {
		t.Fatalf("second complete retry: %+v, %v", state, err)
	}
	second, state, anchors, err := ReadWithCitationAnchors(dir)
	if err != nil || len(second) != 2 || len(anchors) != 4 || math.Abs(state.Tracks["system"].SubmittedSeconds-.6) > 1e-10 || len(state.Tracks["system"].Pending) != 0 {
		t.Fatalf("second publication: %+v, %+v, %+v, %v", second, state, anchors, err)
	}
	for i, p := range second {
		if p.ID == first[i].ID || p.Text != "second recovery" || anchors[first[i].ID] != (CitationAnchor{Track: p.Track, Start: p.Start}) || anchors[p.Track+"-live"].Start != p.Start {
			t.Fatalf("wrong repeated retry identity: %+v, %+v", p, anchors)
		}
	}
	if state, err := run(context.Background(), goodPeer("only one track has text", .2, true)); err == nil || !strings.Contains(err.Error(), "no text for") || state.MeetingID != "" {
		t.Fatalf("retry with a newly blank track should not publish: %+v, %v", state, err)
	}
	if state, err := run(context.Background(), newPeer(func(*websocket.Conn, int) {})); err == nil || state.MeetingID != "" {
		t.Fatalf("failed retry should not publish: %+v, %v", state, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if state, err := run(ctx, newPeer(func(*websocket.Conn, int) { cancel() })); !errors.Is(err, context.Canceled) || state.MeetingID != "" {
		t.Fatalf("canceled retry should not publish: %+v, %v", state, err)
	}
	current, state, anchors, err := ReadWithCitationAnchors(dir)
	if err != nil || state.State != "complete" || len(current) != 2 || current[0].ID != second[0].ID || current[1].ID != second[1].ID || len(anchors) != 4 {
		t.Fatalf("rejected, failed, or canceled retry changed publication: %+v, %+v, %+v, %v", current, state, anchors, err)
	}
}

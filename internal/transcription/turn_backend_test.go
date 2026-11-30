package transcription

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"
)

type fakeTurnBackend struct {
	opened []string
	writes [][]byte
	turns  []turn
	closed int
}

type fakeTurnSession struct {
	backend *fakeTurnBackend
	results turnResults
}

func (b *fakeTurnBackend) open(_ context.Context, track string, results turnResults) (turnSession, error) {
	b.opened = append(b.opened, track)
	return &fakeTurnSession{backend: b, results: results}, nil
}

func (p *fakeTurnSession) append(pcm []byte) error {
	p.backend.writes = append(p.backend.writes, append([]byte(nil), pcm...))
	return nil
}

func (p *fakeTurnSession) commit(t turn) error {
	p.backend.turns = append(p.backend.turns, t)
	return p.results.finalize(t, finalResult{
		itemID: "item-1", sessionID: "session-1", text: "normalized result",
		usage: json.RawMessage(`{"type":"duration","seconds":1}`), committed: time.Now(),
	})
}

func (*fakeTurnSession) health() error               { return nil }
func (*fakeTurnSession) renewalDue() bool            { return false }
func (*fakeTurnSession) drain(context.Context) error { return nil }
func (p *fakeTurnSession) close()                    { p.backend.closed++ }

func TestTurnBackendOwnsWirePaddingAndRunnerOwnsEvidenceRange(t *testing.T) {
	dir := t.TempDir()
	queue(t, dir, "microphone").chunk(t, 3, .05, true, false)
	queue(t, dir, "system")
	first := &fakeTurnBackend{}
	r, err := startTestBackend(dir, first, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Finish(); err != nil {
		t.Fatal(err)
	}
	if len(first.opened) != 1 || first.opened[0] != "microphone" || first.closed != 1 ||
		len(first.writes) != 1 || len(first.writes[0]) != 2400 || len(first.turns) != 1 || first.turns[0].Silence {
		t.Fatalf("runner did not deliver just the unpadded captured turn: %+v", first)
	}
	passages, state, err := Read(dir)
	if err != nil || state.State != "complete" || len(passages) != 1 {
		t.Fatalf("read normalized result: %+v %+v %v", passages, state, err)
	}
	p := passages[0]
	var usage bytes.Buffer
	if err := json.Compact(&usage, p.Usage); err != nil {
		t.Fatal(err)
	}
	if p.Range != first.turns[0].Range || p.ID != "microphone-000000000000" ||
		p.Offset != 0 || p.Bytes != 2400 || p.Start != 3 || p.End != 3.05 ||
		p.Version != 1 || p.Model != Model || p.ItemID != "item-1" || p.SessionID != "session-1" ||
		p.Text != "normalized result" || usage.String() != `{"type":"duration","seconds":1}` {
		t.Fatalf("unexpected passage: %+v, usage: %s", p, p.Usage)
	}

	guard, err := lockWriter(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer guard.Close()
	second := &fakeTurnBackend{}
	replay := &Runner{dir: dir, backend: second, replay: true, captureDone: make(chan struct{})}
	close(replay.captureDone)
	if _, err := retryRecording(context.Background(), replay, OpenAIIntent(state.MeetingID), guard, replay.track); err != nil {
		t.Fatal(err)
	}
	after, _, anchors, err := ReadWithCitationAnchors(dir)
	if err != nil || len(second.opened) != 1 || len(second.turns) != 1 || len(after) != 1 || after[0].ID == p.ID ||
		after[0].Start != p.Start || anchors[p.ID] != (CitationAnchor{Track: p.Track, Start: p.Start}) {
		t.Fatalf("shared replay did not publish the adapter's replacement: %+v, %+v, opened=%v, %v", after, anchors, second.opened, err)
	}
}

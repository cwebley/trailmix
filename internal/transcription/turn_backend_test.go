package transcription

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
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

	path := filepath.Join(dir, "transcription", p.ID+".passage.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	second := &fakeTurnBackend{}
	r, err = startTestBackend(dir, second, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Finish(); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil || len(second.opened) != 0 || string(after) != string(before) {
		t.Fatalf("replay opened an adapter or rewrote finalized evidence; opened=%v, read=%v", second.opened, err)
	}
}

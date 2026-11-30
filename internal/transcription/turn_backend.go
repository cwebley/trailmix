package transcription

import (
	"context"
	"encoding/json"
	"time"
)

// turnBackend is the existing committed-turn path: the runner owns range
// selection, and the adapter binds its result to that exact turn. It does not
// cover provider-defined final spans or local decode windows.
type turnBackend interface {
	open(context.Context, string, turnResults) (turnSession, error)
}

// The runner is the sole writer. An adapter can receive concurrently and must
// finish delivering callbacks before close returns.
type turnSession interface {
	append(pcm []byte) error
	commit(turn) error
	health() error
	renewalDue() bool
	drain(context.Context) error
	close()
}

// Provisional text and submitted duration never establish final coverage.
type turnResults interface {
	submitAudio(track string, size int, send func() error) error
	addProvisional(track, item, delta string) error
	retireProvisional(track string, keep func(string) bool)
	finalize(turn, finalResult) error
}

type finalResult struct {
	itemID    string
	sessionID string
	text      string
	usage     json.RawMessage
	committed time.Time
}

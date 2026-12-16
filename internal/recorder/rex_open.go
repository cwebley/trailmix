package recorder

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/cwebley/trailmix/internal/meeting"
)

// Evidence is simulated in 022. A future adapter must obtain a fresh 021
// mutation inventory (including registered peers, swaps and sidecars), not
// the more permissive read-only snapshot. No positive proof by default.
type rexEvidence struct {
	Attempt                        rexAttempt
	PeersChecked, Unsafe, Conflict bool
	Loaded                         int
	// The unique associated buffer's listener and RPC process.
	Socket  string
	Process rexProcess
	// Full Rex membership and terminal-parent to editor-child instance proof.
	Member, Ancestry bool
	Owner            rexOwner
	// Positive proof for this exact attempt, including any delayed launch.
	Closed, NoDelayedLaunch bool
}

func (e rexEvidence) clear() bool {
	return e.PeersChecked && !e.Unsafe && !e.Conflict && e.Loaded == 0 && e.Socket == "" && e.Process == (rexProcess{}) && !e.Member && !e.Ancestry && e.Owner == (rexOwner{})
}

func (e rexEvidence) matches(r rexRecord) bool {
	return e.Attempt == r.rexAttempt && e.PeersChecked && !e.Unsafe && !e.Conflict && e.Loaded == 1 && !e.Closed &&
		e.Socket == r.RPC && e.Process == e.Owner.Editor && e.Member && e.Ancestry && e.Owner.valid() && (r.State == "pending" || r.Owner == e.Owner)
}

// No application caller or real transport. A dispatch error (even context
// cancellation) cannot tell us whether the server accepted the request.
type rexOpen struct {
	inspect   func(rexRecord) (rexEvidence, error)
	dispatch  func(rexAttempt) error
	selectTab func(rexOwner) error
}

var errRexUncertain = errors.New("cannot verify Rex editor")

func (op rexOpen) run(ctx context.Context, p paths, b rexBinding, explicitOpen bool) (err error) {
	if p.home != b.Home || !meeting.ValidID(b.ID) || !safeAbsolute(b.Home) || !safeAbsolute(b.Endpoint) || strings.ContainsAny(b.Endpoint, "\r\n\t") || !safeAbsolute(b.Path) {
		return errRexRecord
	}
	defer func() {
		if err != nil {
			err = fmt.Errorf("meeting %s at %q: %w; restore access to the original Rex server and retry verification only. Save edits before closing a confirmed editor, then retry. If a pending launch is uncertain, leave it blocked and request inspection", b.ID, b.Path, err)
		}
	}()
	guard, err := navigationLock(p, true)
	if err != nil {
		return err
	}
	defer guard.Close()
	s := rexStore{catalogDir{guard}, b}
	r, err := s.read()
	if err != nil {
		return err
	}
	if r.State == "" || r.State == "closed" {
		nonce := meeting.NewID()
		next := rexRecord{Version: 1, rexAttempt: rexAttempt{b, nonce, b.socket(nonce)}, State: "pending"}
		if _, err := os.Lstat(next.RPC); !os.IsNotExist(err) {
			return errRexUncertain
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		e, err := op.inspect(next)
		if err != nil || e.Attempt != next.rexAttempt || !e.clear() || e.Closed {
			return errRexUncertain
		}
		if err := s.publish(r, next); err != nil {
			return err
		}
		r = next
		// Recheck after fsync. Only this stack frame knows dispatch hasn't begun.
		e, err = op.inspect(r)
		if now, readErr := s.read(); readErr != nil || now != r {
			return errRexRecord
		}
		_, socketErr := os.Lstat(r.RPC)
		if err != nil || e.Attempt != r.rexAttempt || !e.clear() || e.Closed || !os.IsNotExist(socketErr) || ctx.Err() != nil {
			closed := r
			closed.State = "closed"
			return errors.Join(errRexUncertain, ctx.Err(), s.publish(r, closed))
		}
		if err := op.dispatch(r.rexAttempt); err != nil {
			return errRexUncertain
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	e, err := op.inspect(r)
	if err != nil || e.Attempt != r.rexAttempt {
		return errRexUncertain
	}
	if e.Closed && e.NoDelayedLaunch && e.clear() {
		closed := r
		closed.State = "closed"
		if err := s.publish(r, closed); err != nil {
			return err
		}
		return errors.New("Rex editor confirmed closed; retry to open")
	}
	if !e.matches(r) {
		return errRexUncertain
	}
	if r.State == "pending" {
		verified := r
		verified.State, verified.Owner = "verified", e.Owner
		if err := s.publish(r, verified); err != nil {
			return err
		}
		r = verified
	}
	if explicitOpen {
		e, err = op.inspect(r)
		if err != nil || !e.matches(r) {
			return errRexUncertain
		}
	}
	if now, err := s.read(); err != nil || now != r {
		return errRexRecord
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if explicitOpen {
		return op.selectTab(r.Owner)
	}
	return nil
}

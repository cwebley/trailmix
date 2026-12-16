package recorder

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/cwebley/trailmix/internal/meeting"
)

// Only a fresh mutation inventory can authorize reuse or dispatch.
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

// A dispatch error cannot tell us whether the server accepted the request.
type rexOpen struct {
	inspect   func(rexRecord) (rexEvidence, error)
	writer    func() bool
	prepare   func(rexAttempt, bool, func() bool, func() bool) (func(rexAttempt) error, error)
	dispatch  func(rexAttempt) error
	showNote  func(rexRecord, func() bool) error
	instance  string
	selection *rexSelection
	ready     func(rexRecord, bool)
}

// A failed client request can still arrive. Keep the cause for callers
// without printing a raw client response or recommending a second Open.
type rexSelectionError struct {
	owner rexOwner
	cause error
}

func (e *rexSelectionError) Unwrap() error { return e.cause }

func (e *rexSelectionError) Error() string {
	if errors.Is(e.cause, stateChanged) {
		if errors.Is(e.cause, errRexDenied) {
			return "recorder or meeting changed; tab selection refused"
		}
		return "workspace changed after tab selection request; a request may arrive late"
	}
	if errors.Is(e.cause, errRexDenied) {
		return "editor ready; tab selection refused. " + e.owner.directions()
	}
	return "editor ready; tab selection failed or unconfirmed; a request may arrive late. " + e.owner.directions()
}

func (o rexOwner) directions() string {
	return fmt.Sprintf("In Rex, select session %s and tab %s manually", o.Session, o.Window)
}

// Only a known pre-launch refusal permits retiring the reservation.
var errRexNotSent = errors.New("Rex launch skipped; could not verify the current workspace")

var errRexLaunchUnknown = errors.New("Rex launch unconfirmed; it may arrive late. Do not repeat the launch. Check the original server and leave the pending record in place")

var errRexUncertain = errors.New("cannot verify Rex editor")

func (op rexOpen) run(ctx context.Context, p paths, b rexBinding, explicitOpen bool) (err error) {
	guard, err := navigationLock(p, true)
	if err != nil {
		return err
	}
	defer guard.Close()
	return op.locked(ctx, p, b, explicitOpen, guard, func() bool { return true })
}

func (op rexOpen) locked(ctx context.Context, p paths, b rexBinding, explicitOpen bool, guard *os.File, current func() bool) (err error) {
	if p.home != b.Home || !meeting.ValidID(b.ID) || !safeAbsolute(b.Home) || !safeAbsolute(b.Endpoint) || strings.ContainsAny(b.Endpoint, "\r\n\t") || !safeAbsolute(b.Path) {
		return errRexRecord
	}
	defer func() {
		var selection *rexSelectionError
		if !errors.Is(err, errRexLaunchUnknown) && !errors.As(err, &selection) && (errors.Is(err, errRexUncertain) || errors.Is(err, errRexRecord)) {
			err = fmt.Errorf("%w; restore access to the original Rex server and retry verification only. Save edits before closing a confirmed editor. Leave uncertain launches blocked", err)
		}
		if err != nil {
			err = fmt.Errorf("meeting %s at %q: %w", b.ID, b.Path, err)
		}
	}()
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
		if !current() {
			return stateChanged
		}
		if err != nil || e.Attempt != next.rexAttempt || !e.clear() || e.Closed {
			return errRexUncertain
		}
		if err := s.publish(r, next); err != nil {
			return err
		}
		r = next
		// Recheck after fsync. Only this stack frame knows dispatch hasn't begun.
		var abort error
		if op.prepare != nil {
			op.dispatch, abort = op.prepare(r.rexAttempt, explicitOpen, func() bool {
				now, readErr := s.read()
				return readErr == nil && now == next && current() && ctx.Err() == nil
			}, func() bool { return (op.writer == nil || op.writer()) && ctx.Err() == nil })
		}
		e, err = op.inspect(r)
		if now, readErr := s.read(); readErr != nil || now != r {
			return errRexRecord
		}
		_, socketErr := os.Lstat(r.RPC)
		if !current() {
			abort = stateChanged
		} else if err != nil || e.Attempt != r.rexAttempt || !e.clear() || e.Closed || !os.IsNotExist(socketErr) || ctx.Err() != nil {
			abort = errRexUncertain
		}
		if abort == nil {
			err = op.dispatch(r.rexAttempt)
			if errors.Is(err, errRexNotSent) {
				abort = err
				if !current() {
					abort = stateChanged
				}
			}
		}
		if abort != nil {
			closed := r
			closed.State = "closed"
			return errors.Join(abort, ctx.Err(), s.publish(r, closed))
		}
		changed := !current()
		if changed || err != nil {
			cause := errors.Join(errRexUncertain, errRexLaunchUnknown)
			if changed {
				cause = errors.Join(cause, stateChanged)
			}
			if errors.Is(err, context.DeadlineExceeded) {
				cause = errors.Join(cause, context.DeadlineExceeded)
			}
			return cause
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	e, err := op.inspect(r)
	if !current() {
		return stateChanged
	}
	if errors.Is(err, errLocalRex) {
		return errors.Join(errRexUncertain, errLocalRex)
	}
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
		if !current() {
			return stateChanged
		}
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
		if !current() {
			return stateChanged
		}
		if op.showNote != nil {
			err = op.showNote(r, func() bool {
				now, err := s.read()
				return err == nil && now == r && ctx.Err() == nil && current()
			})
			if !current() {
				return stateChanged
			}
			if err != nil {
				return fmt.Errorf("restore note in verified editor: %w", err)
			}
			e, err = op.inspect(r)
			if !current() {
				return stateChanged
			}
			if err != nil || !e.matches(r) {
				return errRexUncertain
			}
			if now, err := s.read(); err != nil || now != r {
				return errRexRecord
			}
		}
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	requested := false
	if op.selection != nil {
		verify := func() bool {
			e, inspectErr := op.inspect(r)
			now, readErr := s.read()
			return inspectErr == nil && e.matches(r) && readErr == nil && now == r && current()
		}
		requested, err = op.selection.request(ctx, explicitOpen || p.tab == tabOpen, op.instance, r.Owner, verify)
		if requested {
			if !current() || !verify() {
				err = errors.Join(stateChanged, err)
			}
			if err != nil {
				return &rexSelectionError{r.Owner, err}
			}
		} else if !current() {
			return stateChanged
		} else if err != nil {
			return err
		} else if !verify() {
			return errRexUncertain
		}
	}
	if op.ready != nil {
		op.ready(r, requested)
	}
	return nil
}

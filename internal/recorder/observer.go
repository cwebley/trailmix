package recorder

import "time"

const (
	pollInterval = time.Second
	pollDeadline = 2 * time.Second
	staleAfter   = 5 * time.Second
)

// The consumer serializes events. Only the socket exchange runs off-loop.
// now returns monotonic time. Reset on sleep, wake or consumer restart.
type observer struct {
	now            func() time.Time
	generation     *observerGeneration
	sequence       uint64
	started        time.Time
	waiting        bool
	sample         briefStatus
	sampled        time.Time
	lastFailure    briefStatus
	pending        writerIdentity
	delivery       string
	reconciliation string
}

type observerGeneration struct{ marker byte }
type pollRequest struct {
	generation *observerGeneration
	sequence   uint64
}

type stopSelection struct {
	generation *observerGeneration
	writerIdentity
}

func (o *observer) reset() {
	o.generation = new(observerGeneration)
	o.sequence, o.waiting = 0, false
	o.sample = observation("unknown", "awaiting_sample")
	if o.delivery == "pending" {
		o.delivery = "indeterminate"
	}
	if o.pending.valid() {
		o.reconciliation = "unconfirmed"
	}
}

func (o *observer) expire(now time.Time) {
	if o.waiting && now.Sub(o.started) >= pollDeadline {
		o.waiting = false
		o.sample = observation("unreachable", "timeout")
		o.sampled = now
		if o.pending.valid() {
			o.reconciliation = "unconfirmed"
		}
	}
}

func (o *observer) poll() (pollRequest, bool) {
	if o.generation == nil {
		o.reset()
	}
	now := o.now()
	o.expire(now)
	if o.waiting || o.sequence != 0 && now.Sub(o.started) < pollInterval {
		return pollRequest{}, false
	}
	o.sequence++
	o.started, o.waiting = now, true
	return pollRequest{o.generation, o.sequence}, true
}

func (o *observer) receive(req pollRequest, b briefStatus) {
	o.expire(o.now())
	if !o.waiting || req.generation != o.generation || req.sequence != o.sequence {
		return
	}
	o.waiting = false
	// Charge the entire round trip to the sample, never just time since receipt.
	o.sampled = o.started
	if !b.validLive() {
		switch b {
		case observation("idle", "guard_free"), observation("unknown", "unverified_guard"), observation("unknown", "unsupported_recorder"), observation("unreachable", "guard_unavailable"), observation("unreachable", "exchange_failed"):
		default:
			b = observation("unknown", "invalid_reply")
		}
	}
	o.sample = b
	if b.Phase == "failed" {
		o.lastFailure = b
	}
	if !o.pending.valid() {
		return
	}
	switch {
	case b.Phase == "idle" || b.validLive() && b.writerIdentity != o.pending:
		o.reconciliation = "writer_gone_unconfirmed"
	case b.writerIdentity != o.pending || b.Phase == "stale":
		o.reconciliation = "unconfirmed"
	default:
		o.reconciliation = b.Phase
	}
}

// Display confirmed capture seconds only, never advance on a local timer.
func (o *observer) view() (briefStatus, stopSelection) {
	now := o.now()
	o.expire(now)
	b := o.sample
	if b.Version == 0 {
		return observation("unknown", "awaiting_sample"), stopSelection{}
	}
	age := now.Sub(o.sampled)
	if (b.Sample != nil || b.Phase == "idle") && (age < 0 || age >= staleAfter) {
		b.Phase, b.Reason = "stale", "sample_age"
	} else if b.Phase == "recording" && b.Sample.Age+age.Seconds() >= staleAfter.Seconds() {
		b.Phase, b.Reason = "stale", "capture_clock"
	}
	if (b.Phase == "starting" || b.Phase == "recording") && (b.writerIdentity != o.pending || o.delivery == "indeterminate" && o.reconciliation == b.Phase) {
		return b, stopSelection{o.generation, b.writerIdentity}
	}
	return b, stopSelection{}
}

// Only return an exact target to exchangeControl. Never dispatch nil (probe),
// retarget a click, or retry automatically. Invalidate pre-click polls.
func (o *observer) beginStop(clicked stopSelection) (writerIdentity, bool) {
	_, current := o.view()
	if !clicked.valid() || clicked != current {
		return writerIdentity{}, false
	}
	o.pending, o.delivery, o.reconciliation = clicked.writerIdentity, "pending", "unconfirmed"
	o.waiting = false
	return o.pending, true
}

// A timeout is not a refusal. Discard reads started before the result and
// reconcile with the next poll, even when the writer acknowledged the latch.
func (o *observer) stopResult(clicked stopSelection, result controlResult) {
	if clicked.generation != o.generation || clicked.writerIdentity != o.pending || o.delivery != "pending" {
		return
	}
	o.delivery = "indeterminate"
	if result.Result == "accepted" && result.writerIdentity == o.pending {
		o.delivery = "accepted"
	}
	o.generation = new(observerGeneration)
	o.waiting = false
	o.sample = observation("unknown", "awaiting_sample")
	o.reconciliation = "unconfirmed"
}

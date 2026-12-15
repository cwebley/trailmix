# PR 009: Enforce targeted stop in the recorder

Release 2 implementation. [Queue and shared gates](README.md#release-2) | [Milestone](../releases/02-macos-experience.md)

A delayed click for writer A must never stop writer B, even at the same socket path. Start in `internal/recorder/recorder.go` and `client.go`. The existing server decodes only command, ignores extra fields and waits for finished on stop. Adding an ID to that command would let old writers stop unconditionally.

## Contract

- Every writer has a full meeting ID, even without a note. Give each writer a fresh opaque instance ID distinct from that ID. Expose both through a new versioned, read-only live probe. An instance ID binds a request to a writer, not a user permission. Keep the socket private.
- Propose `stop --meeting ID --instance TOKEN` with optional JSON. Require both selectors on this path. Use a **distinct command verb** on the wire. Bound reads and deadlines, reject missing, duplicate, malformed or unsupported control fields before mutation. Never encode a targeted request as legacy stop, even after negotiation.
- Compare both values inside the owning session immediately before accepting stop. Latch once. Acknowledge acceptance separately from finalization. Repeat matching requests may observe the same transition. Report mismatch, unsupported recorder, no verified writer and indeterminate delivery distinctly. Reconcile by fresh identity, never retry via toggle. The existing plain stop contract stays separate.
- No new durable protocol state or GUI. Keep the writer lock, helper shutdown and existing status output. Full startup and navigation contention gates follow in 010. Don't enable observer controls yet.

## Acceptance and rollback

For note-free capture, reject missing and mismatched selectors, then accept the exact pair. Mirror the Release 1 handler in recorder.go: it ignores extra fields, but for any decoded command other than status or stop it returns state "error" with "unknown recorder command" and does not signal capture. Exercise the probe and targeted verb separately against that fake Unix peer. Require unchanged writer state, unsupported_recorder for the known rejection and zero legacy stop verbs. Also simulate a dropped reply or hang after sending control: bound the wait and report indeterminate delivery, never success. Pause after probing A, replace it with B, then deliver A's request, including a reused meeting ID case. B keeps recording. Race duplicate matching stops with the duration limit and disconnect before acknowledgement. Require one helper shutdown and no false completion. Exercise the new client with an old writer and vice versa.

## Implementation closeout

`status --identity` probes the live socket only. `stop --meeting ID --instance TOKEN [--json]` bypasses workspace coordination. Each writer has an in-memory `w-` token with 128 random bits. The wire verbs are `identity.v1` and `stop-targeted.v1`. Each request is one newline-terminated JSON object followed by a write half-close. Requests and replies are capped at 4096 bytes with a two-second client deadline. The session compares both selectors and uses the existing stop latch. Only plain stop waits for finalization.

Fake Unix peers and helpers covered replacement, reused IDs, malformed requests, dropped replies, timeouts, disconnects and concurrent duration and stop requests. Generated skill examples exercised the probe and a rejected stop. Go race tests passed across packages after rerunning navigation with a UTF-8 locale, shell and terminal set in the isolated environment. Vet and module verification passed. No native capture, live providers or desktop trials. PR 010 owns start reservations and navigation contention.

Disable the new client action on incompatibility. Finish an active writer with compatible tools before changing binaries. Never translate a rejected request into plain stop.

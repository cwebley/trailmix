# PR 011: Define fresh observer snapshots and recovery

Proposed Release 2 slice. [Queue and shared gates](README.md#release-2) | [Milestone](../releases/02-macos-experience.md)

After 010, give clients a read-only source of truth. Extend the 009 probe into a versioned brief CLI view and a separately testable observer state model. No native window, timers tied to the desktop or new database.

## Contract

- Propose `status --brief --json`. Return only the data clients need: capability version, both writer and meeting identities for every verified live writer, including note-free capture, lifecycle phase, elapsed capture time, track and transcription health, and freshness or reason codes. Exclude notes, titles, paths, provider messages and credentials. Keep v1 status and the tmux indicator independent.
- Audit disk fallback first. Do not call repair, create locks, clear tmux flags or launch helpers. Separate proven idle from unreachable, starting, recording, stopping, finalizing, failed, stale and unknown. Require positive evidence for idle. A missing socket alone proves nothing. Keep historical failure separate from live state.
- Specify bounded polling, deadline, staleness threshold and monotonic sample age in tests. Order responses by observer generation and request sequence. Anchor elapsed display to confirmed capture time, not wall time since process launch. Freeze stale clocks. On sleep, restart, malformed reply or replacement invalidate control until fresh identity arrives.
- Bind pending Stop to the displayed pair. On timeout reconcile that pair, not the next writer. Never infer successful final persistence from disappearance. Unsupported control remains disabled.

## Acceptance and rollback

Feed a fake clock and scripted socket through startup, drain, final save failure, timeout, wake, restart and out-of-order replies. Include a failed prior recording beside a healthy new one. Assert no disk writes, provider or workspace calls, no advancing stale timer and no stale command dispatch. Test concurrent clients and a slow reader without delaying stop.

Disable polling and the brief consumer independently. Leave 009 control, ordinary CLI status and tmux usable.

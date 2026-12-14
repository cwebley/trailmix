# Reliable stop and quick recording

## Shipped baseline

`Run` holds `workspace.lock` through navigation. The recorder separately holds its writer lock and closes the helper control pipe to stop. `session.stopRecording` uses `sync.Once`, but the socket stop request does not carry the expected meeting ID.

## Approved direction

Separate lifecycle coordination from potentially slow navigation.

Explicit stop must not wait for desktop focus, editor startup, workspace discovery or provider setup.

Preserve:

- Recorder writer exclusivity.
- Concurrent-start deduplication.
- Startup and shutdown transition handling.
- Recorder identity checks.
- Existing recap and retry locking guarantees.
- Capture finalization and transcription drain ordering.

Introduce recorder-enforced identity-targeted stop.

A stale observer must be unable to stop a newer recording.

If an older recorder cannot enforce the identity condition, fail safely rather than silently sending an untargeted stop.

Distinguish:

- Stop accepted.
- Capture finalized.
- Transcription draining.
- Final status persisted.

A response timeout requires status reconciliation, not another toggle.

## Quick recording

`trailmix quick` is a proposed capture-first meeting operation.

It should:

- Create an ordinary untitled meeting.
- Begin recording promptly.
- Avoid requiring workspace availability before capture.
- Respect configured provider authorization.
- Never automatically choose a scheduled meeting.
- Leave an active recording running if invoked redundantly.
- Retain a normal meeting association for later organization.

This is distinct from existing low-level `trailmix record`, which supports capture without a workspace note.

## Proposed control sequence

1. Reserve a start under short coordination. Publish a stable meeting and attempt identity before handing off. Reject conflicting reservations. Do not hold this section across external work.
2. The writer claims exclusivity and confirms its identity. Permit stop while starting. Reconcile a pending stop before accepting a late startup completion.
3. Navigate separately with a deadline. A late callback must match the current intent. Never create a second editor or revive a stopped recording.
4. Compare the expected ID inside the recorder immediately before signaling stop. Include an instance token if IDs can be reused. An earlier client-side status check alone races with replacement. Repeat matching requests may report the same transition.
5. Close the helper pipe, await native finalization, freeze capture health, drain transcription, persist terminal status and attempt export. Persist any export warning separately. Keep detached recap work after writer release. An unavailable observer cannot block this path.

The exact socket version and deadlines are proposals. Test with barriers rather than relying on sleep: hold navigation, request stop, require acceptance before releasing navigation. Then replace the writer and deliver a delayed old request. Neither an unsupported peer nor the replacement may receive an unconditional stop.

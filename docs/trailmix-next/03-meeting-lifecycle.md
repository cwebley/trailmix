# Meeting lifecycle and preparation

## Shipped baseline

`newNote` in `internal/recorder/workspace.go` writes a marked file and association before the detached recorder adds `directory`. There is no intentional preparation flag. `StartedAt` on that association is not a native audio timestamp.

## Approved direction

Support meeting creation without recording.

Proposed commands:

```sh
trailmix new "Engineering planning"
trailmix new "Engineering planning" --date tomorrow
trailmix new "Engineering planning" --date tomorrow --time 10:00
trailmix new "Engineering planning" --date 2026-10-12 --time 10:00 --duration 45m
```

Support explicitly supplied agenda content, potentially through `--agenda-stdin`.

Prepared meetings should:

- Receive stable meeting IDs.
- Use normal note markers.
- Support existing templates.
- Be discoverable immediately.
- Remain usable without a recording.
- Permit preparation across days and reboots.
- Not trigger transcription, recap generation or hosted activity.

Separate these concepts in the data model:

- Creation time.
- Scheduled start.
- Scheduled end.
- Schedule timezone.
- Recording launch time.
- Actual capture clock origin.
- Recording completion time.
- Optional external calendar occurrence.
- Descriptive meeting title.
- Physical note location.

Scheduled times do not restrict actual recording.

A meeting scheduled tomorrow may be recorded today using its existing prepared note.

Preparing or rescheduling a meeting must not reset the capture clock or change evidence timestamps.

Initially retain one recording per meeting. Multiple recording segments are deferred.

## Note location

Create prepared notes under the intended meeting date when known.

Allow scheduled metadata to change independently of physical file location.

Never automatically move an open note.

Provide a guarded file reorganization operation after editor closure, preserving sidecars, associations, citations and rollback guarantees.

## Meeting association corrections

Distinguish:

- Rescheduling a prepared meeting.
- Linking an existing recording to an external calendar event.
- Combining a prepared note and an independently created recording.

The third requires a deliberate migration/merge transaction and is deferred beyond initial prepared-meeting support.

Do not destructively rewrite recording identities or discard either set of notes.

## Agenda interpretation

The assistant must distinguish preparation and planned talking points from actual meeting evidence.

A prepared statement such as "Ask if Friday is possible" is not evidence that anyone agreed to Friday.

Potential future recap feature: talking points not covered, qualified appropriately when evidence is incomplete.

## Proposed state model

| Situation | What to show | Allowed next action |
|---|---|---|
| Explicitly prepared, no capture intent | Not recorded | Edit, reschedule or explicitly start |
| Legacy association, empty directory field | Recording relationship unknown | Inspect, never assume safe to attach |
| Start reserved, no confirmation | Starting or unresolved | Reconcile the same attempt |
| Recording directory expected but absent | Recording missing | Preserve note and report loss |
| Live writer confirms recording | Recording and capture elapsed | Reopen or request stop |
| Only saved nonterminal snapshot | Last observed state, liveness unknown | Reconcile before acting |
| Finalized, failed or interrupted | Outcome plus independent transcript health | Inspect available evidence |

Proposed private metadata records intent and its version explicitly. A start reservation supersedes preparation for display. A failed launch with uncertain writes is not a fresh prepared meeting. Never reassign a recording on a title or time match.

For example, a note prepared Monday for Wednesday can be rescheduled for Thursday and recorded Tuesday. Keep Wednesday's file path until an explicit reorganization. Show Thursday in upcoming views while still pending. Timestamp zero comes from Tuesday's capture, never from the calendar. Once recorded, don't offer it as another pending start.

# PR 003: Prepared meetings and scheduling

Prepare tomorrow's talking points now. Extract creation from `workspace.go:newNote` without changing existing start behavior.

## Proposed scope

Add `new`, optional agenda stdin, `meetings upcoming` and `meetings reschedule ID`. Specify versioned preparation intent and schedule fields first. Never set a recording pointer solely for preparation. Split guarded reorganize preview and apply into a follow-up under `title_test.go` protections. No recording, calendar sync or merge.

## Private writer contract

Keep `prepared/ID.json` separate from legacy `meetings/`. Version 1 has an exact canonical JSON encoding, full ID, creation instant, title, original note date and path, request and initial Markdown SHA-256 digests, and explicit pending or prepared intent. No recording directory or launch time. The optional schedule holds a date, optional IANA zone and normalized start and end with offsets. A floating date has no instant. Rescheduling replaces the whole schedule, never the original date. Reject unknown formats and conflicting claims. Older commands cannot resolve this namespace. Do not downgrade writers against this home.

Serialize preparation writers independently of stop. Publish pending before exclusive note creation. Retry the same ID and inputs to finish only a missing or byte-identical pending note. Never rewrite a completed note on replay. Expose incomplete intent as an issue, not as permission to record.

## Failure and acceptance tests

Reserve ID and exclusive path, reconcile incomplete creation without overwriting. Test collisions, duplicate requests, interruption after file creation, date-only, timezone ambiguity, reschedule while open, unchanged markers and templates. Never send agendas.

## Rollback and contract updates

Keep Markdown readable. Preserve schedule and pending intent on rollback. Block unsafe older writers. Mark creation and reschedule as local mutations.

See [design](../03-meeting-lifecycle.md) and [shared completion criteria](README.md).

## Local closeout

Implemented local creation, optional agenda input, retry by ID, metadata discovery and schedule replacement. README examples and CLI tests describe operation effects until PR 008. No recording selection, reorganization, calendar or merge.

Passed `make test`, `go vet ./...`, `go mod verify` and focused preparation, schedule and catalog tests. Synthetic interruption and file replacement tests don't simulate power loss. No live capture, desktop, provider or downgrade trial. Roll back by disabling these writes, retaining Markdown and the entire private home with a compatible reader. PR 004 must reserve start intent before exposing a prepared meeting to recording writers.

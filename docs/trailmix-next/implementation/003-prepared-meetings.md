# PR 003: Prepared meetings and scheduling

Prepare tomorrow's talking points now. Extract creation from `workspace.go:newNote` without changing existing start behavior.

## Proposed scope

Add `new`, optional agenda stdin, `meetings upcoming` and `meetings reschedule ID`. Specify versioned preparation intent and schedule fields first. Never set a recording pointer solely for preparation. Split guarded reorganize preview and apply into a follow-up under `title_test.go` protections. No recording, calendar sync or merge.

## Failure and acceptance tests

Reserve ID and exclusive path, reconcile incomplete creation without overwriting. Test collisions, duplicate requests, interruption after file creation, date-only, timezone ambiguity, reschedule while open, unchanged markers and templates. Never send agendas.

## Rollback and contract updates

Keep Markdown readable. Preserve schedule and pending intent on rollback. Block unsafe older writers. Mark creation and reschedule as local mutations.

See [design](../03-meeting-lifecycle.md) and [shared completion criteria](README.md).

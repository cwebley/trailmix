# PR 005: Quick recording

Start an impromptu meeting when the editor is unavailable. Today `workspace.go` preflights navigation first and low-level `record` has no workspace note.

## Proposed scope

Add `quick` as an explicit untitled association plus capture. Reuse start coordination. Avoid workspace preflight on the capture path. Do not select upcoming events or toggle. Keep low-level semantics unchanged.

## Failure and acceptance tests

Race quick with quick, prepared start and an active note-free recording. Assert one writer, no extra note on a redundant request, no stop, and a discoverable retained note on failed launch. Verify configured transfer policy with fakes only.

## Rollback and contract updates

Reuse ordinary associations. Disable the entry point without touching history. Explain effects and timeout reconciliation in skill examples.

See [design](../06-recording-and-control.md) and [shared completion criteria](README.md).

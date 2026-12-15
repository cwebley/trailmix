# PR 005: Quick recording

Start an impromptu meeting when the editor is unavailable. Today `workspace.go` preflights navigation first and low-level `record` has no workspace note.

## Proposed scope

Add `quick` as an explicit untitled association plus capture. Reuse start coordination. Avoid workspace preflight on the capture path. Do not select upcoming events or toggle. Keep low-level semantics unchanged.

## Failure and acceptance tests

Race quick with quick, prepared start and an active note-free recording. Assert one writer, no extra note on a redundant request, no stop, and a discoverable retained note on failed launch. Verify configured transfer policy with fakes only.

## Rollback and contract updates

Reuse ordinary associations. Disable the entry point without touching history. Explain effects and timeout reconciliation in skill examples.

## Local implementation closeout

`trailmix quick` writes an ordinary untitled note and starts configured transcription without editor preflight or navigation. It rejects an active writer without allocating a note and releases lifecycle coordination before waiting for capture permission. No changes to low-level recording, scheduling or provider selection.

Agent example: after approval for local writes, capture and potentially paid audio transcription and automatic recap transfers, run `trailmix quick`. Only `recording` confirms capture. On timeout compare `trailmix status` with the meeting ID and use `trailmix meetings list` to find a retained note. Never toggle or retry blindly.

Passed isolated `go test -race ./...` with a UTF-8 locale, five repeated race runs of quick and prepared CLI tests, `go vet ./...` and `go mod verify`. Fixtures cover conflicting starts, stop during permission wait, saved Deepgram intent, disabled recap and failed launch. No live capture, desktop, provider or billing trials. Disable the command to roll back and keep ordinary notes and associations. PR 006 is the next gate.

See [design](../06-recording-and-control.md) and [shared completion criteria](README.md).

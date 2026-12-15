# PR 004: Record a prepared meeting

Use yesterday's prepared note for an early call. Follow `workspace.go:workspace` and `recorder.go:serveWithRecordingWriter`.

## Proposed scope

Add `start --meeting ID`. Recheck preparation, sole marker, path, writer and recording intent. Pass the existing ID into a fresh recording directory. Keep launch and capture clocks independent of schedule. Do not allocate another note or attach an unrelated recording.

## Failure and acceptance tests

Serialize reservations. Same active ID reconciles, another ID conflicts. On uncertain startup inspect status before retry. Test simultaneous starts, low-level capture, stale intent, delayed permission, editor failure, stop during startup and attempts to record twice. Fake all capture, transcription and automatic recap work.

## Rollback and contract updates

Disable new starts without deleting notes or evidence. Document recording, configured transfers and possible charges. Preserve one-recording constraint and original pins.

## Local implementation

`start --meeting ID` uses the saved note, original date and full ID. The preparation writer replaces canonical v1 prepared intent with v2 reserved intent and a random attempt ID before launch. The recorder checks the handoff digest and marker under the writer lock. Only a fresh `recordings/ATTEMPT` directory and an exclusively published matching workspace association can complete that handoff. Keep both records. A reservation without an association shows as unresolved, never upcoming. No automatic recovery, reassignment or second attempt.

Treat this as recording, local writes, navigation and possible paid transfers of audio for transcription and content for automatic recap. Compare `status` with the requested ID after uncertainty. Use `open` for editor recovery, not another start. Explicit stop need not wait for prepared capture permission or editor startup. The broader control redesign and targeted stop remain separate.

Passed isolated `go test -race ./...`, five race runs of prepared starts and degraded transcription, `go vet ./...` and `go mod verify`. The existing degraded capture test now waits for progress before checking both tracks. Synthetic helpers cover delayed permission, concurrent starts, stop, editor failure and stale intent. No live desktop, native capture, provider, downgrade or power-loss trial. Disable new starts to roll back. Retain the private home and Markdown with a v2-aware reader. PR 005 is the next gate, not part of this change.

See [design](../06-recording-and-control.md) and [shared completion criteria](README.md).

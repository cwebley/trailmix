# PR 004: Record a prepared meeting

Use yesterday's prepared note for an early call. Follow `workspace.go:workspace` and `recorder.go:serveWithRecordingWriter`.

## Proposed scope

Add `start --meeting ID`. Recheck preparation, sole marker, path, writer and recording intent. Pass the existing ID into a fresh recording directory. Keep launch and capture clocks independent of schedule. Do not allocate another note or attach an unrelated recording.

## Failure and acceptance tests

Serialize reservations. Same active ID reconciles, another ID conflicts. On uncertain startup inspect status before retry. Test simultaneous starts, low-level capture, stale intent, delayed permission, editor failure, stop during startup and attempts to record twice. Fake all capture, transcription and automatic recap work.

## Rollback and contract updates

Disable new starts without deleting notes or evidence. Document recording, configured transfers and possible charges. Preserve one-recording constraint and original pins.

See [design](../06-recording-and-control.md) and [shared completion criteria](README.md).

# PR 015: Connect explicit meeting actions to the launcher

Proposed Release 2 slice. [Queue and shared gates](README.md#release-2) | [Milestone](../releases/02-macos-experience.md)

Use the 014 selection state and existing CLI contracts. No new scheduling store, calendar integration, provider fallback or global bindings. Offer equivalent noninteractive operations before enabling each action.

## Contract

- Provide separate Prepare, Open, Record this meeting, Quick recording and Stop actions. Distinguish the current writer from upcoming and historical rows. Selecting a row, reopening the launcher or pressing Enter on an initial selection must never start or stop. Keep Stop explicit and bound to the observed pair.
- Prepare through the existing creation and request-ID flow. Show date, zone, time and duration before writing. Reject ambiguous times and preserve pending requests. Treat agendas as content, not command arguments. Don't turn a scheduled time into an automatic start.
- Before recording disclose local writes, microphone and system capture, configured transcription destination and possible downstream recap transfers and charges. If required settings are unresolved, block submission. Revalidate exact ID, schedule and eligibility. Quick never reuses a preparation. With an active writer, including note-free capture, report recording_conflict and leave it running without creating a meeting. Never replace a failed prepared start with quick.
- Debounce repeat actions while in flight. Keep control responsive. Only a confirmed recording is success. After timeout or navigation failure reconcile status and meeting identity. Show unresolved reservations and recovery, not a blind retry. Report failures visibly without exposing raw provider text.

## Acceptance and rollback

With a fake dispatcher assert exact argv and effects for each action, including titles with shell characters. Race reschedule, midnight, a second client starting, stale stop, repeated keys, vanished notes and delayed acknowledgement. Exercise a prepared meeting with no recording and low-level capture without a note. Invoke Quick with an active writer and assert unchanged writer identity, no second start, no new note and no reservation. Verify no unintended CLI calls and no live provider, editor or audio.

Disable actions separately from browsing. Keep pending notes and reservations, recover through the compatible CLI and never stop a writer on panel close.

## Local closeout

Added separate keyboard actions with confirmation, request IDs and agenda stdin, and targeted Stop through the observer. A private CLI wrapper checks the displayed backend and prepared revision inside the existing start paths. The panel compares the launch receipt with a fresh writer sample, including after command failure. A 45-second foreground timeout never sends Stop. No new persistent store.

Passed the universal launcher build, `make test-launcher test-menu`, `go test -race ./...` and diff checks with synthetic fixtures. No live AppKit, permissions, provider, capture, editor or shortcut trial. Quit and restart with `TRAILMIX_DISABLE_LAUNCHER_ACTIONS=1` for browsing and Open only. Keep notes and reservations. Recover through the compatible CLI with the original request ID or inspect status and the exact meeting before further action. PR 016 is the next gate. External launcher qualification still needs separate approval.

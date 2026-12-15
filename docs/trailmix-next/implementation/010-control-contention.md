# PR 010: Keep stop independent of startup and navigation

Release 2 slice. [Queue and shared gates](README.md#release-2) | [Milestone](../releases/02-macos-experience.md)

Build on 009. Trace `Run`, `statusCommand`, workspace start and toggle, prepared start, quick, low-level record and the detached writer. Historical open already bypasses the lifecycle lock. Don't assume all open paths do. Prove stop acceptance independently of desktop and provider latency.

## Contract

- Route explicit stop directly to recorder control, without workspace.lock, navigation, editor preflight, focus, settings discovery or provider setup. Keep plain stop's completion semantics. Do not replay an unbound stop across a socket replacement. Toggle remains a separate serialized decision, never a recovery action.
- Coordinate start intent and writer handoff under short exclusion. Keep one owner, unique note creation and existing prepared reservations. Bind intent to the proposed attempt and acknowledge ownership before releasing coordination. Don't hold a lifecycle lock around external work. Before handoff, bind plain stop to the exact reserved attempt under the same coordination. Cancel that attempt before capture can begin. Confirm cancellation before reporting it. If the writer already took over, direct stop only to that writer. If ownership or cancellation is uncertain, exit 1 with empty stdout and a recorder_transition diagnostic on stderr directing the caller to check status. Never queue an unbound stop for the next writer. Keep the existing v1 result shape and exit behavior for completed requests and the existing idle behavior when no start is pending.
- Make control available while starting, before slow setup. Honor a latched stop before helper launch and on late readiness. Close the helper pipe promptly if already launched. Bound navigation separately, revalidate intent before follow-up work and ignore stale callbacks. Preserve editor reuse, title safety, retry and recap exclusion. Don't kill user editors.
- Distinguish accepted, capture finalized, transcription draining and final persistence. Preserve frozen capture health, export warnings and detached recap after writer release. Slow or disconnected clients must not pin shutdown indefinitely. New persistent coordination would require a separate compatibility and recovery review first.

## Acceptance and rollback

Use barriers at preflight, handoff, helper readiness, provider setup, tmux, editor and focus. At the pre-handoff barrier run plain stop and require confirmed cancellation, no capture on late readiness and no signal to a subsequent attempt. Inject uncertain ownership and check the transition error and empty stdout. Compare completed and idle output with Release 1 fixtures. Withhold each dependency and require an observable stop decision before release. For an owned writer require acceptance and helper shutdown independent of the barrier. Release late successes and verify no resurrection, second editor or new note. Race two starts, stop, title and retry. Inject failed final save, stalled drain and export failure. Verify order and run existing private workspace tests under the race detector.

On regression block dependent UI work. Keep targeted validation, drain the writer and restore the last compatible lifecycle implementation while idle. Never remove prepared reservations.

## Local closeout

The detached writer now acknowledges ownership before preflight. Plain stop can cancel that pending attempt. Navigation checks the live recording between commands. No new persistent coordination.

Passed `go test -race ./...`, including private tmux and Neovim, `go vet ./...`, `go mod verify` and `git diff --check`. Synthetic capture and providers only. No live Mac qualification. Use the idle rollback above. PR 011 observer state waits for approval.

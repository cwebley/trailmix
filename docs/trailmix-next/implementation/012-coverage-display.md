# PR 012: Explain audio and transcription health consistently

Proposed Release 2 slice. [Queue and shared gates](README.md#release-2) | [Milestone](../releases/02-macos-experience.md)

Use 011 snapshots and Release 1's `internal/recorder/coverage.go` assessment. Define a shared display contract for the menu, launcher and Neovim health detail. Keep the CLI coverage view as a cross-check. Don't create a second loss estimator or change transcription, recap generation or saved evidence.

## Contract

- Separate capture outcome from transcription of surviving audio. Show track, phase, reason, known duration and location on demand. Distinguish unavailable telemetry from zero. Show activity and degradation together when both are true.
- Preserve half-open ranges, union within a track and kind, and never sum parallel tracks as elapsed time. Don't place uncertain bytes on a timeline. Keep provisional, textless final, unsubmitted and unfinalized evidence distinct. A clock jump alone has no measured loss duration.
- Use short text labels as well as color. Keep small unresolved tails visible in detail without overwhelming the summary. Document proposed severity boundaries against fixtures before adopting them. Don't promise accuracy or infer silence. If evidence is stale, label that before describing its last known health.

## Acceptance and rollback

Render shared golden fixtures in CLI, headless editor and the model consumed by the future menu. Compare a 0.9 second tail, long middle gap, overlapping intervals, missing system telemetry, dropped microphone, pending submissions and a successful replay after truncated capture. Verify old JSON consumers and no write to historical fixtures.

Revert presentation independently. Keep raw detail, failure visibility and recorder control. No schema downgrade or evidence rewrite.

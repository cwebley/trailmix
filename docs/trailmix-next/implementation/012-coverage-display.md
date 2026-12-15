# PR 012: Explain audio and transcription health consistently

Proposed Release 2 slice. [Queue and shared gates](README.md#release-2) | [Milestone](../releases/02-macos-experience.md)

Use 011 snapshots and Release 1's `internal/recorder/coverage.go` assessment. Define a shared display contract for the menu, launcher and Neovim health detail. Keep the CLI coverage view as a cross-check. Don't create a second loss estimator or change transcription, recap generation or saved evidence.

## Contract

- Separate capture outcome from transcription of surviving audio. Show track, phase, reason, known duration and location on demand. Distinguish unavailable telemetry from zero. Show activity and degradation together when both are true.
- Preserve half-open ranges, union within a track and kind, and never sum parallel tracks as elapsed time. Don't place uncertain bytes on a timeline. Keep provisional, textless final, unsubmitted and unfinalized evidence distinct. A clock jump alone has no measured loss duration.
- Use short text labels as well as color. Keep small unresolved tails visible in detail without overwhelming the summary. Document proposed severity boundaries against fixtures before adopting them. Don't promise accuracy or infer silence. If evidence is stale, label that before describing its last known health.

## Display boundaries

Treat one merged unfinalized suffix of at most 1 second per track as a short tail. The 0.9 second and 1 second fixtures get a quiet text notice. A 1.01 second tail, even a short interior gap, multiple ranges or any unsubmitted suffix gets a warning. Keep the reported phase even for a short tail. Never mute errors, capture warnings, missing telemetry, clock jumps or uncertain submissions. Provisional text during streaming is activity, not a final. These are display choices, not estimates of lost speech.

## Acceptance and rollback

Render shared golden fixtures in CLI, headless editor and the model consumed by the future menu. Compare a 0.9 second tail, long middle gap, overlapping intervals, missing system telemetry, dropped microphone, pending submissions and a successful replay after truncated capture. Verify old JSON consumers and no write to historical fixtures.

Revert presentation independently. Keep raw detail, failure visibility and recorder control. No schema downgrade or evidence rewrite.

## Local closeout

The Go model renders the current 011 observer view and saved coverage separately. The brief wire format stays unchanged. Human coverage and the optional v1 JSON health_display use the same labels as Neovim. Only the transcript view can check for pending IDs already finalized. Older snapshots retain the editor's previous rendering. Saved activity is unverified. The catalog flags newer session track errors separately from published counters and gives recovered status precedence. The transcript display takes replay status from the same read as the passages, even when the original session error has a later timestamp. Twenty-nine CLI and editor fixtures cover cases including replay and explicit zero, omitted, null and absent track boundaries in raw and cached telemetry. The display marks mixed activity unverified, distinguishes absent final counters from measured zeros and keeps cached buffer warnings. Plain transcript output uses the shared summary and merged interval details. Invalid transcript counters warn without hiding passages. Interrupted previews are labeled last saved. Neovim retains passages when interrupted status has no track map. Missing pending endpoints warn rather than creating a short tail. A failed session after a stopped capture keeps a separate persistence warning. Catalog JSON omits unknown track names. The editor still rejects unsupported raw capture tracks. Additional checks cover session-only errors, invalid final counts, missing ledgers, accounting-only tracks and stale provisional text while following. Other checks cover fractional thresholds, an abandoned writer and stale health at the top of a scrolled window through timeout and recovery.

Passed isolated CLI and headless Neovim fixtures, `go test -race ./...`, `go vet ./...`, `go mod verify`, `make test-neovim` and `git diff --check`. The first isolated navigation run failed to obtain a tmux target. The private tmux tests and full suite passed with an explicit shell, user, locale and terminal. No live capture, provider, native UI or desktop tests. Revert the display and return to raw coverage and the legacy editor renderer without touching evidence or stop. Next gate is 013, the menu observer.

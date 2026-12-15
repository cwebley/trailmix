# PR 013: Add the optional macOS menu bar observer

Proposed Release 2 slice. [Queue and shared gates](README.md#release-2) | [Milestone](../releases/02-macos-experience.md)

Consume 011 and 012. Build a single optional native observer with a clickable menu. No required daemon, startup item, global shortcut or automatic recording. Choose packaging and minimum OS support against the build and distribution targets before committing to a toolkit. Don't install anything during development.

## Contract

- Start, quit, hide and restart independently of capture. Scope the instance to the intended user and TrailMix home. Reject ambiguous targets. Reconnect from a fresh snapshot. Keep the persistent label private: state, elapsed capture time and health only. Use accessible text for stale, failure and unknown.
- On expansion show phase, both track summaries, transcription, recent and upcoming meetings, and bounded redacted diagnostics. Load lists independently of live control. Partial or slow history must not block Stop. No automatic doctor, permission request, transcript read or provider probe.
- Offer Open notes through exact-ID navigation where available. Provide explicit targeted Stop for a fresh supported writer including capture without a note. Disable it on uncertainty. Preserve the clicked identity across refresh. Show acceptance separately from final completion. Never use toggle. Expose launcher entry only when available.

## Acceptance and rollback

Build the native target without launching it. Drive menu actions with injected snapshots, fake CLI and blocked list or navigation. Verify keyboard accessibility in the model, redaction, stale click rejection after replacement, duplicate launch, observer crash and reconnection mid-recording. Check that the writer survives and the tmux indicator still works. Reserve actual menu placement, accessibility and permission attribution for approved trials.

Disable the menu without stopping capture or disabling CLI access. Keep the observer model usable without a menu for 014.

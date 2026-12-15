# Implementation queue

## Release 1

| PR | Objective |
|---|---|
| 001 | [Read-only meeting catalog](001-meeting-catalog.md) |
| 002 | [Shared coverage assessment](002-coverage-assessment.md) |
| 003 | [Prepared meetings and scheduling](003-prepared-meetings.md) |
| 004 | [Record against prepared meeting](004-record-prepared-meeting.md) |
| 005 | [Impromptu quick recording](005-quick-recording.md) |
| 006 | [Historical open, picker and recap restoration](006-meeting-picker-and-recaps.md) |
| 007 | [Usage reporting](007-usage-reporting.md) |
| 008 | [Consolidate versioned CLI skill and operation manifest](008-cli-skill.md) |

Update relevant skill documentation incrementally rather than waiting until PR 008.

Split PRs further where necessary to preserve reviewability.

Reliable baseline start/stop behavior applies to every PR. Release 2's broader lifecycle work is not permission to introduce new stop contention earlier.

## Release 2

These are proposed slices, not shipped commands. Start with 009 on the verified predecessor per the [Git runbook](../git-workflow.md). Follow the [handoff](../HANDOFF.md) for each slice. Each row depends on the preceding row. Stop at its review gate. None of these specs authorizes a live trial.

| PR | Objective |
|---|---|
| 009 | [Enforce targeted stop in the recorder](009-targeted-stop.md) |
| 010 | [Keep stop independent of startup and navigation](010-control-contention.md) |
| 011 | [Define fresh observer snapshots and recovery](011-observer-state.md) |
| 012 | [Explain audio and transcription health consistently](012-coverage-display.md) |
| 013 | [Add the optional macOS menu bar observer](013-menu-observer.md) |
| 014 | [Build keyboard selection and safe launcher activation](014-meeting-launcher.md) |
| 015 | [Connect explicit meeting actions to the launcher](015-launcher-actions.md) |
| 016 | [Document optional external shortcuts and qualify Release 2](016-external-launchers.md) |

### Shared gates

Use [recorder control](../06-recording-and-control.md), [macOS behavior](../07-macos-experience.md), [coverage](../10-coverage-and-health.md) and the [CLI contract](../04-cli-contract.md) alongside each spec. Check the current code against earlier design snapshots. Release 1 already ships quick, prepared starts, historical open, coverage and the generated skill.

Keep observer reads separate from control. Only the writer can accept stop. A failed read never proves idle. No fallback to untargeted stop, another meeting, provider or workspace. Preserve capture without notes and the existing tmux display. Native Rex support belongs to Release 3.

Use fake time, scripted sockets, injected execution and transports, synthetic histories and isolated editor fixtures. Include failure and cancellation assertions, forbidden side effects and mixed-version checks. Compile native code without driving the desktop. Decide wire versions, concrete deadlines, packaging, IPC and display thresholds in their owning slices before coding against them. Split any new persistent writer into its own migration and recovery gate.

## Review rules for every slice

These are proposed contracts, not implemented flags. Use the [test isolation rules](../16-testing-and-qualification.md) and [migration gates](../15-data-migration-and-rollback.md) for each change. No live desktop or provider tests. Treat a new persistent writer as a separate review gate. Check timeouts, concurrent replacement, partial failure and unchanged historical fixtures. Keep unrelated commands and v1 output stable.

Each slice is done only after its acceptance examples pass, failure effects are checked, rollback is documented and CLI help, shipped README and skill operation examples agree with actual behavior. Check generated Markdown and JSON examples and effect classifications against the operation contract tests. Do not expose planned operations in installed help.

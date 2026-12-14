# Release 1 implementation queue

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

## Review rules for every slice

These are proposed contracts, not implemented flags. Use the [test isolation rules](../16-testing-and-qualification.md) and [migration gates](../15-data-migration-and-rollback.md) for each change. No live desktop or provider tests. Treat a new persistent writer as a separate review gate. Check timeouts, concurrent replacement, partial failure and unchanged historical fixtures. Keep unrelated commands and v1 output stable.

Each slice is done only after its acceptance examples pass, failure effects are checked, rollback is documented and CLI help, shipped README and skill operation examples agree with actual behavior. Until the generator exists, maintain examples and effect classifications alongside contract tests. Do not expose planned operations in installed help.

# PR 002: Shared coverage assessment

Explain why a useful transcript still carries a warning. Start with `recap.go:recapCoverage`, `health.go` and `internal/transcription/store.go`.

## Proposed scope

Project per-track facts into `meetings show ID --coverage`. Share a pure assessor with recap and Ask, then client renderers. Do not change finalization, retry or prices.

## Failure and acceptance tests

Read one consistent revision. Mark races unknown. No writes or provider calls for inspection. Test a textless final, 0.9s tail, long gap, missing track, provisional text and failed capture with complete transcript. Preserve `health_test.go` and `recap_test.go` warnings.

## Rollback and contract updates

No new state. Revert presentation without losing interval facts. Document metadata inspection, not an accuracy score.

See [design](../10-coverage-and-health.md) and [shared completion criteria](README.md).

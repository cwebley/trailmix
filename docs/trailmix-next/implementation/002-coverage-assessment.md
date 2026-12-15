# PR 002: Shared coverage assessment

Explain why a useful transcript still carries a warning. Start with `recap.go:recapCoverage`, `health.go` and `internal/transcription/store.go`.

## Proposed scope

Project per-track facts into `meetings show ID --coverage`. Share a pure assessor with recap and Ask, then client renderers. Do not change finalization, retry or prices.

## Failure and acceptance tests

Read one consistent revision. Mark races unknown. No writes or provider calls for inspection. Test a textless final, 0.9s tail, long gap, missing track, provisional text and failed capture with complete transcript. Preserve `health_test.go` and `recap_test.go` warnings.

## Rollback and contract updates

No new state. Revert presentation without losing interval facts. Document metadata inspection, not an accuracy score.

See [design](../10-coverage-and-health.md) and [shared completion criteria](README.md).

## Local closeout

Implemented metadata-only `meetings show ID --coverage [--json]`. The CLI contract test exercises both forms under the catalog read restrictions. Recaps and Ask use the same assessment. The catalog reports saved counters, not verified passage availability. Clock discontinuities do not establish lost duration. Older snapshots without buffer telemetry retain unknown bounds.

Passed isolated race-enabled catalog, coverage, capture health, Ask CLI and selected recap tests, plus `go vet ./...`, `go mod verify` and `git diff --check`. No full suite, live integrations or editor trials. No new writer or migration. Use the previous binary to roll back. PR 003 needs a separate start request.

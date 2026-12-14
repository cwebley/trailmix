# PR 007: Usage reporting

Inspect yesterday's spend without a key. Start with `internal/transcription/usage.go` and `usage_test.go`.

## Proposed scope

Add `usage --meeting ID` and `usage --since 30d` with a labeled date basis. Project validated attempts and known subtotals plus exclusions. No balance lookup, ledger repair or new telemetry.

## Failure and acceptance tests

Deduplicate attempts by recording and attempt identity, not title. Test concurrent ledger replacement, crash reservation, full replay, missing rates, partial legacy history and corrupt counters. No prompt content or account calls.

## Rollback and contract updates

Read-only. Drop the view without changing ledgers. Document uncertainty, replay units and undated attempts.

See [design](../11-usage-and-pricing.md) and [shared completion criteria](README.md).

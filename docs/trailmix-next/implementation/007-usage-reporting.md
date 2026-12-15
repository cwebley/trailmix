# PR 007: Usage reporting

Inspect yesterday's spend without a key. Start with `internal/transcription/usage.go` and `usage_test.go`.

## Proposed scope

Add `usage --meeting ID` and `usage --since 30d` with a labeled date basis. Project validated attempts and known subtotals plus exclusions. No balance lookup, ledger repair or new telemetry.

## Failure and acceptance tests

Deduplicate attempts by recording and attempt identity, not title. Test concurrent ledger replacement, crash reservation, full replay, missing rates, partial legacy history and corrupt counters. No prompt content or account calls.

## Rollback and contract updates

Read-only. Drop the view without changing ledgers. Document uncertainty, replay units and undated attempts.

See [design](../11-usage-and-pricing.md) and [shared completion criteria](README.md).

## Local implementation closeout

`usage --meeting ID` and `usage --since 30d` read catalog-linked ledgers. Both support text and v1 JSON. The window uses saved meeting dates. Each validated snapshot separates local writes from uncertain reservations and excludes legacy imports from the compiled-rate estimate. No new writer or migration. Remove the command and projection to roll back.

Focused race tests passed for usage, catalog, damaged evidence accounting, intent checks and fake-helper start/stop. The sandboxed CLI checks deny network, child processes, fixture writes and private content reads. `go vet` passed for recorder and transcription. No live integrations, tariff verification or full suite. Historical prices, attempt dates and assistant usage remain unknown. PR 008 can document the two metadata-only variants from the README and CLI tests.

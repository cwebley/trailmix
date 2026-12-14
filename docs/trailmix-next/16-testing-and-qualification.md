# Testing requirements

## Shipped baseline

The [development checks](../../README.md#development-checks) describe fake native helpers, local WebSockets and isolated editor tests. This plan is based on static review, not a new test run.

## Approved direction

Development tests must use isolated synthetic fixtures.

Do not inherit personal configuration or credentials.

Prefer:

- Temporary short TrailMix home paths.
- Isolated XDG configuration.
- Fake capture helper.
- Fake executable resolution.
- Local fake provider implementations.
- Private tmux servers.
- Isolated Neovim instances.
- Fake Rex server and separate Mac and phone clients.
- Synthetic calendar events.
- Synthetic audio timing fixtures.

Provider access should be structurally impossible in tests, not merely unlikely because credentials are absent.

Retain existing regression coverage in:

```text
internal/recorder/workspace_test.go
internal/recorder/recorder_test.go
internal/recorder/output_test.go
internal/recorder/health_test.go
internal/recorder/health_separation_test.go
internal/recorder/indicator_test.go
internal/recorder/title_test.go
internal/recorder/auto_title_safety_test.go
internal/recorder/recap_test.go
internal/recorder/recap_jobs_test.go
internal/recorder/recap_recover_test.go
internal/navigation/navigation_test.go
internal/navigation/title_test.go
internal/navigation/recap_test.go
internal/transcription/intent_test.go
internal/transcription/turn_backend_test.go
internal/transcription/deepgram_retry_test.go
internal/transcription/usage_test.go
internal/assistant/runner_test.go
tests/nvim/
```

Important acceptance scenarios:

- Prepared meeting without recording.
- Missing association components.
- Corrupt metadata without loss of unrelated results.
- Historical capture failure with complete transcription.
- Tiny unconfirmed tail versus substantial loss.
- Legacy usage and retry accounting.
- Pending creation reconciliation.
- Concurrent starts and opens.
- Stop during hung navigation.
- Stale menu attempting to stop a newer recording.
- Observer restart.
- Rex selecting the Mac while the phone is active.
- Recycled terminal target IDs.
- Unsaved note buffers and hidden sidecars.
- Safe reassociation and file reorganization.
- Saved recap restoration without generation.
- No provider fallback.
- CLI skill examples matching shipped commands.

## Isolation gates

Build a child environment from an allowlist. Supply short temporary HOME, TRAILMIX_HOME, XDG roots, working directory, PATH and helper locations. Remove inherited tokens, socket hints and launcher variables. PATH alone is insufficient: navigation also searches absolute locations. Inject resolvers and transports that reject unexpected execution and all nonfixture endpoints. Prefer no transport at all for metadata tests. Compare filesystem trees and instrument attempted writes even when permissions would reject them.

Separate pure projection tests, isolated subprocess contracts, simulated clients and separately approved platform trials. No real audio, account, provider, desktop, hotkey or deployment test belongs in the ordinary suite. A skipped optional integration is not a pass. Record which tests ran and which capabilities remain unverified.

# PR 008: Versioned CLI skill

Give an agent examples that work with its installed binary. Audit `cli.go` dispatch, `internal/cliout` and the earlier contract examples.

## Proposed scope

Generate `skill` Markdown from shipped operations only. Consider `skill --json` with its own manifest version inside the CLI envelope. Include preconditions, effects, recovery and synthetic examples. Do not install agents or change configuration.

## Failure and acceptance tests

No history, settings, subprocess or network access for rendering. Compare help and manifest in CI. Exercise examples in sandboxes, reject missing operations and version drift, and simulate a timed-out start. Never teach automated toggle.

## Rollback and contract updates

Regenerate with the matching binary. Older clients reject unknown semantics. Finish when every public operation variant has a reviewed effect classification.

See [design](../05-agent-skill.md) and [shared completion criteria](README.md).

## Local implementation closeout

`skill` and `skill --json` render the same 56 operation variants. Manifest v1 uses the installed build label as a conservative minimum and CLI JSON schema v1 as its envelope. Aliases and output formats share records where effects agree. Human-only operations include both toggle branches. No installation, settings change or persistent format change.

Formatting, diff checks, `go vet ./...`, `go mod verify` and targeted race tests passed for CLI output, skill, catalog, usage, recording, historical navigation and recap jobs. Tests compare help and effects, render a stamped build under the macOS sandbox and exercise synthetic examples, including refusals, fake assistant calls and status reconciliation after losing a start client. They do not qualify live integrations, all successful command paths or the full release suite.

Roll back by reverting this slice and refreshing clients from the matching binary. Reject unsupported contracts. The next gate is separate Release 1 qualification, not publication or permission to run live trials.

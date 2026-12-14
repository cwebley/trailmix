# PR 008: Versioned CLI skill

Give an agent examples that work with its installed binary. Audit `cli.go` dispatch, `internal/cliout` and the earlier contract examples.

## Proposed scope

Generate `skill` Markdown from shipped operations only. Consider `skill --json` with its own manifest version inside the CLI envelope. Include preconditions, effects, recovery and synthetic examples. Do not install agents or change configuration.

## Failure and acceptance tests

No history, settings, subprocess or network access for rendering. Compare help and manifest in CI. Exercise examples in sandboxes, reject missing operations and version drift, and simulate a timed-out start. Never teach automated toggle.

## Rollback and contract updates

Regenerate with the matching binary. Older clients reject unknown semantics. Finish when every public operation variant has a reviewed effect classification.

See [design](../05-agent-skill.md) and [shared completion criteria](README.md).

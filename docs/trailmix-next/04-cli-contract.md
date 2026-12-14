# CLI contract

## Shipped baseline

See [Scripting and output](../../README.md#scripting-and-output) and `internal/recorder/cli.go`. `start` takes a backend override, `open` takes no selector and `recap --meeting ID --latest` retrieves a saved result. Keep these forms. The command list below is a proposal, not help output.

## Approved direction and proposed interfaces

Retain existing syntax and schema-version-1 compatibility.

Proposed operations include:

```text
trailmix new TITLE
trailmix meetings list
trailmix meetings list --since 7d
trailmix meetings show ID
trailmix meetings show ID --coverage
trailmix meetings upcoming
trailmix meetings pick
trailmix meetings reschedule ID
trailmix meetings reorganize ID --dry-run
trailmix meetings reorganize ID --apply
trailmix open --meeting ID
trailmix start --meeting ID
trailmix quick
trailmix status --brief
trailmix stop --meeting ID
trailmix recap show ID
trailmix recap apply ID
trailmix usage --since 30d
trailmix usage --meeting ID
trailmix models list
trailmix models current
trailmix launcher
trailmix setup
trailmix skill
```

Names are proposed and should be reconciled with existing commands before implementation.

Requirements:

- Concise human-readable output.
- Versioned JSON for machine consumers.
- Stable meeting and action identities.
- Explicit provenance.
- Distinguish unknown, unavailable, missing, invalid and zero.
- Actionable error codes.
- Refuse ambiguous IDs.
- Resolve aliases once before mutation.
- No interactive prompts in noninteractive use.
- Preview complex changes.
- Revalidate state before applying previously previewed changes.
- Consider idempotency keys for automated creation.
- No hidden recording or provider activity.
- No silent fallback.
- No arbitrary external file operations in place of validated CLI actions.

For natural language dates, use explicit timezone semantics. Agent workflows should prefer absolute ISO dates and explicit timezones.

## Compatibility and effects

When a machine command returns a result, it emits one object with `schema_version` first. Fatal failures without a result can leave stdout empty. For the proposed catalog, `--json` applies to results only: fatal errors such as `not_found` or an unresolved `state_changed` on show exit 1 with a stable code on stderr and no stdout. A partial list is a result and exits 0 with structured issues. Use `internal/cliout`, tolerate additive fields and bump for removals or semantic changes. Existing failures may return useful JSON and exit 1. Read stdout before declaring no result. Keep diagnostics on stderr and the existing 0/1 convention. Never print raw provider errors or meeting bodies in metadata errors.

| Proposed operation family | Effects and failure behavior |
|---|---|
| list, show, upcoming, coverage, usage, model inspection | Metadata only. Partial results carry reasons and provenance. No probing. |
| pick, launcher, open | Interactive selection or local navigation. Return an ID or dispatch an explicit action. Opening never implies start. |
| new, reschedule, reorganize | Local writes. Preview moves, recheck paths and editor safety. Never change external events. |
| start by ID, quick | Local writes and recording. Disclose configured transcription and downstream automatic recap transfers and possible charges. |
| brief status, targeted stop | Distinguish observation from control. Stop reports progress, not inferred success. Account for already configured finalization work. |
| recap show, apply | Opt-in content read, then separate guarded local insertion. No generation. |
| generate, ask, retry, new evidence run | Content, local writes and potentially remote transfer or charge. Identify engine, inputs and destination. |
| setup, profile selection | Preview settings writes. Keep secret input out of argv. Noninteractive equivalents use explicit config actions. |
| skill | Local contract help, no history scan. |

Add explicit CLI equivalents for later profile selection, evidence promotion and rollback, speaker corrections, event links and artifact retrieval before exposing client actions. Names remain open. Do not overload existing `recap --meeting` flags with incompatible positional meanings.

Proposed errors include `invalid_id`, `not_found`, `identity_conflict`, `state_changed` and `unsupported_recorder`. Re-read on state changes. Never substitute latest. Keep interactive choices out of JSON pipelines. Reject ambiguous local times or require an offset, and echo normalized instants and zone before applying a schedule.

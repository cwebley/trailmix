# Scripting and CLI output

For recording controls, read [how to verify the writer and target Stop](recording.md#check-the-recorder-and-target-stop) before scripting changes.

## Agent guide

Run `trailmix skill` for Markdown or `trailmix skill --json` for the same rules and operation records. Neither reads settings or meeting history, starts helpers, contacts providers or installs anything. Examples use synthetic arguments. A listed command does not grant permission to run it.

Read the manifest from the binary you intend to use. Require `schema_version: 1` and `manifest_version: 1`. Match the operation key and check its effects before acting. The minimum CLI label is conservative: this build, not a claim about earlier releases. Labels such as `dev` need not be unique. If a version, effect or operation is unfamiliar or missing, stop and check the installed help. Regenerate after changing binaries. Breaking changes to operation semantics require a new manifest version.

## Scripting and output

The Neovim companion drives the CLI, and scripts can do the same. Commands with machine-readable output print exactly one JSON object on stdout. Its first field is `schema_version`:

| Command | Stdout |
| --- | --- |
| `skill --json` | `manifest_version`, `cli_version`, `rules` and `operations` with argv examples excluding the executable |
| Plain `status`, plain `stop`, `record`, `quick` | Recording status |
| `status --brief --json` | `observer_version`, `phase`, optional `reason`, and live `meeting_id`, `instance` and `sample` |
| `status --identity`, `stop --meeting ID --instance TOKEN --json` | `result`, plus `meeting_id` and `instance` on `identity` or `accepted` |
| `start`, `toggle`, `open` | Recording status, or the meeting association when nothing is recording |
| `meetings list [--since 7d] --json`, `meetings show ID --json` | Saved metadata under `meetings` or `meeting`, with `partial` and `issues` |
| `open --meeting ID` | Selected meeting association, even during another recording |
| `recap show ID --json` | Saved content: `meeting_id`, `recap_id` and `markdown` |
| `recap apply ID` | Local buffer edit: `meeting_id`, `recap_id` and `applied` |
| `title --meeting ID TITLE` | Updated meeting association |
| `transcript --json` | Finalized passages with transcription and capture health (plain text without `--json`) |
| `retry` | Final transcription state; the helper's repair progress goes to stderr |
| `ask`, `answers` | The saved answers view |
| `recap --meeting ID [--stdin | --latest]` | Generated recap, suggested title and source notes snapshot |
| `recap --meeting ID --status` | Job state, associated note path and known editor conflicts |
| `recap --meeting ID --enqueue`, `--cancel` | Queued, cancelled or existing recap job state |
| `devices`, `auth status`, `config show` | Microphones, credential presence, or settings |
| `usage --meeting ID --json`, `usage --since 30d --json` | `date_basis`, `meetings` with per-track attempt bytes, `priced_attempts`, `estimated_subtotal_usd`, `partial` and `issues` |
| `doctor --json` | The check list, under `checks` |

`meetings pick` prints a bare full ID on stdout, with the menu on stderr. Cancellation exits 1 without an ID. Plain `recap show ID` prints saved Markdown. Use `--json` for structured recap output.

`status --tmux` and `version` print a plain line, and `auth`, `auth logout`, and plain `doctor` print text for people.

Exit status is 0 or 1. Errors go to stderr, prefixed with `trailmix:`. `status --brief --json` exits 0 for every reported phase, including `unknown` and `unreachable`. Read `phase` to check for `idle`. `status --identity` and `stop --meeting ID --instance TOKEN --json` print a JSON `result` and exit 1 on a rejected, unavailable or uncertain exchange. Invalid arguments leave stdout empty. Other commands can also print JSON and exit 1: plain `status`, plain `stop`, `record`, `quick`, `start` and `toggle` when the session reports an error; `quick` when capture does not reach `recording`; `start` and `toggle` also when capture does not reach `recording` or the editor cannot open; `retry` when transcription remains incomplete; and `doctor --json` when a check fails. The JSON then describes that failed state, so read stdout before treating a nonzero exit as "no result". Other failures print nothing on stdout.

`schema_version` is 1. It increases when a field is removed or changes meaning; new fields can appear without a change. The Neovim companion reads only its own version and reports a mismatch as "update the trailmix CLI and plugin together", so install both from the same checkout or release.

[All guides](README.md)

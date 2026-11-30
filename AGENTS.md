# TrailMix repository notes

Use `README.md` and the current code and tests for shipped behavior.

## Git commits

Do not create or rewrite commits on the work Mac. On any other machine, only commit when the user asks and both the effective Git author and committer emails are exactly `cameron.webley@gmail.com`. Check with `git var GIT_AUTHOR_IDENT` and `git var GIT_COMMITTER_IDENT` in this checkout before committing. If either check fails, the identity differs, or you cannot tell whether this is the work Mac, leave the changes uncommitted. Do not change Git config or override identity with flags or environment variables to pass this check. Do not push a handoff or any diagnostic artifacts.

## Work Mac issue handoffs

When the user reports a TrailMix error or unexpected behavior on the work Mac, including by pasting an error message, automatically follow [the incident handoff runbook](docs/incident-handoff.md). The user does not need to ask for a handoff or name the runbook. Inspect locally only as permitted, write one sanitized Markdown report to `~/Desktop/`, and give the user its path. Never send the report yourself or put raw meeting artifacts in it.

## Planning notes

For planned work on transcription recovery, local Whisper, or recap and Q&A providers, check `docs/future-work.local.md` if it exists. It records open decisions and points to experiments archived outside the checkout. Files ending in `.local.md` are machine-local notes and may be absent in a fresh clone. Do not add them to Git or treat archived plans as current behavior.

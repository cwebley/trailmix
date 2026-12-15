# TrailMix repository notes

Use `README.md` and the current code and tests for shipped behavior.

## TrailMix Next sessions

For a request to start or resume a numbered TrailMix Next PR, follow the [session handoff](docs/trailmix-next/HANDOFF.md) before editing. A PR number identifies one implementation slice, not an architecture decision record or permission to open a remote PR. Use Git to verify progress. Don't ask for a pasted history when the checkout and request settle the scope.

## Independent completion review

For changes to code, tests, tooling or documentation, note pre-existing dirty paths before editing. Before reporting the task complete, the implementing agent must follow [the TrailMix review skill](.pi/skills/trailmix-review/SKILL.md). On the opted-in personal Mac, run local checks, request independent review through Rex with the locally selected reviewer, Claude Opus by default or Pi with explicit user authorization, fix verified findings and repeat until approved. Allow up to eight live review calls per implementing session. A fresh implementing session resets the counters, not the review history. Only the user can explicitly authorize additional calls for the current session. For the exact helper error `review worker: Claude exited 1`, automatically retry once per task under the skill’s safeguards and within those limits. Never automatically retry when completion is uncertain. Escalate to the user if approval is missing when the budget runs out. Report calls, completed rounds, retries, verdict and any missing coverage. A changed snapshot needs a new review.

Never send work Mac material, private data, incident handoffs or unrelated changes. Task-specific restrictions and opt-outs take precedence. No live review when authorization or scope is uncertain. Report skipped or blocked reviews honestly. Reviewers and delegated workers must not launch further reviews.

## Git commits

Do not create or rewrite commits on the work Mac. On any other machine, only commit when the user asks and both the effective Git author and committer emails are exactly `cameron.webley@gmail.com`. Check with `git var GIT_AUTHOR_IDENT` and `git var GIT_COMMITTER_IDENT` in this checkout before committing. If either check fails, the identity differs, or you cannot tell whether this is the work Mac, leave the changes uncommitted. Do not change Git config or override identity with flags or environment variables to pass this check. Do not push a handoff or any diagnostic artifacts.

### Local checkpoints and publication

Follow [the Git runbook](docs/trailmix-next/git-workflow.md). The user's standing checkpoint request applies only to explicitly authorized TrailMix Next slices on the confirmed personal Mac. Use one local branch per slice, not per release. After passing local checks and independent approval of the exact changes, the implementing agent may make a local checkpoint on that slice branch. Record the full slice base in the commit. The identity checks above still apply. Never commit unrelated work. A narrower instruction wins.

Never automatically merge into `main`, squash for publication, push, open a remote PR, tag or release. Wait for a separate, explicit publication request specifying the slices and actions. Publish in dependency order, one new squash commit per slice. Never push checkpoint branches, rewrite published history or override timestamps. Keep checkpoints until publication is verified and the user requests cleanup.

## Work Mac issue handoffs

When the user reports a TrailMix error or unexpected behavior on the work Mac, including by pasting an error message, automatically follow [the incident handoff runbook](docs/incident-handoff.md). The user does not need to ask for a handoff or name the runbook. Inspect locally only as permitted, write one sanitized Markdown report to `~/Desktop/`, and give the user its path. Never send the report yourself or put raw meeting artifacts in it.

## Planning notes

For planned work on transcription recovery, local Whisper, or recap and Q&A providers, check `docs/future-work.local.md` if it exists. It records open decisions and points to experiments archived outside the checkout. Files ending in `.local.md` are machine-local notes and may be absent in a fresh clone. Do not add them to Git or treat archived plans as current behavior.

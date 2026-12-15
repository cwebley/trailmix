# TrailMix Next session handoff

## Start a session

In the development checkout, name the slice and confirm the machine. For example:

> Start TrailMix Next PR 001 on my personal Mac. Follow AGENTS.md and the repository handoff.

Replace `001` with the requested PR. Use `Resume` for unfinished work. The example grants no permission by itself. A request to implement one slice covers isolated development, the repository review process and, when eligible, a local checkpoint. Stop before the next PR. Publication always needs a separate request.

## Find the scope

1. Read [AGENTS.md](../../AGENTS.md) and the [root README](../../README.md). Check current source and tests for shipped behavior. The root README also describes live trials. Don't run them.
2. Use the [design index](README.md), [roadmap](roadmap.md) and [implementation queue](implementation/README.md) to open the requested spec. Read its exclusions, fixtures, failure behavior and rollback. An explicit request to start or implement a queued PR selects its spec as the working scope, even if marked "proposed for review." Don't ask for approval again just because of that label. A request to discuss or review a PR doesn't authorize implementation. Ask if the scope is missing or materially conflicts with the request, decisions or current code. Don't substitute an identically numbered [ADR](../adr/README.md). Those are independent experiment proposals.
3. Read [decisions](17-decisions-and-open-questions.md), [architecture](02-architecture.md), [migration](15-data-migration-and-rollback.md), [test isolation](16-testing-and-qualification.md) and the design chapters for the affected operations. The agreed design supersedes earlier planning notes. Proposed syntax and formats still need checking against code. Resolve material conflicts before editing.
4. Read the [Git runbook](git-workflow.md) and [review skill](../../.pi/skills/trailmix-review/SKILL.md) in full. Verify the actual checkout before making changes.

For [PR 001](implementation/001-meeting-catalog.md), also read [meeting lifecycle](03-meeting-lifecycle.md), [CLI contract](04-cli-contract.md), [agent skill](05-agent-skill.md) and [coverage](10-coverage-and-health.md). Use the spec's local calendar window, exact IDs, partial results and recap candidate semantics as the starting contract. Begin with the association reader and the 14 synthetic scenarios. An empty legacy recording directory doesn't prove preparation. Keep capture outcome and recovered transcription separate. No status repair, editor checks or provider calls.

## Start or resume the right branch

Use the runbook's preflight, including the full dirty path list, index, branch tips, graph and trailers. Git records checkpoints and publication, not the PR number in a chat or a status heading in a spec. Verify the predecessor's approved range and dependency order. Check for existing work and publication before creating anything.

- **New slice.** Check for dependent branches and conflicting work. If the predecessor is unpublished, branch from its verified approved tip. If the stack has been published, verify publication and use `main`. For example, while 000 is still local, `local/r1-001` starts at the final approved tip of `local/trailmix-next-000`. Report the full base ID to the user at branch creation. This message starts the runbook's "task handoff": a resume note outside Git, not this file. Never pin the base to an example hash.
- **Resume.** Verify the existing slice branch, original base, any checkpoints and pending changes against the request. Before the first checkpoint, confirm the full base in that resume note equals HEAD. After that, verify `Slice-Base` against the original base. Don't create a second branch, move a parent or redo an already completed slice. If provenance, ownership or completion is unclear, stop for the missing fact.
- **Dirty checkout.** Leave unrelated paths alone. Don't open private artifacts. Stop for unrelated staged work or overlapping paths, including README edits. The reviewer sees whole files, so staging selected lines cannot isolate them. Never stash, discard or send unrelated work.

## Work and close out

Use isolated synthetic fixtures, fake helpers and transports. Never inspect personal meetings, notes, recordings, transcripts, diagnostic logs, credentials, live settings, accounts, prior conversations or archived experiments. Don't start real capture, invoke application providers, manipulate a live desktop, change shortcuts, install or deploy. The opted-in independent review through Rex is separate from application qualification. Check external API, billing and platform assumptions separately before relying on them.

Keep stable meeting identity independent of recording, schedule, title, path and workspace. Preserve writer ownership, stop safety and existing tmux support. Don't add silent provider or workspace fallback. Update help, README and operation examples only for behavior actually implemented.

Before requesting review, add a short closeout to the **owning slice spec** with implemented scope, checks actually run, gaps, rollback and the next gate. Update the roadmap only if the plan changes. Include all task files in the same review. Don't edit this handoff to advance a cursor or add a verdict after approval. Use the runbook's checkpoint trailers and final report for the exact digest, commit and review outcome. A local checkpoint is not a release.

If interrupted, update the user’s resume note outside Git: slice, branch, full base and HEAD, owned dirty paths versus pre-existing work, checks, blockers, review calls/rounds/retries, last digest and verdict or uncertain send, and next safe action. Preserve prior findings, fixes, approval digests and review counts as history. Each fresh implementing session starts with eight live review calls. Resuming the same session does not reset the counters. Record any explicit user authorization for additional calls in that session. If current counts or completion are uncertain, reconcile with the user before another call. A fresh PR after a verified completed checkpoint needs no pasted transcript.

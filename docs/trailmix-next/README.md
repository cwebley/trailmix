# TrailMix Next

A meeting can have a note and a schedule without ever having a recording. This design keeps that meeting discoverable and gives it the same identity if recording starts later.

Start a development session with the [handoff](HANDOFF.md). The [roadmap](roadmap.md) sets release order. The [implementation queue](implementation/README.md) links each Release 1 PR to its scope and acceptance tests. Separate [experiment proposals](../adr/README.md) do not add requirements to those PRs.

## How to read the specification

- Shipped behavior means the [repository README](../../README.md), source and tests at review, not a new runtime qualification.
- Approved direction covers product decisions, boundaries and sequence. It does not authorize execution.
- Proposed contracts include all new command spellings, data shapes and implementation sketches. Examples are not instructions to run them.
- Deferred items belong to later slices or require a separate decision. External APIs, billing and platform behavior remain unverified unless explicitly qualified.

## Design index

- [01 product vision](01-product-vision.md)
- [02 architecture](02-architecture.md)
- [03 meeting lifecycle](03-meeting-lifecycle.md)
- [04 CLI contract](04-cli-contract.md)
- [05 agent skill](05-agent-skill.md)
- [06 recording and control](06-recording-and-control.md)
- [07 macOS experience](07-macos-experience.md)
- [08 setup and configuration](08-setup-and-configuration.md)
- [09 workspaces and editors](09-workspaces-and-editors.md)
- [10 coverage and health](10-coverage-and-health.md)
- [11 usage and pricing](11-usage-and-pricing.md)
- [12 assistant providers](12-assistant-providers.md)
- [13 transcription and evidence](13-transcription-and-evidence.md)
- [14 speakers and calendar](14-speakers-and-calendar.md)
- [15 data migration and rollback](15-data-migration-and-rollback.md)
- [16 testing and qualification](16-testing-and-qualification.md)
- [17 decisions and open questions](17-decisions-and-open-questions.md)

## Delivery

See the [local checkpoint and publication runbook](git-workflow.md) for branch names, slice boundaries and ordered squash commits.

- [Release 1: Meeting management](releases/01-meeting-management.md)
- [Release 2: Everyday macOS experience](releases/02-macos-experience.md)
- [Release 3: Setup and workspaces](releases/03-setup-and-workspaces.md)
- [Release 4: Models and local processing](releases/04-models-and-local-processing.md)
- [Release 5: Meeting intelligence](releases/05-meeting-intelligence.md)

See the [Release 1 implementation queue](implementation/README.md) for acceptance tests, exclusions and rollback. Source references are relative to the repository root.

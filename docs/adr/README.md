# Architecture decision records

These architecture decision records (ADRs) propose experiments. For product work use the [TrailMix Next handoff](../trailmix-next/HANDOFF.md) and [PR queue](../trailmix-next/implementation/README.md). ADR 0001 and PR 001 have different numbering and scope. The conditions below describe dependencies, not permission to run an experiment.

- ADRs 0001 and 0002 test audio bleed and processing. The catalog reports saved health, not audio quality.
- ADRs 0003 through 0005 study recap quality. PR 001 checks only for a saved candidate. PR 006 covers restoration, not generation quality.
- ADR 0006 would use stable meeting IDs and historical access. It does not require gallery work in the catalog or picker.

If a proposal changes an agreed decision, resolve that conflict explicitly and update the [decision record](../trailmix-next/17-decisions-and-open-questions.md) and affected slice before implementation. Keep experiments out of the release order until scheduled.

## Material to revisit

When planning one of these experiments, flag the matching background material for the user. The original personal Mac has a private archive outside Git. Locate the folder with `ls -d "$HOME"/TrailMix-unresolved-*/`. Other checkouts may have no archive.

- Audio, ADRs 0001 and 0002: cross-track duplication research under `docs/research/` in the archive.
- Audio or recap investigations, especially ADR 0003: two distinct incident handoffs at the archive root. Their relevance is unconfirmed.
- Screenshots, ADR 0006: screenshots and replay research under `docs/research/` and a planning handoff at the archive root.

This is a reminder, not permission to inspect the files. Ask before any local review and follow the [incident rules](../incident-handoff.md). Keep the files out of Git and external reviews. Missing material doesn't block the implementation queue or synthetic experiments.

## Experiment order

| Order | Record | Start when | Done when |
| --- | --- | --- | --- |
| Audio 1 | [0001: Measure speaker bleed with paired captures](0001-measure-speaker-bleed.md) | An approved local test setup is available | Speaker and headphone recordings support a next step, or the result is explicitly inconclusive |
| Audio 2 | [0002: Prototype echo cancellation on derived audio](0002-prototype-derived-echo-cancellation.md) | ADR 0001 demonstrates bleed worth addressing | A raw-versus-processed comparison supports pursuing, revising, or shelving the prototype |
| Recap 1 | [0003: Trace omissions through the frozen recap request](0003-trace-recap-omissions.md) | Someone authorized can identify and inspect the matching request locally | Each sampled omission has a disposition, or the evidence needed to classify it is identified |
| Recap 2 | [0004: Benchmark recap quality with synthetic meetings](0004-benchmark-recap-quality.md) | Offline fixture work is authorized separately. No private request is needed | A repeatable benchmark has a baseline, a scoring rubric, and a separate Gemini comparison if approved |
| Recap 3 | [0005: Evaluate recap changes one at a time](0005-evaluate-recap-changes.md) | ADR 0004 has a baseline; use findings from ADR 0003 if available | A specific change earns rollout on held-out meetings, or we keep the current design |
| Screenshots 1 | [0006: Collect native screenshots and attach them to meeting notes](0006-collect-meeting-screenshots.md) | An isolated local macOS test setup is available | The user captures with the native shortcuts, reopens that meeting later, and uses the keyboard to find a still, jump to its transcript context, and attach it |

Audio, recap, and screenshots can proceed independently. If the private recap request isn't available for local review, proceed with Recap 2 rather than asking for meeting data. Don't make the audio fix a prerequisite for better recaps.

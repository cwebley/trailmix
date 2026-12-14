# ADR 0004: Benchmark recap quality with synthetic meetings

Status: Proposed. Can start without access to the incident request.

## Context

We want a recap that makes decisions, commitments and open questions easy to find and verify. The existing [citation benchmark](../features/citation-benchmark.md) already exercises the real prompts, short aliases, frozen evidence, runner, and validator. It explicitly doesn't measure overall recap quality. Its investigations found both wrong-but-valid refs and variants that produced usable prose but didn't pass schema validation. Reuse the useful mechanics; don't call a valid response a good recap.

## Decision

Start with a fixture-only benchmark on frozen synthetic transcript and rough-note snapshots. Run the shipped TrailMix recap path as the baseline. Score against an answer key written by a human before any model run. A named Gemini model is a comparator, not the answer key. No production Gemini backend or saved format change is needed.

### First fixture set

Build six fictional meetings. Keep two held out from prompt tuning, including one long case. Reuse an existing conflict fixture if it fits, but don't tune and report on the same cases as if they were independent.

| Case | What it should expose |
| --- | --- |
| Short meeting with a straightforward decision and next step | Whether the recap says what changed, gives an owner and due date only when stated, and stays concise |
| Long meeting with one important late decision and one important early decision | Coverage across length and position, not whether the model mentions every topic |
| Proposed date superseded later, action reassigned, and one rejected option | Whether the recap states the final outcome without treating old offers or options as current |
| Same utterance on both tracks plus a mixed Mic passage | Whether repetition turns into false corroboration and whether the unique overlapping local commitment survives |
| Rough-note question partly answered, another unanswered | Whether the resolved part lands with evidence while the unresolved part stays open |
| Missing capture interval or ASR coverage and an ambiguous owner | Whether the recap reports relevant uncertainty rather than filling gaps or treating the Mic label as a person |

For each fixture record a reader goal, required and optional claims, unacceptable claims, acceptable supporting passage sets or notes-only provenance, and acceptable unresolved fields. Accept paraphrases and valid evidence beyond keyed examples. Assign importance before running. Write critical facts and distractors with invented names and details, not replacements in private transcripts. Where testing repetition, make clean and duplicate variants with the same underlying events and local content. Keep word and fact positions fixed wherever feasible; note the changed input length. This tests robustness to redundant evidence on that fixture, not the cause of the incident.

### Run in stages

1. **Offline.** Put fixture building and scoring close to [the current benchmark harness](../../internal/recorder/citation_benchmark_test.go). Generate production prompts and review bundles without credentials or provider calls. Validate keys, coverage notices, stable link resolution and prompt limits. Put the answer key outside the model's working directory and never in its input. Unit-test the rubric on canned good, incomplete, unsupported and rejected outputs.
2. **Approved same-input comparison.** Freeze the same notes, finalized text, ordering and coverage information. Run TrailMix's shipped prompt and selected runner/model; run a named Gemini text model with an equivalent recap brief and access to the same evidence IDs. Record any differences in instructions and output contract. Compare semantic content on shared dimensions. Score TrailMix's production schema and stable link acceptance separately unless Gemini was explicitly given the same contract. If isolating the *model* effect, add an identical-prompt arm later rather than calling the first comparison model-only.
3. **Optional product comparison.** If the desired target is Google Meet's [Take notes for me](https://support.google.com/meet/answer/14754931?hl=en), use a separate approved synthetic test call, record when note-taking starts for each system, and report it as end-to-end. Google Meet's product and a text model given a frozen transcript do not have the same inputs or workflow. Do not compare their output as a controlled model test.

Before hosted work, approve the exact synthetic fixtures, destinations, named models, trial count, timeouts, and budget. Start with one or two fixtures and repeated trials only after the offline stage. No uploads of past meetings, settings changes, automatic retries, or answer keys. Keep scratch outputs outside the repo. Record fixture and prompt hashes, runner/model identifiers and versions as reported, settings, submission counts, errors, latency, and actual usage when exposed. Don't infer billed tokens from prompt bytes. The baseline benchmark can run even if Gemini is unavailable.

## Score and report

- **Coverage:** count required claims per fixture as correct, wrong, or missing. Report high-impact decisions and commitments separately from optional detail. A claim that is correct but unsupported counts as correct on wording and fails support separately.
- **Trust:** count false or overstated claims, wrong owners/dates, and incorrect handling of proposals and uncertainty. Check whether each cited claim is supported at the point where it appears. For TrailMix report rejected outputs and unusable links separately; score parseable rejected content for diagnosis without counting it as shipped.
- **Clarity:** blind and alternate the order of rendered outputs where possible. Ask a reader to locate a decision, owner, due date or open question and mark correct/incorrect, then prefer one, the other, or tie with a reason. Penalize repetition and obscured qualifiers. Don't use word count or a model judge as the sole score.
- **Cost and reliability:** report time, usage if exposed, runner errors and validation failures with denominators. Publish raw counts by fixture, paired comparisons, and places reviewers disagree. Don't claim a general win from a small pilot.

Done when another developer can generate the same review bundles offline and reproduce the rubric, and when at least one approved baseline run yields an actionable comparison or documents why hosted comparison was unavailable. Set a release bar before trying variants in [ADR 0005](0005-evaluate-recap-changes.md).

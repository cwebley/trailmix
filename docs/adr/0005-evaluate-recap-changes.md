# ADR 0005: Evaluate recap changes one at a time

Status: Proposed. Depends on a baseline from [ADR 0004](0004-benchmark-recap-quality.md). Use the [request trace](0003-trace-recap-omissions.md) if available.

## Decision

Change the smallest part of the recap path that accounts for a measured failure. Keep the production runner, short aliases, frozen request evidence, and saved recap format unless the experiment demonstrates a reason to change them. Don't bundle the audio prototype, a different model, a new prompt, and a new schema in the same comparison.

| Observed failure | First change to test | Tradeoff |
| --- | --- | --- |
| Key evidence wasn't frozen or offered | Repair the identified timing or assembly bug and make the known failure reproducible with an invented request. If limits are the problem, make the limit visible before considering selection. | A better model can't recover evidence it didn't receive. Silently trimming the transcript trades one omission for another and breaks debugging. |
| Offered late decisions or commitments are missing, or they're hard to find | Compare the current single pass against a single-pass prompt that prioritizes final decisions, concrete next actions, and unresolved work across the whole meeting. Keep the same context, schema, and model. Compare rendered prose and verify that cited qualifiers survive. | Cheap to test and doesn't change recovery. More instructions can make the output repetitive or encourage inventing owners simply to fill a format. |
| Repeated evidence appears to inflate confidence in the paired fixture | In a separate arm, give a conservative instruction or then explicit, versioned possible-duplicate relationships. Keep all source passages citable. | The instruction may not change behavior. A relation can also misclassify a readback. Both are preferable to dropping mixed Mic evidence. Only consider filtered prompts if offered evidence and alias mappings are retained exactly for recovery. |
| Single pass consistently loses important offered evidence | Compare with a two-pass offline experiment: extract a short register of decisions, commitments, and open items with candidate refs, then synthesize the same recap sections from that register with access to support and enough original context to correct it. | A missed extraction can starve synthesis. It adds another call, cost, failure cases, and retained derived inputs. Track extraction recall separately and don't ship it merely because the prose is smoother. |
| Correct facts routinely have wrong or distant refs | Test tighter citation placement in the existing format first. Only then compare schema changes with the existing claim-item work as a baseline. | Valid short aliases still don't prove support. The previous structured experiment exposed schema failures and did not justify a migration. |

For each candidate, freeze everything except the change under test. Use paired runs and review the held-out cases only after candidate wording is fixed. Include a case with clean evidence and one with cross-track duplication; don't wait for AEC to make recaps robust. Keep accepted output and rejection rates separate from prose judgments.

## Gate

Before testing, choose which failure the change must improve and the budget it may consume. Require a clear improvement on that target on held-out synthetic fixtures, with no new critical factual or attribution errors, unsupported critical claims, missing critical information previously covered, or avoidable publication failures in those trials. Clarity preferences should come with concrete examples. Document latency and cost regressions and decide whether the improvement is worth them; a small suite can rule out a bad change, not prove universal quality.

Preserve offline recovery and existing citation targets. If a future experiment changes offered evidence or alias rules, version and retain the exact mapping used for the request. If two-pass generation ever ships, design cancellation, timeouts, private artifact retention, and publication on complete success before implementation. Keep the last good recap on failure.

## Sources

- [Existing citation benchmark and format experiments](../features/citation-benchmark.md) document the results and limitations of prior prompt and schema changes.
- [Recap generation](../../internal/recorder/recap.go), [citation aliases](../../internal/recorder/citations.go), and [recap recovery](../../internal/recorder/recap_recover.go) define formatting, publication, and retained-evidence behavior today.

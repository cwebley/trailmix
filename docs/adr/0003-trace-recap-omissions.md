# ADR 0003: Trace omissions through the frozen recap request

Status: Proposed. The incident check requires authorized local access; the synthetic benchmark does not.

## Context

A topic in today's transcript may have been absent from the evidence available when a recap ran. Even a saved snapshot doesn't establish which passages the prompt offered for citation. Check for paraphrases before classifying a keyword miss as an omission.

## Decision

Trace two or three important omitted concepts through the **specific request that produced the recap being compared** before changing prompt selection or wording. This requires explicit permission for the specific local inspection and must stay within the [incident handoff runbook](../incident-handoff.md). Never transfer private evidence into development or review. If local inspection is not allowed, record that the cause is unverified and go to [ADR 0004](0004-benchmark-recap-quality.md). Don't rerun the private request or send it to Gemini.

| Compare | What the result would tell us |
| --- | --- |
| Linked note and current transcript against the frozen `inputs.json` and `transcript.json` | Verify you found the request that produced the output in question. Check note source, stopped/live state, finalization, gaps and retry generation as relevant. A passage in today's transcript but missing when the recap ran points toward timing, partial capture or later transcription changes, not prompt wording. |
| Frozen snapshot against the exact saved `prompt.txt` | Determine if the concept was actually offered as citable evidence, and whether nearby support covers important qualifiers. Use passage identity and request-local aliases, not only timestamps or keyword counts. If qualifying evidence was frozen but not offered, investigate assembly and eligibility. |
| Prompt against decoded `runner.json` | Look for paraphrases, corrected versions, and whether the fact was sufficiently material to belong in a recap. If evidence was offered but an important conclusion or action is absent, that's a synthesis or prioritization candidate. If the fact is present but has the wrong owner, certainty, or supporting passage, classify that separately. |
| Decoded runner output against the request's `result.json` and the recap actually viewed | Distinguish runner failure, validation rejection, and publication or view mismatch. A newer request, an unapplied recap, or a previous result can otherwise look like a quality regression. |

Today's [recap path](../../internal/recorder/recap.go) saves the context before calling the assistant, computes coverage from the full snapshot, and offers nonempty citable finals with [request-local aliases](../../internal/recorder/citations.go). Above the current 2 MiB context limit, it rejects before calling the runner rather than silently truncating. These are code observations, not a substitute for checking the matching request. A valid alias confirms the passage exists in the offered evidence, not that it supports the surrounding claim.

## Exit criteria

For each sampled concept, record only a safe disposition: absent from frozen evidence, frozen but not offered, offered but omitted, present in paraphrase, present but inaccurate or unsupported, publication mismatch, or unknown. No names, concepts copied from the meeting, request IDs, raw notes, excerpts, prompts, or runner replies. Translate each confirmed failure class into an invented regression case for ADR 0004. Don't attribute an omission to duplicate evidence without a controlled comparison. Neither the historical result nor this decision record is a reason to change a production setting.

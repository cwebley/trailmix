# Synthetic citation benchmark

Use this comparison to find out whether request-local short refs make Ask and recap responses less likely to fail validation. It does not measure general recap quality. The fixtures are invented and fixed; they don't read TrailMix settings, recordings, notes, or incident reports.

| Fixture | Citable / snapshot passages | Long prompt | Short prompt |
| --- | ---: | ---: | ---: |
| Live Ask, with blank finals | 515 / 603 | 82,562 bytes | 73,811 bytes |
| Recap, with 488 recovered passages across two tracks | 686 / 718 | 408,315 bytes | 392,786 bytes |
| Recap with conflicting decisions, also with a recovered tail | 686 / 718 | 407,203 bytes | 391,674 bytes |

The Go test calls the shipped prompt builders. The long variant uses stable passage IDs and the citation wording from `63b524f`; the short variant uses the shipped aliases and wording. Both variants see the same dialogue in the same order. There are no selected passages or historical citation anchors in either fixture. The comparison includes the effect of prompt size; it does not isolate that effect from how easy the IDs are to copy. Both variants are checked by the current validator to apply the same rules. For all three fixtures, the generated long prompts matched the prompts built from a clean `63b524f` snapshot byte for byte.

## Generate and inspect locally

```sh
root=$(mktemp -d)
go test -count=1 ./internal/recorder -run '^TestCitationBenchmark' -v \
  -args -citation-out "$root/offline"
```

The output directory must not exist. It gets both prompts, a synthetic transcript indexed by stable ID, and an answer key for each fixture. With no `-citation-model`, this command only writes files and checks the fixtures and scorer; it launches no assistant. Ordinary `go test` runs the checks without writing these files.

## Run a hosted comparison

Confirm the provider, model and budget first. Pick the same explicit model for all runs. With three trials per format, one fixture means six OpenCode submissions; all three mean 18. Use `-citation-fixture` to select a single case. The default comparison supports `ask`, `recap` and `recap-conflicts`. For the other comparisons, choose one mode and a compatible fixture from the table below. The harness makes one submission per trial with no application retry. Any provider-side retry or billing remains subject to OpenCode and the provider. Check the model's context limit against the recap prompt before starting.

```sh
# Set MODEL to the approved OpenCode provider/model.
go test -count=1 -timeout 45m ./internal/recorder -run '^TestCitationBenchmark$' -v \
  -args -citation-out "$root/hosted" -citation-fixture recap-conflicts \
  -citation-model "$MODEL" -citation-trials 3
```

The test uses the production OpenCode runner with the managed agent and a 180-second timeout per submission. Each invocation gets a fresh scratch directory and only the generated prompt on stdin, not the answer key. The test alternates which format goes first within each fixture. It does not start a recording or change app settings. Keep the output outside the checkout.

`run.json` records the runner command, selected model and trial count. `results.json` records each prompt's byte length, elapsed milliseconds and validation result. Provider token use and cost are not exposed by this decoded runner interface; don't infer them from byte counts. Save the OpenCode version and any separately available provider usage alongside the results. A completed Go test means the harness ran; it does not mean the model passed. Check runner errors for context limits, timeouts or other failures separately.

## Review and compare

Read each `*.review.txt` next to the answer key and look up cited IDs in `transcript.json`. The review files resolve both formats to the same stable IDs, even if some citations would make TrailMix reject the entire response. The original decoded runner response is in `*.runner.json`.

For each response, record the following separately:

| Measure | What to count |
| --- | --- |
| Whole-response failures | Runner errors, citation rejections and other output validation errors in separate columns. Use all submissions for runner errors and completed outputs for validation errors. |
| Unknown or malformed citations | Count occurrences, not just distinct refs. The scorer checks well-formed tokens for membership and counts unmatched `[[passage:` prefixes as malformed. Also flag apparent citation attempts it misses, such as misspelled prefixes. |
| Valid but wrong references | Inspect each cited claim. Count valid IDs whose passages don't actually support that claim, even if another citation on it is correct. Flag unsupported new claims separately. |
| Missing expected evidence | For each key claim, mark whether the claim is missing or incorrect, present without sufficient support attached, or present and supported. Accept paraphrases and other passages that actually entail the claim. Also check the traps and the handling of notes-only items. |

`no_complete_key_support_set_for` flags claims for which none of the keyed citation sets appeared anywhere in the response. It is a review hint only: the IDs may appear on the wrong claim, or a different passage may be sufficient. For each fixture and format, report denominators, failure counts, support findings, prompt size and latency. With a few fixtures and trials, treat differences as evidence for these cases, not a general error rate.

## Conflicting decisions case

The follow-up fixture puts valid but misleading passages beside the evidence for a corrected date, room, and owner. It includes a superseded decision, an old recording, a rejected proof, a hypothetical room change, and a withdrawn offer. A correct answer can leave those versions out. If it mentions one, check that it names the right context and that its ref supports that context. If a block gets the final decision right but cites only a superseded version, count the cited ref as wrong and the expected decision as missing support. If a past statement is presented as the current decision, count the claim itself as wrong too.

## Offline comparison modes

| Mode | Available fixtures |
| --- | --- |
| Claim items or open questions | `recap`, `recap-conflicts` |
| Question parts | `recap`, `recap-conflicts`, `recap-question-draft`, `recap-question-reserve` |
| Structured records | `recap-records-badges`, `recap-records-lanterns`, `recap-records-prints` |

## Claim-item experiment

`-citation-claim-items` compares the shipped short-ref prompt with a test-only format on both recap fixtures. The meeting context JSON is byte-for-byte identical between the two prompts. The variant changes the response instructions: recap sections become arrays, and each item has a `kind`, `text`, and `refs`. Facts and interpretations need refs; notes-only items and agent suggestions can't have them. The checker converts valid items for the shipped renderer to verify that refs still resolve to stable links. It can't check that an item contains just one claim or that the refs support its text. No CLI or saved recap format changes.

Generate the prompts offline:

```sh
root=$(mktemp -d)
go test -count=1 ./internal/recorder -run '^TestCitationBenchmark' -v \
  -args -citation-claim-items -citation-out "$root/claim-items-offline"
```

Review every occurrence of a transcript-derived claim, including qualifying clauses such as a location or date. Count an occurrence as supported only if its own item or nearby citation block contains enough evidence, not if the correct ref appears in another section. Count a compound item as multiple claim occurrences. Keep missing key claims separate so a format can't appear to improve just by writing less. Also record refs that do not support any claim in their block, transcript refs on notes-only items, schema failures, and whole-response acceptance. Review parseable rejected outputs rather than treating their claims as automatically wrong. Only move beyond the benchmark if local support improves without losing key facts or introducing more rejected responses.

## Open-questions prompt experiment

`-citation-open-questions` pairs the shipped short-ref prompt with one that keeps `questions_to_follow_up` for unresolved questions only. An answered part goes in Summary or Observations with its supporting refs, including the answered part of a partially resolved question. Both prompts use the same response schema, citation syntax, validator, and exact context JSON. No production enforcement is added.

```sh
root=$(mktemp -d)
go test -count=1 ./internal/recorder -run '^TestCitationBenchmark' -v \
  -args -citation-open-questions -citation-out "$root/open-questions-offline"
```

The revised prompt adds 405 bytes to each recap fixture. With an approved model, `-citation-trials 2` gives eight hosted submissions, two trials per fixture and format. `follow_up_citation_prefixes` in `results.json` counts apparent citation tokens in the follow-up field, even if malformed. A zero does not establish that the section contains no answered questions or uncited facts.

Review the handcart question for `recap`, and the foyer sign and locked-hall contingency for `recap-conflicts`. The user asked what to do if the hall is locked. The meeting ruled out treating Room 41 as a confirmed booking but didn't settle a practical backup. Keep the unanswered part as a user question, not a new suggestion. Do not turn the dim mock-up observation into an attributed user question. Look for the foil and backing answers, and the date, location and owner corrections, with refs where they appear in Summary or Observations. For each output, record whether it kept every open user question, whether it repeated answered material in follow-up, and whether its factual claims still have local support. Check acceptance and key-claim coverage separately. Prefer the prompt change only if the follow-up lists improve without losing open questions or cited answers.

## Question-parts comparison

The recap answer keys now list the original wording, the settled part and its evidence, and the part that is still open. Either part can be absent. The keys also list notes-only observations so reviewers can catch false attribution. These fields are for manual review, not inputs to the model or new automatic scores.

`-citation-question-parts` compares the unchanged shipped short-ref prompt with a test-only prompt that checks each notes question for both parts before returning. It does not require an extra output field, a second call, or a citation-free follow-up section. The comparison uses identical context JSON and the existing recap validator. It includes `recap`, `recap-conflicts`, and two new fixtures:

- `recap-question-draft`: Six passages. The owner is known but the deadline is open, the courtyard is ruled out but no rain location is chosen, and a clear "no" fully answers the ticket question. The crooked sign is a notes-only observation.
- `recap-question-reserve`: 718 passages. The deadline is known but the owner is open, shallow trays are ruled out but no substitute is chosen, and the meeting explicitly says not to sort by envelope size. Keep this case out of prompt iteration. If we revise after looking at its responses, create a new reserve case before claiming confirmation.

Generate all four prompt pairs and keys without a provider:

```sh
root=$(mktemp -d)
go test -count=1 ./internal/recorder -run '^TestCitationBenchmark' -v \
  -args -citation-question-parts -citation-out "$root/question-parts-offline"
```

Review each output against `user_questions` before counting refs:

| Measure | What to record |
| --- | --- |
| Open part | For each keyed open part, mark preserved as a `User question` in follow-up, present but misattributed or misplaced, or missing. An open next step is not covered by repeating a related settled fact. |
| Settled part | For each keyed settled part, mark correct and locally cited in Summary or Observations, correct but misplaced or insufficiently cited, or missing or wrong. Separately mark whether it was wrongly listed as still open, even if it was answered correctly elsewhere. |
| Notes-only observation | Flag any observation promoted to a user question or stated as a transcript fact. |
| Facts and commitments | Check key decisions and explicit personal commitments for omissions or changes. Check local support on every occurrence of a transcript fact, including repeated facts and qualifying clauses. |
| Acceptance | Count runner failures and validator rejections separately. Review parseable rejected output too. Follow-up citation count is only a diagnostic. |

## Structured question records

`-citation-question-records` compares two formats on three fresh fixtures: a compact badge case and full-length lantern walk and print exchange cases. Both get the same question-parts instructions and an identical inventory of IDs and original notes questions. The inventory is supplied by the fixture independently of the tested model. It does not contain answers or open parts. The Markdown control is not the shipped prompt; it gets the inventory too so we can test the effect of structuring the response separately from the benefit of supplying a list.

The candidate returns one record per input ID. Each record holds cited `settled` items and `still_open` lines. The test converter rejects missing or repeated IDs, unknown IDs, missing part arrays, empty records and settled items without refs. It renders the settled items under Observations and the open lines as labeled user questions, then uses the shipped recap validator. Neither validator can tell whether an answer is true, a ref supports it, or an open question still means what the user asked. The other recap sections stay as strings. This experiment does not extract questions from real notes or change production.

```sh
root=$(mktemp -d)
go test -count=1 ./internal/recorder -run '^TestCitationBenchmark' -v \
  -args -citation-question-records -citation-out "$root/question-records-offline"
```

Review open parts for meaning, not just the label. Check that the rain question still asks for a route, the courier question still asks for a contingency and the badge deadline stays open. Check citations on settled parts, false or reopened questions, lost decisions and commitments, and acceptance of the whole response. A complete inventory does not establish that the recap is accurate.

[Development guide](../development.md)

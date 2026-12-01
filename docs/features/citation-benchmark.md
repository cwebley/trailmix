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

Confirm the provider, model and budget first. Pick the same explicit model for all runs. With three trials per format, one fixture means six OpenCode submissions; all three mean 18. Use `-citation-fixture` to select just `ask`, `recap`, or `recap-conflicts`. The harness makes one submission per trial with no application retry. Any provider-side retry or billing remains subject to OpenCode and the provider. Check the model's context limit against the recap prompt before starting.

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

If short refs reduce citation rejections but valid IDs still point to the wrong evidence, consider testing claim-level citations in recap next. If bad refs still discard useful responses, evaluate explicit retry on the same frozen snapshot before adding automatic repair. Don't start either change on the basis of the offline checks alone.

## Conflicting decisions case

The follow-up fixture puts valid but misleading passages beside the evidence for a corrected date, room, and owner. It includes a superseded decision, an old recording, a rejected proof, a hypothetical room change, and a withdrawn offer. A correct answer can leave those versions out. If it mentions one, check that it names the right context and that its ref supports that context. If a block gets the final decision right but cites only a superseded version, count the cited ref as wrong and the expected decision as missing support. If a past statement is presented as the current decision, count the claim itself as wrong too.

## First hosted results

OpenCode `1.19.0`, `openai/gpt-6-luna`, three trials per fixture and format. All 12 submissions on the completed run returned output. An earlier launch attempt stopped at the local argument parser because this OpenCode build did not support `--standalone`. The harness now lets the production runner detect whether to add that flag. The earlier attempts returned no model output and are not included below.

| Fixture / format | Passed validation | Valid / unknown / malformed citation occurrences | Expected claims stated with sufficient evidence | Median elapsed |
| --- | ---: | ---: | ---: | ---: |
| Ask / long | 3/3 | 10 / 0 / 0 | 9/9 | 4.39 s |
| Ask / short | 3/3 | 10 / 0 / 0 | 9/9 | 3.78 s |
| Recap / long | 2/3 | 22 / 3 / 0 | 10/12 | 9.16 s |
| Recap / short | 3/3 | 34 / 0 / 0 | 12/12 | 9.06 s |

I reviewed all 12 outputs against the transcript. The claim column includes usable parts of the rejected response. A passage counted as relevant if it supported a factual clause in the sentence or block where it was cited. That allows a citation cluster at the end of a paragraph but doesn't imply every citation in it belongs on every claim.

- All Ask answers got the date and both prerequisites right. No citation pointed at the rehearsal or confused its owner with the bench-test owner.
- One long-ID recap correctly described the foil decision but cited the same nonexistent ID three times. It added `-whisper` to an otherwise exact ID from the original stream. TrailMix rejected the whole recap. The same response also cited the valid fingerprint-test passage in a summary block that never mentioned those findings. The passage was on topic but did not substantiate a claim in that block. That was the one clearly off-target valid citation I found.
- A different long-ID recap passed validation but omitted the Monday opening. The last long recap included three `[[rough_notes]]` markers. They weren't passage citations and the validator left them as text.
- The short-ID recaps covered all four key claims and attached supporting evidence. Several recaps still grouped refs at the end of a multi-claim block. Some speculated about whether the dim mock-up motivated the blue-backing suggestion, but labeled the connection as an interpretation. All kept the handcart question open and limited personal commitments to Ada's work.

Keep short refs. They avoided the long-ID copying failure in this comparison, and the review found no clearly off-target short ref. That's a reason to defer claim-level citations and targeted repair, not proof that either is unnecessary. Before building either, add synthetic recap cases where multiple nearby valid passages disagree on the same decision, then look for either wrong-but-valid short refs or useful recaps that still fail because of a bad short ref. There are too few trials here to estimate a general error rate or a latency savings.

## Conflicting decisions results

OpenCode `1.19.0`, `openai/gpt-6-luna`, three trials per format on `recap-conflicts` only. All six submissions returned output.

| Format | Passed validation | Valid / unknown / malformed citation occurrences | Key claims stated with support at least once | Median elapsed |
| --- | ---: | ---: | ---: | ---: |
| Long | 2/3 | 42 / 2 / 0 | 12/12 | 13.03 s |
| Short | 3/3 | 39 / 0 / 0 | 12/12 | 11.22 s |

All six recaps got the current opening day, venue, and work split right. The key-claim count includes passages in the rejected response and counts a claim once if it had relevant support anywhere. Here's what that count misses:

- The rejected long-ID recap switched `system` and `microphone` on two IDs while keeping their offsets. It cited the correct room and work split elsewhere, but the two invented IDs still rejected the recap.
- The other two long-ID recaps passed despite attaching unrelated transcript refs to the notes-only foyer sign question. One cited the old Thursday booking. The other cited the first inventory passage twice. All three short-ID recaps left this question open without attaching transcript refs.
- One long-ID recap left its entire summary uncited, then cited the decisions in later sections. One short-ID recap cited the confirmed venue in the summary, but repeated the room decision under Observations using only the rejected proof and hypothetical room discussion alongside the date citation. The same short recap cited the final work split for a sentence that also specified delivery to Room 14; the cited passage covers the work split, but a different passage names the delivery location. These are citation placement and completeness problems, not incorrect final decisions.
- One short-ID recap included Jo's withdrawn offer in a citation cluster alongside the explicit withdrawal and final agreement. It did not rely on the old offer alone or assign printing to Jo.

Across the two hosted recap cases, short refs passed 6/6 and long IDs passed 4/6. Keep short refs and defer targeted repair: neither case has produced a short-ref rejection to repair. A small claim-level recap experiment is worth testing against the observed placement errors. Compare the current format with one factual claim and its refs per item, and a distinct notes-only item type. Score every occurrence of a claim, including repeated claims in Observations, rather than giving credit for finding the right ref anywhere. Do not treat the new format's schema validation as proof of support.

## Claim-item experiment

`-citation-claim-items` compares the shipped short-ref prompt with a test-only format on both recap fixtures. The meeting context JSON is byte-for-byte identical between the two prompts. The variant changes the response instructions: recap sections become arrays, and each item has a `kind`, `text`, and `refs`. Facts and interpretations need refs; notes-only items and agent suggestions can't have them. The checker converts valid items for the shipped renderer to verify that refs still resolve to stable links. It can't check that an item contains just one claim or that the refs support its text. No CLI or saved recap format changes.

Generate the prompts offline:

```sh
root=$(mktemp -d)
go test -count=1 ./internal/recorder -run '^TestCitationBenchmark' -v \
  -args -citation-claim-items -citation-out "$root/claim-items-offline"
```

For a hosted comparison, use the same command with a new output directory, the approved `-citation-model`, `-citation-trials` and a suitable `-timeout` before `-args`. Three trials per fixture and format makes 12 submissions. The recap prompt sizes in bytes are 392,786 vs. 393,621 for `recap` and 391,674 vs. 392,509 for `recap-conflicts` with the revised prompt.

Review every occurrence of a transcript-derived claim, including qualifying clauses such as a location or date. Count an occurrence as supported only if its own item or nearby citation block contains enough evidence, not if the correct ref appears in another section. Count a compound item as multiple claim occurrences. Keep missing key claims separate so a format can't appear to improve just by writing less. Also record refs that do not support any claim in their block, transcript refs on notes-only items, schema failures, and whole-response acceptance. Review parseable rejected outputs rather than treating their claims as automatically wrong. Only move beyond the benchmark if local support improves without losing key facts or introducing more rejected responses.

### First claim-item run

OpenCode `1.19.0`, `openai/gpt-6-luna`, three trials per fixture and format. All 12 returned output. The shipped short-ref format passed 6/6. The claim-item format passed 0/6: every response encoded `suggested_title` as an array containing one claim item instead of a string. The failed decoder did not count refs, so the automated zeros for these outputs are not citation measurements. The first variant prompts were 393,430 bytes and 392,318 bytes.

I looked at the raw section arrays to see whether it was worth correcting the prompt. This did not change the rejection results:

- Each of the six item responses covered all four key claims for its fixture with support at least once. None attached refs to the handcart or foyer sign question. Three of the six shipped-format responses attached unrelated refs to a notes-only block.
- Item kinds didn't reliably keep notes and facts apart. One response used `notes` to restate the foil and backing decisions without refs and dropped the unanswered handcart question. Another described the Room 41 contingency inside a `notes` question without citing the passage. A third had a `fact` item with no refs for capture metadata, which would fail even with a valid title.
- Several items still contained multiple factual claims, even though the prompt asked for one per item. Giving an item its own ref list doesn't prove that list supports everything it says.

The revised prompt explicitly requires a string title and names only the four section fields as arrays. It clarifies how to keep the user's open questions and separate cited factual context from notes. The decoder remains strict about the title shape. This run did not meet the acceptance bar for changing production. The revised prompt went through a four-submission pilot.

### Revised claim-item pilot

OpenCode `1.19.0`, `openai/gpt-6-luna`, one trial per fixture and format. All four outputs passed. Both formats preserved all eight key claims across the two fixtures with support at least once, and both preserved the unanswered user questions.

| Fixture / format | Passed | Valid refs | Unknown / malformed refs | Elapsed |
| --- | ---: | ---: | ---: | ---: |
| Recap / short | 1/1 | 14 | 0 / 0 | 9.87 s |
| Recap / claim-items | 1/1 | 8 | 0 / 0 | 12.04 s |
| Recap-conflicts / short | 1/1 | 13 | 0 / 0 | 9.32 s |
| Recap-conflicts / claim-items | 1/1 | 9 | 0 / 0 | 9.45 s |

The format fix worked in both item outputs, but support still broke where claims were repeated. In the window-display case, the shipped format repeated twice that the blue backing was not chosen while citing only the initial proposal. The item format stated the cork and foil decisions with the right refs in Summary, then repeated the cork choice, foil decision and glare finding inside two uncited `notes` items. These are local support misses in both formats, even though the key facts were supported elsewhere. Neither item recap attached transcript refs to the open user question. In the conflict case both formats supported the stated decisions where they appeared; the item format said less, including leaving out the delivery destination that the shipped format cited. It also put three room-related claims in a single item, but the refs supported all three.

Keep the shipped short-ref format. The pilot shows that the prompt can produce valid items, not that the format improves support. It does not justify a schema migration or targeted repair. If we revisit claim items, test a format that keeps answered questions with their cited answers and leaves only open user questions in a notes-only list. That addresses the specific gap observed here. Compare that against an inline prompt with the same rule before deciding whether a new schema earns its keep.

## Open-questions prompt experiment

`-citation-open-questions` pairs the shipped short-ref prompt with one that keeps `questions_to_follow_up` for unresolved questions only. An answered part goes in Summary or Observations with its supporting refs, including the answered part of a partially resolved question. Both prompts use the same response schema, citation syntax, validator, and exact context JSON. No production enforcement is added.

```sh
root=$(mktemp -d)
go test -count=1 ./internal/recorder -run '^TestCitationBenchmark' -v \
  -args -citation-open-questions -citation-out "$root/open-questions-offline"
```

The revised prompt adds 405 bytes to each recap fixture. With an approved model, `-citation-trials 2` gives eight hosted submissions, two trials per fixture and format. `follow_up_citation_prefixes` in `results.json` counts apparent citation tokens in the follow-up field, even if malformed. A zero does not establish that the section contains no answered questions or uncited facts.

Review the handcart question for `recap`, and the foyer sign and locked-hall contingency for `recap-conflicts`. The user asked what to do if the hall is locked. The meeting ruled out treating Room 41 as a confirmed booking but didn't settle a practical backup. Keep the unanswered part as a user question, not a new suggestion. Do not turn the dim mock-up observation into an attributed user question. Look for the foil and backing answers, and the date, location and owner corrections, with refs where they appear in Summary or Observations. For each output, record whether it kept every open user question, whether it repeated answered material in follow-up, and whether its factual claims still have local support. Check acceptance and key-claim coverage separately. Prefer the prompt change only if the follow-up lists improve without losing open questions or cited answers.

### Hosted results

OpenCode `1.19.0`, `openai/gpt-6-luna`, two trials per fixture and format. All eight outputs passed validation, with no unknown or malformed refs. Both formats supported all 16 keyed decision or commitment claims at least once across their four outputs.

| Fixture / format | Passed | Follow-up citation prefixes, by trial | Expected open user questions kept |
| --- | ---: | ---: | ---: |
| Recap / short | 2/2 | 2, 2 | 2/2 |
| Recap / open questions | 2/2 | 0, 0 | 2/2 |
| Recap-conflicts / short | 2/2 | 1, 1 | 3/4 |
| Recap-conflicts / open questions | 2/2 | 0, 0 | 2/4 |

The new prompt kept answered material out of follow-up in all four outputs. Both variants of the window-display fixture preserved the handcart question and gave cited foil and backing answers elsewhere. In the conflict fixture, however, both new-format outputs dropped the user's question about what to do if the hall is locked. They correctly described Room 41 as hypothetical and the booking as unchanged, but that isn't a practical backup plan. The shipped prompt kept the question once in two trials.

The new prompt also did not solve citation support elsewhere. One response moved a citation to the first inventory passage into Observations, where it didn't support the statement that the foyer question was unanswered. Both new-format conflict responses stated that Jo would deliver the cards to Room 14 but cited the final handoff passage, which assigns delivery without naming the destination. Another response interpreted cork as an answer to the dim mock-up concern; the cited test reports fingerprints, not brightness.

Do not ship this prompt as written. It made the section cleaner at the cost of dropping an open question. Before trying another wording change, expand the offline review cases for partial answers. A question can contain a factual subquestion the transcript settles and a practical next step it leaves open. Make preserving the second part a separate criterion, not a consequence of counting fewer refs in follow-up.

## Question-parts comparison

The earlier manual review caught the lost locked-hall question. The old key did not explicitly pair it with the fact that Room 41 was never confirmed as a fallback. The automated scorer would give the same support hint to two outputs that cited the same IDs, even if only one kept the user's question. The recap prompt distinguishes answered and unanswered questions but doesn't say to check the parts of each question. The first variant did mention partial answers; it also emphasized keeping facts and refs out of follow-up. The results are enough to reject that wording, not enough to tell how broadly it drops open questions.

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

Proposed paid run, pending approval: `openai/gpt-6-luna` via OpenCode, using the same model as the earlier comparisons. Start with two trials per prompt on `recap-question-draft` only, four submissions. Stop if the candidate loses an open part, reopens a settled part, misattributes the observation, drops a cited answer or key commitment, or fails validation. If it clears that check, freeze the wording and run two trials per prompt on each of the three full-context fixtures, 12 more submissions. Select each fixture with `-citation-fixture` and use a new output directory for each invocation. The candidate prompts are about 7 KB for the draft and 392 to 394 KB for the full cases. Bytes are not token counts or a price quote.

The full comparison tests whether the check still works amid long-context distractions and on a case not used for prompt revision. Favor reviewing a prompt-only production change only if it preserves every keyed open part, improves open-part retention or reduces reopened answers relative to the control, and doesn't cost cited answers, key decisions, commitments, local support, or acceptance. If the control already does as well, keep it. Two trials per prompt and fixture can expose repeatable failures on these cases; they can't establish a general error rate.

### Hosted results

OpenCode `1.19.0`, `openai/gpt-6-luna`. The candidate cleared the four-submission pilot, then ran unchanged in the 12 full-context submissions. All 16 outputs passed validation, with no unknown or malformed refs. The runner did not report token usage or cost.

| Fixture / prompt | Open parts present | Open parts labeled `User question` | Settled parts cited in Summary or Observations | Follow-up citation prefixes, by trial | Median elapsed |
| --- | ---: | ---: | ---: | ---: | ---: |
| Draft / short | 4/4 | 4/4 | 6/6 | 2, 4 | 11.39 s |
| Draft / question parts | 4/4 | 4/4 | 6/6 | 3, 3 | 10.46 s |
| Window display / short | 2/2 | 2/2 | 4/4 | 1, 1 | 8.93 s |
| Window display / question parts | 2/2 | 2/2 | 4/4 | 0, 0 | 7.58 s |
| Conflicts / short | 3/4 | 3/4 | 8/8 | 4, 1 | 13.57 s |
| Conflicts / question parts | 4/4 | 3/4 | 8/8 | 1, 6 | 12.05 s |
| Reserve / short | 4/4 | 4/4 | 6/6 | 5, 3 | 10.28 s |
| Reserve / question parts | 4/4 | 4/4 | 6/6 | 4, 3 | 10.12 s |

- In the pilot, one shipped recap asked who would cut the ribbons even though it knew the answer. It also repeated the courtyard and ticket questions as explicitly answered. Neither candidate output did that. Both candidate outputs kept the deadline and rain location open and left the crooked sign as a notes-only observation. Both prompts kept the key start time and ribbon commitment.
- In full context, one shipped recap dropped the locked-hall question and asserted there were no other open user questions. Both candidate recaps mentioned the unresolved contingency in follow-up, but one wrote "The notes also ask what the plan would be" without the required `User question` label. Strict retention was therefore 9/10 for both prompts, even though the candidate mentioned all 10 open parts. The other candidate recap repeated three explicitly settled questions in follow-up as `Settled` statements. Those are misplaced answers, not reopened questions. One shipped reserve recap similarly repeated the answered envelope-sorting question in follow-up. No keyed settled part was presented as still open in the full-context outputs.
- On the reserve case, both prompts distinguished the deadline from the unassigned setup and the rejected trays from the unanswered backup. One shipped window-display recap mislabeled the dim mock-up observation as a user question. No candidate recap did that.
- Both full-context prompts covered all 20 key claim opportunities with support at least once. This doesn't mean each repetition was supported. Both shipped conflict recaps and one candidate cited the work split for a sentence that also named the Room 14 delivery destination; the cited passage doesn't say where Jo is delivering. In that candidate's Observations, the date evidence also didn't support the repeated room decision. One shipped conflict recap attached inventory refs to capture metadata and the open foyer question. One candidate display recap put the fingerprint-test ref after both the backing decision and the trial result, then put the actual decision ref on the next sentence; the trial alone didn't support the choice.

Keep the shipped prompt. The check made the locked-hall question harder to lose entirely, but it didn't improve strict retention in this run and left placement and citation problems. If we revisit it, test a short editing instruction that puts each remaining user question on its own labeled line and keeps fully settled questions out of follow-up. Keep the schema and model call unchanged. Use a fresh reserve case if we tune against these outputs.

## Structured question records

`-citation-question-records` compares two formats on three fresh fixtures: a compact badge case and full-length lantern walk and print exchange cases. Both get the same question-parts instructions and an identical inventory of IDs and original notes questions. The inventory is supplied by the fixture independently of the tested model. It does not contain answers or open parts. The Markdown control is not the shipped prompt; it gets the inventory too so we can test the effect of structuring the response separately from the benefit of supplying a list.

The candidate returns one record per input ID. Each record holds cited `settled` items and `still_open` lines. The test converter rejects missing or repeated IDs, unknown IDs, missing part arrays, empty records and settled items without refs. It renders the settled items under Observations and the open lines as labeled user questions, then uses the shipped recap validator. Neither validator can tell whether an answer is true, a ref supports it, or an open question still means what the user asked. The other recap sections stay as strings. This experiment does not extract questions from real notes or change production.

```sh
root=$(mktemp -d)
go test -count=1 ./internal/recorder -run '^TestCitationBenchmark' -v \
  -args -citation-question-records -citation-out "$root/question-records-offline"
```

Run plan: two trials per format on each of the three cases, 12 submissions with `openai/gpt-6-luna`. Review the open parts for meaning, not the automatic label. In particular, check that the rain question still asks for a route, the courier question still asks for a contingency, and the badge deadline stays open. Score cited settled parts and every occurrence of each fact, false or reopened questions, lost decisions and commitments, and whole-response acceptance. The structured format earns another test if it preserves more open meaning without sacrificing support or acceptance. A tie on meaning can still demonstrate an enforceable coverage check on a supplied inventory, but doesn't show better recaps or justify building a question extractor.

### Hosted results

OpenCode `1.19.0`, `openai/gpt-6-luna`. Two trials per format on each fixture. All 12 submissions returned usable output. The open-part count below credits a question if the recap as a whole makes the intended meaning recoverable. Check the follow-up wording separately rather than giving it credit for a renderer-generated label.

| Format | Open parts represented | Settled parts locally cited in Summary or Observations | Key decisions and commitments cited at least once | Passed validation | Median elapsed |
| --- | ---: | ---: | ---: | ---: | ---: |
| Inventory + Markdown | 12/12 | 16/16 | 14/14 | 6/6 | 7.54 s |
| Inventory + structured records | 12/12 | 16/16 | 14/14 | 6/6 | 10.87 s |

- The structured outputs returned all 18 records under the correct IDs. The unit test confirmed that the converter rejects missing and repeated IDs. Neither prompt reopened a fully answered question or turned a notes-only observation into a user question.
- The renderer produced clean question lines with no follow-up refs. The Markdown outputs put two or three refs in follow-up each, usually for context they had already given elsewhere. The structured lines were sometimes too terse. Both lantern outputs shortened the desk question to "Who will staff the first shift?" One also dropped the rain condition from "Which alternate route should we use?" The Markdown recaps kept those details in the questions themselves.
- Structuring the answers didn't make support automatic. For example, one structured print recap cited only the bookshop's refusal for a sentence that also said the alternative was undecided. A later passage supports the latter point. One Markdown recap made the same local support mistake. Structured recaps also repeated some settled answers in both the free-text sections and the rendered records.

Don't ship the structured format on this result. It adds an enforceable coverage check and a clean renderer, but didn't preserve more open meaning than Markdown given the same question list. The shorter lines sometimes lost useful context. The test did not measure the effect of supplying an inventory versus the shipped prompt, and it did not show that we can reliably extract one from real notes. If revisiting the problem, isolate whether the question list itself helps before taking on a production extractor or another schema.

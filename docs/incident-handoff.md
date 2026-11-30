# Work Mac incident handoff

The goal is a report that another TrailMix checkout can use to reproduce the bug without seeing the meeting. Keep the original evidence on the work Mac. Follow workplace rules for local inspection and export, including use of AI tools. If inspection or export isn't allowed, stop at what is permitted. Don't send meeting artifacts to an AI service or copy them into tool output that an external service receives. Use local commands to extract counts and other safe facts when possible.

## When to use this

A TrailMix error or unexpected behavior reported on the work Mac is enough to start. For example: `Ask failed with "assistant citation P999 was not supplied".` The user doesn't need to request a handoff. Investigate read-only, leave settings and recordings alone, and report what you couldn't verify.

## Investigate locally

- Record the installed TrailMix version, the checkout commit and whether it has local changes. Keep those separate if you can't verify that the running binary came from this checkout. Note OS, editor and runner versions, and provider/model when safe and relevant. Don't dump config, arguments, or environment variables wholesale. Report flags individually only if they're safe and matter to the failure.
- Pin down the expected and actual behavior, the view or command involved, and the state before and after the failure. For example, did capture keep running, did the answers file stay unchanged, and did the previous recap remain available? Ask for help identifying the request if needed. Don't assume the latest recording or request is the right one.
- For Ask or recap, inspect the matching private request directory under `recordings/<recording>/answers/<request>/` or `recordings/<recording>/recaps/<request>/`. The default root is `~/Library/Application Support/TrailMix/`. Use `answer.json` or `request.json` for request state, `prompt.txt` for what was offered to the model, `transcript.json` for the frozen snapshot, and `runner.json` for the decoded reply. For background recap, check status and, if needed, `recaps/job.json` or `recaps/worker.log` locally. Don't paste these files into a report or a chat.
- For citations, compare the decoded reply with the exact citable IDs or aliases in that request's prompt. A later transcript is useful for comparison, but it doesn't establish what the model saw. Note the citation version if present, prompt size, number of finalized entries versus passages actually offered, and counts of valid, unknown, and malformed tokens where you can verify them. Distinguish a runner failure from a reply that TrailMix rejected. If showing a relationship between offsets, use made-up values that preserve the relationship. Being inside a real passage's time range is not proof that it supports the claim.
- Trace the relevant code path and identify a test that could reproduce the failure. Prefer a tiny example with invented text and IDs. Don't retry the real provider or edit a recording, note, or request artifact to gather more evidence.

## Write the report

Create one new `~/Desktop/TrailMix-handoff-YYYYMMDD-HHMMSS.md` file. Include the symptom and impact, relevant versions, what the artifacts established, the likely code path with repo-relative file names, and a synthetic example with the expected result. Mark anything inferred or unverified. If exact reproduction isn't possible, say which safe facts are missing.

Build the report from safe facts and invented examples rather than editing down raw logs. Leave out meeting titles, names, organizations, questions, notes, transcript or audio, model replies, full prompts, credentials, account identifiers, real meeting/recording/request IDs, and absolute work paths. Use placeholders even in errors and commands. Don't attach artifacts, screenshots, or logs. Re-read the report before handing it off. Give the user the path only after that review. The user decides whether workplace policy permits moving it to the personal Mac. Don't email, upload, or push it, and don't assume personal email is an approved transfer channel.

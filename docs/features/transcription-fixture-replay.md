# Replay one selected fixture offline

This developer-only test replays one short, standalone fixture through the production GPT Live and Deepgram Nova-3 WebSocket adapters. By default it runs them one at a time against local scripted peers. Loopback never loads credentials, opens capture devices, or contacts either service. Use it to check the fixture and pipeline, not to rank the providers.

```sh
GOPROXY=off GOSUMDB=off go test -count=1 -v ./internal/transcription \
  -run '^TestExplicitFixtureReplay$' -args \
  -replay-fixture /absolute/path/to/standalone-fixture
```

## Input

Use a newly made, non-sensitive clip. The selected directory must have exactly the following inputs for the replay. The tool ignores other files and does not search for recordings:

| Track | Audio | Timing |
| --- | --- | --- |
| Microphone | `microphone.stream.pcm` | `microphone.stream.jsonl` |
| System | `system.stream.pcm` | `system.stream.jsonl` |

Audio must already be headerless, little-endian signed PCM16 at 24 kHz, with one channel per file. The tool does not convert WAV or CAF, resample, mix tracks, or infer a format from raw bytes. Prepare the fixture in a standalone directory, not in or under a Trailmix recording. Do not point this test at a past meeting.

Each journal uses one JSON object per newline-terminated row. For example, the first 10 ms of one track could be:

```json
{"offset":0,"bytes":480,"start_seconds":0,"end_seconds":0.01,"discontinuity":false}
```

Offsets are contiguous byte positions into that track's PCM file. Both tracks use the same capture-relative time origin. They may start and end at different times. A first row may start late and must set `discontinuity` to `false`. Mark each later forward gap with `discontinuity: true`; do not insert bytes to fill the gap. The validator allows 1 ns of boundary noise and one sample of difference between a row's declared duration and its byte count. Both tracks must be nonempty, the journals must account for every byte, and nothing may extend beyond 90 seconds. The entire fixture is validated and hashed before either adapter starts. Replay uses the in-memory bytes it validated, even if the source files later change.

Optionally add `-replay-reference /absolute/path/to/reference.json` after `-args`. That file holds human-checked text under `microphone` and `system`. The report includes it and its hash for reference. It does not score against the scripted text. Accuracy, phrase errors, names and numbers, and correctly readable preview delay are unscored in loopback.

## Artifacts and measurements

The test prints a fresh, owner-only `trailmix-fixture-replay-*` directory under the system temporary directory. It retains `comparison.json` and separate `openai/` and `deepgram/` trees, even if a run fails. Each tree contains its own queue copies, intent, durable passages, status, and usage ledger. Remove the directory when finished. These artifacts are not meeting evidence and must not be used with recording retry.

The publisher writes each PCM span before its exact journal line, when the span ends on a shared monotonic clock. The report records per-track final text and ranges, incomplete ranges, capture-end-to-final timings, stop-to-drain, append backlog and locally confirmed or uncertain wire bytes. Backlog counts published capture bytes without durable local append confirmation. OpenAI short-turn padding counts toward wire usage, not capture backlog. The loopback peers check OpenAI turn bytes and Deepgram epoch hashes against the selected fixture. A local socket write is not proof of provider receipt or billing.

The output says `paced_loopback`. Timings describe the local pipeline. The peers choose the text, so omissions, duplicates, names, numbers and delay to correctly readable text cannot be inferred from the result.

## Hosted preflight and separate approval

Use a newly made, non-sensitive clip that everyone involved has agreed can go to both providers. Prepare the human reference described above and an explicit `phrases.json` with one to sixteen phrases per track. Each phrase must appear exactly once in its track's reference. Mark the capture-relative time at the end of each spoken phrase:

```json
{
  "microphone": [{"text":"Ada 42", "end_seconds":3.1}],
  "system": [{"text":"Grace Hopper", "end_seconds":5.6}]
}
```

Check the applicable privacy and region terms before preparing the plan. This test uses the production OpenAI and Deepgram default services. It cannot select a regional endpoint or override a URL. It always sets `mip_opt_out=true` for Deepgram. Verify the rate for that option on your project and whether your remaining credit applies. Verify OpenAI billing separately. A credit balance is not an enforced cap.

Save a `hosted-plan.json` like this. The URLs and values below are placeholders; the test refuses zero or missing rates and out-of-date pricing. Set `privacy_and_region_reviewed` to `true` only after doing that review. Specify a conservative USD rate in millionths of a dollar per submitted audio minute. The per-socket allowance must cover any applicable session minimum, billing increment, or other fixed charge the minute rate omits. Use zero only if you have confirmed that no such allowance is needed. Do not run if these two numbers cannot bound the applicable estimate. Do not include keys, account details, or URLs with private parameters.

```json
{
  "version": 1,
  "max_submitted_milliseconds": 0,
  "max_estimated_microusd": 0,
  "destinations": {
    "openai": {
      "model": "gpt-live-transcribe",
      "source": "https://example.com/replace-with-pricing-source",
      "checked_on": "YYYY-MM-DD",
      "microusd_per_submitted_minute": 0,
      "extra_microusd_per_socket": null,
      "privacy_source": "https://example.com/replace-with-privacy-source",
      "privacy_and_region_reviewed": false
    },
    "deepgram": {
      "model": "nova-3",
      "source": "https://example.com/replace-with-opt-out-pricing-source",
      "checked_on": "YYYY-MM-DD",
      "microusd_per_submitted_minute": 0,
      "extra_microusd_per_socket": null,
      "privacy_source": "https://example.com/replace-with-privacy-source",
      "privacy_and_region_reviewed": false,
      "mip_opt_out": true
    }
  }
}
```

Run preflight first. This command does not read credentials or connect to either service:

```sh
GOPROXY=off GOSUMDB=off go test -count=1 -v ./internal/transcription \
  -run '^TestExplicitFixtureReplay$' -args \
  -replay-fixture /absolute/path/to/standalone-fixture \
  -replay-reference /absolute/path/to/reference.json \
  -replay-phrases /absolute/path/to/phrases.json \
  -replay-hosted-plan /absolute/path/to/hosted-plan.json
```

Preflight prints both destinations, the exact hashes, the per-track wire allowance and the aggregate estimate, including OpenAI padding and the planned socket allowances. It refuses a plan above either cap. After explicitly approving this exact clip for both providers and the printed limits, run the same command once with `-replay-confirm-upload TOKEN` appended. The token binds the approval to the inputs and plan. Do not reuse it for an extra trial. Only the confirmed command uses the saved app credentials. It reserves audio against the preflight ceilings before each write, includes uncertain submissions, disables OpenAI renewal and replay, and stops if a run fails. No automatic retries or fallback. The estimate is not an invoice cap.

In the `paced_hosted` report, look for annotated phrases with zero final matches or more than one. Review the complete text against the reference, especially numbers written in a different form. Matching ignores case and punctuation but does not normalize number forms. Preview delay is time from the annotated phrase end to its first exact match in a stored provisional item. A null means no such preview was observed, even if the final text is right. A matching preview can still change. This measures stored text, not rendered UI or word timestamp alignment. One clip does not qualify a backend for long meetings.

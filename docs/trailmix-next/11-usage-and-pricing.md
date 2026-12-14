# Usage estimates

## Shipped baseline

`internal/transcription/usage.go` counts 48,000 PCM bytes per second per track, including wire padding. The compiled OpenAI rate is $0.017 per submitted minute. Deepgram has no cost estimate in this ledger. These are code facts, not verified tariffs. Attempts lack reliable timestamps.

## Approved direction

Build read-only usage reporting from existing ledgers before adding new telemetry.

Group by:

- Provider.
- Model.
- Purpose.
- Meeting.
- Attempt.
- Track.
- Live or replay.

Report known estimates separately from:

- Unknown pricing.
- Unknown units.
- Legacy incomplete history.
- Uncertain sends.
- Unavailable assistant telemetry.

Never represent unknown cost as zero.

Never describe estimates as provider invoices, remaining subscription quotas or account balances.

Introduce dated rate snapshots for future accounting.

Do not silently apply current rates to historical attempts.

Separate meeting-date reporting from actual attempt-date reporting.

Future assistant telemetry should record profile, model, purpose, attempt timestamps, usage provenance, available token counts and billing uncertainty without retaining prompt content in the accounting record.

## Proposed report

Give a known subtotal with its currency, covered attempts, excluded records and reasons. Example: 2,880,000 written bytes on each track means two submitted minutes, not two elapsed minutes. At the compiled rate that would be $0.034 for a matching rate period. Count a full replay again. Show a pending reservation separately, never as confirmed receipt. A damaged ledger must not hide transcript evidence.

Label a date filter as meeting date or attempt date. Put undated attempts in an explicit unknown bucket for attempt reports. Future rate records need effective dates, source, currency, unit and model. Keep audio minutes distinct from assistant input and output tokens. No balance checks or invoice claims.

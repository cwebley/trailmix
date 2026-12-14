# Coverage and health

## Shipped baseline

`recapCoverage` in `internal/recorder/recap.go` adds a generic warning for any pending range, even a tiny tail. Capture warnings are separate. See `TestRecapCoverage` and `TestCompleteTranscriptRetainsCaptureFailure`. No cause for the reported frequency has been established.

## Approved direction

Build one shared structured coverage assessment.

Use it for:

- CLI.
- Meeting catalog.
- Menu.
- Neovim.
- Recaps.
- Questions.
- Agent skill.

Distinguish:

- Capture outcome.
- Track availability.
- Finalization.
- Confirmed capture gaps.
- Unsubmitted ranges.
- Uncertain submissions.
- Unfinalized ranges.
- Remaining provisional text.
- Missing telemetry.
- Actual unavailable evidence.

Report track, duration, location, timing and reason when available.

Illustrative display:

```text
Recording              Completed normally
Duration               45:00

Transcription
  Microphone           Complete
  System               0.9s unconfirmed

Assessment
  One short unconfirmed interval at the end
  of the recording.
```

Do not infer transcription accuracy from interval coverage.

Do not silently classify unknown or unfinalized audio as confirmed silence.

Consider presentation categories such as complete, minor uncertainty, incomplete and unknown, with underlying evidence retained.

Minor notices should not dominate the recap. Significant failures should remain prominent.

Capture failure and successful transcription of the available audio remain independent facts.

## Proposed assessment

Keep facts per track and stage: state, reason code, source, known bounds on the capture clock and optional duration. Use half-open intervals. Union overlapping intervals of the same kind before totaling. Never sum simultaneous tracks into elapsed meeting time. Where telemetry gives only bytes, report an uncertain quantity without inventing its location. Keep textless confirmed finals distinct from missing finals and provisional text out of evidence.

A complete replay over truncated audio must retain the capture warning. A 0.9 second unconfirmed tail and a long mid-call gap deserve different summaries, but neither can disappear. Test both before setting thresholds. Missing evidence cannot establish that a topic went unmentioned.

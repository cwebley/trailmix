# ADR 0002: Prototype echo cancellation on derived audio

Status: Proposed. Wait for [ADR 0001](0001-measure-speaker-bleed.md) to establish an acoustic case worth addressing.

## Decision

Build a standalone offline comparison, not a new recording mode. Try WebRTC Audio Processing Module (APM) first because it accepts an explicit playback reference. Use captured System audio as the candidate reference and produce a new Mic file from the *same* original input for comparison. In the first run enable only echo cancellation, not gain control or noise suppression. No TrackWriter, provider pin, canonical queue, or retry changes.

## What we need

- Synthetic paired CAFs and their timing journals from ADR 0001. Mark quiet, playback-only, local-only, overlapping speech, and genuine repeats. Add a test with known delay and a gap to catch alignment bugs independently of the room. Keep the next room or output route for a follow-up, not tuning.
- A small offline CLI or test executable with an APM version pinned. Spike the build on the development Mac before integrating anything. Record build tooling and license notices; verify arm64 and x86_64 packaging only before a live/release proposal. Keep WAV/CAF and metrics in a scratch directory outside any recording. Accept explicit input paths, never discover an active or recent meeting.
- A reader to convert audio to a supported rate and walk each journal on the shared timeline. Start with 48 kHz and roughly 10 ms frames, retaining the original System channels for a comparison if the downmix performs badly. The integer APM API requires matching supported native rates, and 24 kHz PCM16 is not one of them. Resample after processing if producing a TrailMix-compatible synthetic fixture.
- Explicit reference and capture inputs to `ProcessReverseStream` and `ProcessStream`. Use a bounded reference buffer and an initial delay estimate from the timed capture and playback-only windows. Track alignment drift, preserve gaps and frame-to-time mapping, and record when processing resets or bypasses because reference data is missing or unreliable. Don't hide that difference by dropping samples. A shared origin is not proof of good alignment. System may differ from what actually reached the speaker.

## Compare and decide

Compare raw and processed Mic at matched times, with clip identities hidden from the listener where practical. In playback-only windows measure residual echo relative to the raw echo and noise floor; uniform attenuation alone doesn't qualify as success. In local-only and overlapping windows, check intelligibility and exact recovery of premarked local names, numbers, negation, and a quiet interruption. Record clipping, processing time per block, buffering and how it recovers after a gap. Run the headphone capture as a low-echo control to check that processing doesn't unnecessarily degrade it.

Proceed to a live-design ADR only if the processed feed gives a clear repeatable reduction in remote echo, preserves the marked local content and intelligibility in overlap, and handles gaps without stretching or dropping the clock. Record regressions as well as improvements. If ASR comparison is needed later, use only approved synthetic fixtures and a separately approved hosted plan through the [fixture replay workflow](../features/transcription-fixture-replay.md). Loopback verifies queue and adapter behavior; it doesn't measure recognition quality.

## Alternatives and future constraints

- **Apple voice processing through AVAudioEngine / VoiceProcessingIO:** worth a short isolated comparison if easy to configure. Apple's descriptions cover real device I/O, noise and gain processing, and ducking; they do not establish that a recorder-only app can cancel another app's playback. Verify pinning and effects on playback. Don't reroute or replay meeting audio just to supply a reference.
- **Core Audio process taps:** compare if ScreenCaptureKit's reference is demonstrably wrong or poorly scoped. A tap obtains outgoing audio, not cancellation. It adds permissions and aggregate-device lifecycle work.
- **Mute Mic whenever System is active:** reject. It loses precisely the overlapping local speech we need to preserve.

Live work would need a bounded worker off the capture callback, route-change and failure handling, derived-feed versioning and provenance, and clear raw bypass behavior. The helper's `prepare-stream` rebuilds from original CAFs and rejects differing canonical PCM. Normal retry also protects against wiping all text from a previously nonempty track. An echo-only track can correctly become textless after processing. Keep originals and normal retry semantics; design a separate derived path and explicit citation behavior before proposing deployment.

## Sources

- [WebRTC APM API](https://webrtc.googlesource.com/src/+/refs/heads/main/api/audio/audio_processing.h) documents block sizes, render input, delay contract, and integer sample rates.
- [ICASSP 2023 AEC Challenge](https://www.microsoft.com/en-us/research/publication/icassp-2023-acoustic-echo-cancellation-challenge/) evaluates single and double talk and uses listener assessment. It supports testing both conditions, not adopting its latency target as ours.
- Apple: [AVAudioEngine voice processing](https://developer.apple.com/videos/play/wwdc2019/510/), [voice processing and ducking](https://developer.apple.com/videos/play/wwdc2023/10235/), [Core Audio taps](https://developer.apple.com/documentation/coreaudio/capturing-system-audio-with-core-audio-taps). TrailMix: [queue repair](../../native/Capture.swift) and [retry](../../internal/transcription/retry.go).

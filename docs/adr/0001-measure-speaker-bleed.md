# ADR 0001: Measure speaker bleed with paired captures

Status: Proposed

## Context

Similar text on Mic and System could come from speaker bleed, a digital mix, repetition by another speaker or transcription errors. Text alone cannot distinguish them. TrailMix captures separate ScreenCaptureKit outputs and maps them to one host clock. Separate streams and a shared clock do not prevent acoustic coupling or guarantee that the same sound lines up sample for sample.

## Decision

Run a **speaker baseline** and a **wired-headphone control** as two separately reviewable tasks in one paired experiment. Capture only, with a pinned physical Mic and a prerecorded invented speech clip. Do not edit settings, use a past meeting, or run hosted transcription. Use an approved local setup and get consent from anyone speaking.

1. **Speaker baseline, without headphones.** Use built-in speakers and the Mic you want to test. Put the Mac and speaker at fixed positions. Record 30–60 seconds containing a quiet lead-in, playback only, local speech only, then intentional overlap. Put unique scripted phrases and numbers on each side. Include a deliberate near-time readback or later repetition so that a recording of a real second utterance isn't mistaken for echo.
2. **Headphone control.** Repeat with wired headphones as the only playback output. Keep the Mic device, input level settings, clip and timing, and speaker position as unchanged as possible. Verify the headphones didn't switch the Mic. Use the same application and digital playback gain where practical. Check that System actually contains the clip in both trials; do not count a silent System capture as a successful control.
3. **Repeat the speaker baseline.** Verify that the effect returns. If needed and approved, do a second pair in a test call. Keep standalone playback first so the conferencing application's routing isn't a confound. Bluetooth and external speakers are separate follow-ups, not substitutes for the first control.

Before starting, confirm no live meeting is recording. Use a short, absolute, private scratch `TRAILMIX_HOME` for the test and keep it set for all test commands so that `stop` targets the test recorder. For each take, choose a new output directory under an existing private test directory. Run `trailmix devices`, then `trailmix record --mic MIC_ID --output NEW_PATH` without `--transcribe`. Check `trailmix status` before playing the clip, confirm the intended Mic and both tracks, and use `trailmix stop` only for your test session. See [capture-only setup](../../README.md#test-capture-before-adding-a-provider). Record CLI/helper version if verifiable, OS, route and Mic type, approximate clip position and playback level, and any gaps or changes. Don't share device IDs or private paths in findings.

## Readout and next decision

- Listen to Mic and System independently around the playback-only and overlap intervals. Use the CAF timing journals to place observations on the shared capture clock. Optionally measure peak normalized correlation and plausible lag over several voiced windows of the known clip; report it along with Mic level relative to quiet and local-only controls. Don't compare same byte offsets, treat a correlation peak as proof by itself, or infer word timing from a buffer's timestamp.
- **Bleed supported:** identifiable playback speech or a repeatable correlated copy in Mic on the speaker runs falls substantially towards the noise floor on headphones, while System still contains the clip and Mic still captures local speech. Save synthetic-only fixtures and go to [ADR 0002](0002-prototype-derived-echo-cancellation.md).
- **Copy persists:** verify actual output, input route, and absence of other speakers. Compare standalone app versus test call and check for a digital monitor mix or virtual input before adding AEC. An unusually clean copy or fixed lag is a clue, not a diagnosis.
- **No usable signal or conflicting runs:** mark inconclusive. Repeat at a realistic speaker level and position. If audio consistently does not support a repeat but text does, investigate provisional versus final text and ASR separately. The capture-only test cannot measure provider accuracy.

Keep raw synthetic audio and journals in private scratch storage for ADR 0002. Record only a sanitized summary of observations and the decision in the repo. No hosted calls, default device changes, or product code changes are part of this ADR.

## Sources

- [Apple's ScreenCaptureKit session](https://developer.apple.com/videos/play/wwdc2024/10088/) describes separate system and Mic capture.
- [TrailMix capture helper](../../native/Capture.swift) implements the separate files, timestamps, and device selection.

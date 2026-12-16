# Privacy and storage

## What leaves your Mac?

- `record` without `--transcribe` captures locally. System audio can include other apps. Keep confidential notifications and unrelated playback out of the recording.
- `start`, `quick` and `record --transcribe` can send both tracks to the [transcription provider](transcription.md). Retry resends the recording from the beginning.
- [Recaps and questions](assistant.md) can send notes and transcript text to your assistant, including unsaved notes. Automatic recaps are enabled by default for workspace meetings. Disable them with `trailmix config set recap.enabled false` before starting a meeting.
- Notes, exports, assistant requests and recordings can contain sensitive information. Check whether the directories you choose sync to another device or service.

## Files alongside your notes

```text
12-45-02.md
12-45-02.transcript.md
12-45-02.answers.md
```

The transcript sidecar is generated after stopping a transcribed workspace meeting, after retry, and before asking. It contains finalized passages, stable IDs, source labels, and incomplete-range status. It is a generated, replaceable export; edit your main note instead. Audio and original evidence remain in recording storage. An unrelated file or symlink at either sidecar path is rejected rather than overwritten.

For an older meeting, or to refresh the export explicitly:

```sh
trailmix transcript --meeting MEETING_ID --export
```

The main note and transcript sidecar can then be searched together by an external agent. The answers file is created on the first successful answer; subsequent answers append while preserving existing saved text.

Capture health is separate from transcription health. A `complete` transcript means transcription finished for the saved audio, not that the whole conversation was captured. Transcript snapshots and exports include capture failure or interruption warnings and the last observed captured time when available. Wall-clock boundaries use the native audio clock's recorded wall-clock origin, not recorder launch time. Recordings without that origin retain relative audio times but omit wall-clock estimates. The assistant also receives that capture-health context. A missing interval cannot be recovered by retry unless its audio was actually saved. These warnings report known capture failures; they do not add automatic restart, a stalled-audio watchdog, or desktop notifications.

## Local files and timing

By default, recordings live under `~/Library/Application Support/TrailMix/recordings/`. Every recording has its own directory, printed by the CLI.

| File | Contents |
| --- | --- |
| `microphone.caf` | Selected microphone's PCM audio in its native format. |
| `system.caf` | System PCM audio, requested at 48 kHz stereo. Includes unrelated playback too. |
| `microphone.timeline.jsonl` | Per-buffer microphone file-frame ranges and meeting-relative timestamps. |
| `system.timeline.jsonl` | Equivalent mapping for system audio. |
| `capture.json` | Actual microphone identity and monotonic capture origin. |
| `meeting.json` | Recorder-owned stable ID, also available for capture-only recordings. |
| `session.json` | Meeting identity and optional note association, recording format and state, actual microphone, track statistics, elapsed time, and any error. |
| `recording-format.json`, `transcription-pin.json` | Version marker and nonsecret backend, model and segmentation policy. New recordings write intent before opening capture. |
| `capture.log` | Native framework diagnostics. |
| `capture.lock` | Native process lock, held until capture finalization finishes. |
| `microphone.stream.pcm`, `system.stream.pcm` | Optional durable 24 kHz mono PCM16 provider input queues. |
| `microphone.stream.jsonl`, `system.stream.jsonl` | Published PCM byte ranges mapped to the meeting clock, including capture discontinuities. |
| `*.stream.error` | A native conversion or queue-write failure, cleared only after successful reconstruction. |
| `transcription/meeting.json` | The same meeting ID plus segmentation version. Legacy transcription IDs are retained. |
| `transcription/*.turn.json` | Durable turn ranges and locally detected silence. |
| `transcription/*.passage.json` | Finalized passages from live transcription. Retry removes superseded passages after publishing a replacement. |
| `transcription/status.json` | Transcription state for the live session. |
| `transcription/recovered.json` | Current transcript after retry, with time and track anchors for older citations. |
| `transcription/usage.json` | OpenAI and Deepgram per-attempt accounting. Confirmed local writes include padding and replay. An append reserved before a crash may remain uncertain and is excluded from estimated cost. Neither number proves provider receipt, billing, or final coverage. |
| `recaps/job.json` | Durable one-meeting recap job state, attempt counts and source notes snapshot. |
| `recaps/worker.log` | Private detached-worker diagnostics. |
| `recaps/REQUEST_ID/` | Retained recap inputs, finalized evidence snapshot, prompt, runner output and result. |
| `recaps/latest.json` | Latest successful recap, independent of whether it was inserted or saved in the note. |
| `recaps/title.json` | First selected automatic title, naming state, and known editor/recovery safeguards. |

CAF files appear when the first audio buffer arrives. Permission failures can leave a session record without audio files.

Storage also contains `meetings/<id>.json` associations and `latest-meeting.json`, independent of the latest low-level recording. `live: true` means status was obtained from the recorder socket; disk snapshots report `live: false`. A recording can be stopped with degraded transcription, so inspect capture and transcription state separately. Lifecycle commands share a workspace lock to prevent duplicate note and editor creation.

To listen after stopping, substitute the directory printed by the CLI:

```sh
afplay '/path/to/recording/microphone.caf'
afplay '/path/to/recording/system.caf'
```

Both tracks use the same capture origin. The helper converts sample timestamps from the stream's synchronization clock into host-clock time, then subtracts that origin. It does not timestamp audio by callback arrival time.

The CAF files concatenate received buffers. **Use the timeline files for alignment**, since the first samples can arrive at different offsets and a track can contain gaps. Each row includes `file_frame`, `frames`, `start_seconds`, `end_seconds`, `sample_rate`, and `discontinuity_seconds`. Discontinuities larger than 2 ms are counted; positive values denote gaps and negative values denote overlaps. Resampling maps output frames back through each captured buffer's timestamp, retaining drift between the audio sample clock and meeting clock. The converter compensates its filter delay and drains trailing samples before a gap or stop. No silence is inserted to conceal missing audio.

Status refreshes approximately once a second. A missing or stale track produces a warning after a few seconds; silence can also cause sparse system-audio delivery. A disconnected selected microphone or an audio-format change ends the recording with a failure rather than silently changing the file's format. Seamless device switching is not implemented. A stopped session's success means the helper finalized its files, not that both sides were intelligible.

If the Go recorder crashes, its closed control pipe asks the helper to stop. A later `status` labels an unfinished session `interrupted`. Completed writes remain on disk; automatic recovery or repair is not implemented.

[All guides](README.md)

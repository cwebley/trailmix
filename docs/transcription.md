# Streaming transcription

With consent, choose a provider for both audio tracks. Transcription can incur charges. [Recaps](assistant.md) use a separate assistant and run automatically by default after a workspace meeting. Choose **one** start command per recording.

OpenAI GPT Live and Deepgram Nova-3 both stream live into the same transcript panel. Save a direct API key for the backend you want:

```sh
trailmix auth deepgram status   # Check for a locally saved key
trailmix auth deepgram          # Only needed if the key is not saved
trailmix config set transcription.backend deepgram
trailmix start                  # Uses the saved default
# Or, instead of the previous start, with an OpenAI key:
# trailmix start --backend openai
```

`trailmix config show` shows the default. Setting it checks for a saved key without calling the provider. `quick`, `start`, `toggle` when starting a meeting, and `record --transcribe` use the default. `start --backend` and `record --transcribe --backend` override it for a new recording only. Existing settings keep OpenAI unless you change them. Logout leaves the selection intact; missing credentials degrade transcription while audio capture continues. There is no automatic fallback and the default does not change older recordings.

For OpenAI, save or check the key with:

```sh
trailmix auth
trailmix auth status
```

`auth` prompts for the key without displaying it. Run it again to replace the saved key. Empty input, Ctrl-C, or an interrupted prompt leaves existing credentials intact. The command requires an interactive terminal and accepts no key argument. `auth status` reports whether a key is saved and its file path, without showing the key. Saving a key does not verify provider access.

Use a direct project key from the [Deepgram Console](https://developers.deepgram.com/docs/create-additional-api-keys) for Nova-3. An OpenRouter key will not work for live transcription. The credentials live in separate files, `credentials.json` for OpenAI and `deepgram-credentials.json` for Deepgram, under `$XDG_CONFIG_HOME/trailmix/` if XDG is absolute or `~/.config/trailmix/` otherwise. The backend preference lives in `settings.json`, not in either credential file.

TrailMix creates the credential directory with `0700` permissions and the plaintext files with `0600` permissions. Replacing one key leaves the other alone. The recorder reads the saved key directly. It does not import `.env`, fall back to an environment key, or pass the key to the capture helper.

Use `trailmix auth logout` for OpenAI and `trailmix auth deepgram logout` for Deepgram. Logout removes only the local key for that provider, leaving the other key and backend preference alone. It does not revoke the key with the provider. A recording already in progress keeps its loaded key until it stops.

Then start a new recording:

```sh
trailmix record --transcribe --mic 'MICROPHONE_ID'
trailmix status
trailmix transcript
trailmix stop
trailmix transcript
```

Substitute a current microphone ID from `devices`, or omit `--mic` to use the configured or system-default input. Check for `recording` before speaking. `record` without `--transcribe` keeps the capture-only workflow. High-level `start` enables live transcription.

## Live audio and transcript health

Both backends send microphone and system audio over separate encrypted streams. Check workplace policy and get any required consent before sending either track. Nova-3 uses English streaming with `mip_opt_out=true`. That flag does not replace a review of your account terms. Nova-3 interim text can change; only reconciled final intervals become saved evidence. TrailMix skips conflicting overlapping finals without stopping the stream. Per-track status counts them as `overlapping_finals`, and uncovered audio stays pending. A clean close does not fill an unmentioned tail. `status` identifies the backend and model pinned to the recording. The helper saves original CAF audio and a second, mono signed PCM16 queue at 24 kHz. Go reads that queue independently of capture. Network delays do not block the native audio callback. The queue uses about 346 MB per hour for two continuously delivered tracks, in addition to the original CAF files and timing journals. CAF keeps each device's delivered format: system audio arrives as 48 kHz stereo 32-bit float, about 1.4 GB per hour, and a 48 kHz mono float microphone adds about 0.7 GB per hour. A three-hour meeting can therefore use roughly 7 GB.

For GPT Live, the local energy detector closes a turn after 600 ms below RMS 0.008, or after 15 seconds of uninterrupted audio. Capture gaps also close turns. Audio is sent while the turn is open. Entirely below-threshold turns are cleared rather than turned into evidence. This is a simple detector to evaluate on the real headset and call audio; quiet speech can be missed. A trailing speech turn shorter than 100 ms gets provider-only zero padding. Its evidence range excludes that padding.

`transcript` prints finalized text in capture order, followed by incomplete ranges and provisional text. Textless finals count toward coverage and remain in `transcript --json`, but do not appear in the editor, plain-text output, or Markdown export. Run it again to refresh. `status` includes per-track transcription health, incomplete ranges, submitted duration, estimated cost, and final counts. Source labels are `microphone` and `system`, not speaker names. Passage ranges identify submitted audio, not individual word timestamps.

If Deepgram returns a final beyond the submitted audio, the track error includes its stream-relative start, duration, and end, the number of samples submitted, the fractional overrun, and the samples already queued ahead. The counts use the 24 kHz PCM stream. This diagnostic contains no transcript text. Find it in `trailmix status --json` or the transcript panel's `d` view.

On stop, the helper drains its resamplers and closes the local files. Go then allows up to 12 seconds for remaining network work. A stopped recording can have degraded transcription; check both states. Missing credentials, rejected sessions, disconnects, and finalization timeouts retain local audio. Neither backend automatically retries after an unexpected network failure. GPT Live can roll over a planned session at the provider's expiry timestamp or after a conservative 55-minute lifetime, preserving the meeting clock.

## Retry a recording

After stopping a recording, use its saved provider credential to retry transcription:

```sh
trailmix retry
# Or choose a recording explicitly:
trailmix retry --output '/path/to/recording'
trailmix transcript --output '/path/to/recording'
```

Retry uses the recording's original pin, never today's default. It validates the persisted identity and intent before loading a credential or rebuilding audio. A verified historical recording without a pin receives a legacy OpenAI pin. Missing or contradictory version-2 metadata blocks retry; don't use an older CLI to bypass that check.

Retry waits for exclusive access to the recording through locks, reporting an error if capture or another retry is active. It reconstructs the streaming queue from CAF and the original timing journals, checking that existing PCM bytes match before replacing it. Corrupted original audio or a truncated original capture journal needs investigation rather than a guessed reconstruction. Retry refuses a journal that does not cover every recorded frame, including one a crash left cut at a line boundary. Recordings made with the older capture-only binary lack the native lock file and are not supported by this retry command.

Retry sends both saved tracks from the beginning on either backend, including audio that already has a transcript. The provider may charge for the full replay. Deepgram uses `mip_opt_out=true`; expect near real-time replay due to [Deepgram's streaming rate limit](https://developers.deepgram.com/docs/recovering-from-connection-errors-and-timeouts-when-live-streaming-audio).

Retry replaces the current transcript in one step only after a complete replay. Cancellation, provider failure, and incomplete ranges leave the current transcript in place. Retry also keeps it if a previously transcribed track comes back with no text. After a replacement, old citations keep their original meeting time and track but open the recovered wording rather than the original text.

## Provider facts checked September 23, 2026

- The [Realtime transcription guide](https://developers.openai.com/api/docs/guides/realtime-transcription) recommends `gpt-live-transcribe`, a transcription session with `session.update`, 24 kHz PCM, and client-side turn commits. This model does not support server VAD, word timestamps, confidence scores, or speaker labels.
- The [server events reference](https://developers.openai.com/api/reference/resources/realtime/server-events) supplies committed item IDs and transcript events. Finals can arrive out of turn order. TrailMix binds commit acknowledgments to local turns, then reconciles finals by item ID within each connection.
- The [model page](https://developers.openai.com/api/docs/models/gpt-live-transcribe) lists $0.017 per input audio minute and rate limits for paid tiers. Two continuously submitted tracks estimate to $2.04 per meeting hour, before retry overhead. Local duration-based estimates and provider usage are retained; neither is a verified invoice total.
- The [Realtime lifecycle guide](https://developers.openai.com/api/docs/guides/realtime-conversations) gives a general 60-minute session limit. TrailMix also respects an earlier returned `expires_at`. Hosted session rollover remains untested.

[Deepgram's listed Pay as You Go rate](https://deepgram.com/pricing) for Nova-3 English streaming is about $0.58 per meeting hour with two continuously submitted tracks, before credits or taxes. Deepgram says [opting out of model improvement does not change listed Pay as You Go or Growth rates](https://developers.deepgram.com/changelog/2026/3/5). TrailMix reports submitted and uncertain audio durations for Deepgram, not an estimated bill. Published rates can change, and recap and Q&A costs are separate.

[All guides](README.md)

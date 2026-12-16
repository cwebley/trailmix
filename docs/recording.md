# Recording and stopping

`trailmix record` saves microphone and system audio locally. It does not open a note or send audio for transcription unless you add `--transcribe`. Get permission to record both tracks, including unrelated sounds playing on the Mac.

## Low-level recording

```sh
# Select the system's current default microphone at recording start.
trailmix record

# Check startup, elapsed time, and whether both tracks receive audio.
trailmix status

# Stop capture and finalize the local files.
trailmix stop
```

`record` is the former low-level `start` command. It launches a detached Go process and returns. Closing the terminal leaves it recording. Run `status` or `stop` from any terminal using the same executable and storage configuration. A second `record` returns the current recording's status without opening another session. The background process exits after this recording ends.

`record` may initially report `starting` while macOS checks permissions. Only `recording` means ScreenCaptureKit has started. Check that both `tracks.microphone.frames` and `tracks.system.frames` increase while speaking and playing audio. `peak` is the latest buffer's linear amplitude, not a decibel measurement; `peak_max` is the maximum over the recording. Level measurement handles floating-point and integer PCM, including 16-bit Bluetooth input. An all-zero track can have increasing frame counts. Status warns if a track has received only silence after three seconds, but listen to both recordings too.

macOS may request access to **Microphone** and **Screen & System Audio Recording**. If capture fails, enable the relevant permission under **System Settings > Privacy & Security** for TrailMix Capture or the app macOS attributes the launch to, such as your terminal. Follow any macOS quit/reopen instruction, then start a new recording. The helper uses a ScreenCaptureKit display filter to capture system audio; it neither registers a video output nor saves screen images.

Choose a specific microphone by its ID from `devices`:

```sh
trailmix record --mic 'BuiltInMicrophoneDevice'
```

Connect Bluetooth headphones before listing devices. To use their microphone, select its listed ID. To listen through Bluetooth while using the Mac microphone, keep the Mac's ID and select your headphones as the meeting app's output. The recorder does not change your input or output settings.

To choose an output location:

```sh
trailmix record --output "$HOME/Desktop/trailmix-audio-test"
```

The directory must not exist, and its parent must exist. TrailMix refuses to reuse an existing directory.

## Check the recorder and target Stop

Use `trailmix status --brief --json` for a read-only snapshot. Check `schema_version: 1`, `observer_version: 1` and `phase` even on exit 0. A verified writer returns both IDs and a `sample` with targeted control capability, capture seconds, clock age, microphone and system buffer health, and transcription state. Starting includes a pending reservation. Stopping and finalizing do not confirm a successful save. A failed writer reports a reason without private error text.

The socket deadline is two seconds. Only `idle` confirms the writer guard was free at observation. If the socket is absent or refuses the connection, TrailMix checks the existing guard with a nonblocking shared lock and releases it immediately. No guard file means `unknown`. The probe never creates one or reads history. Treat `unknown`, `unreachable` and `stale` as uncertainty. Poll at most once a second, one request at a time. Freeze elapsed time at the last confirmed value. Discard control on sleep, restart or failed reads, and after five seconds of sample or recording clock age, counting request time. Never use a replacement writer's IDs for an earlier click.

For a stop tied to one writer, first run `trailmix status --identity`. This read-only probe returns JSON with `meeting_id` and `instance`, even for capture without notes. Keep the pair you verified. Run `trailmix stop --meeting ID --instance TOKEN --json` with those exact values. Omit `--json` for text. An `accepted` result means the writer latched stop. It does not confirm file finalization, transcription drain or persistence. Configured export, transcription and paid recap work can still run.

Both commands use a two-second socket deadline. On exit 1, check the result: `target_mismatch` means the writer rejected the pair, `unsupported_recorder` means the recorder lacks this protocol, and `no_verified_writer` does not prove idle. After `indeterminate_delivery`, stop may already be underway. Probe again and compare both IDs. Check recording status separately. Disappearance does not prove success. Never substitute a new pair, plain `stop` or `toggle`. Plain `stop` is global. It cancels a `pending` start before capture or waits for the writer to finish. It doesn't wait for the editor or focus. If it reports `recorder_transition`, check `trailmix status` before taking another action. Don't retry blindly or use `toggle`. A cancelled start can leave a note or prepared reservation.

## Check your audio setup

With consent, make a short local test recording. Speak and play a non-sensitive clip. Stop, then [listen to each track](storage.md#local-files-and-timing). Try the microphone and headphones you plan to use. Check the microphone track for playback bleed and compare timing across the two files. If a headset disconnects, check `trailmix status` for missing audio or an unexpected route change. Stop if capture continues.

[All guides](README.md)

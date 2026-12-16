# Development

Build from a source checkout using [the macOS prerequisites](getting-started.md#install-the-cli-and-capture-helper). Use `make build` for the CLI and helper. See [the optional apps](macos.md) for the launcher and menu.

## Development checks

```sh
make test
go vet ./...
go mod verify
```

CI runs these on macOS 15 for pushes to `main` and pull requests. Pushing a `v*` tag runs the same checks before packaging with `make dist` and publishing the universal tarball and checksum as a GitHub release.

Go tests exercise real subprocesses, pipes, and Unix sockets using a fake audio helper. Transcription tests use local WebSocket servers and real PCM queue files. They cover live deltas before commit, out-of-order and duplicate finals, connection-local item IDs, gaps, trailing speech, session rollover including idle periods, cancellation, disconnects, retry deduplication, unpublished PCM, and native queue failures. Recorder tests verify that missing credentials degrade transcription while both local tracks keep recording.

The workspace integration test uses a private tmux server, clean Neovim instances, fake native audio, and substituted terminal/focus commands. It checks concurrent starts, note paths containing spaces and shell metacharacters, unique meetings, buffer restoration with unsaved edits, editor closure, server restart, saved dates, pinned-microphone rejection, and capture preservation through editor/focus failures. It skips if tmux or Neovim is unavailable. `make test-neovim` runs isolated asynchronous timestamp checks with `-u NONE --noplugin -i NONE`.

A separate navigation regression test loads a fixture `init.lua` through real tmux and Neovim. It checks leader mappings with unset, empty, and custom `XDG_CONFIG_HOME` values, including a stale tmux server value. This catches configuration-loading failures that `-u NONE` tests cannot detect.

Transcript checks exercise the real CLI and two fresh isolated Neovim processes against one older meeting while a newer recording exists. Headless editor checks cover asynchronous updates, provisional text, scroll preservation after late finals, timestamp and passage jumps, reverse jumps to out-of-order note timestamps with cycling, stamping and quoting passages into the note, fenced and invalid anchors, normal search/yank, visual selections, moved/duplicated windows, failed reads, timeouts, and polling cleanup. These tests use fixture data and never start capture or contact the transcription provider.

Ask checks cross the actual CLI and a fake headless assistant process. They cover unsaved input snapshots, validated citations, concurrent appends, preservation of source notes and existing files, OpenCode error events, output limits, timeouts, and cleanup of wrapper child processes. Headless Neovim checks exercise selection and prompt behavior, separate stacked transcript and answer views, window reuse and reading-position preservation, named answer files, cancellation, pending-buffer replacement, and citation/back navigation. An editor-to-CLI integration check follows a generated citation back to stored evidence without using a real model.

Auth tests use real pseudo-terminals to check hidden input, terminal restoration after success and cancellation, credential replacement, owner-only permissions, redacted status/errors, logout, and XDG fallback paths. Subprocess tests check that detached recording and retry use the same saved credentials from a different working directory. Tests use isolated config directories and do not read your saved key.

The Swift self-test writes and reads real synthetic PCM buffers, including 16-bit mono headset audio. It checks levels, capture gaps, refusal of existing files, 16/44.1/48 kHz resampling, final-sample filter flushing, and byte-identical queue reconstruction from CAF. The default test suite does not record the microphone, request capture permissions, or contact either provider.

`TRAILMIX_HOME` overrides local state and recording storage. `TRAILMIX_CAPTURE_HELPER` overrides the helper executable for development. Use an absolute, reasonably short home path because macOS Unix socket paths must fit in 104 bytes.

In a source checkout, see [developer fixture replay](features/transcription-fixture-replay.md) to compare the current adapters with the same audio. Loopback is the default and does not contact a provider.

## Implementation

- `cmd/trailmix/`: Go command entry point.
- `internal/recorder/`: CLI lifecycle, tmux recording indicator, unique meeting notes and associations, detached recorder, Unix-socket control, and native process supervision.
- `internal/meeting/`: recorder-owned identity, legacy ID preservation, and atomic JSON persistence.
- `internal/settings/`: XDG workspace preferences and CLI configuration.
- `internal/navigation/`: managed Neovim checks for tmux and Rex, tmux targets, buffer restoration, configured terminal launch, and Aerospace or app focus.
- `lua/trailmix/`: Neovim companion plugin.
- `tests/nvim/`: isolated headless Neovim checks.
- `native/Capture.swift`: ScreenCaptureKit microphone/system capture, PCM files, and timing journals.
- `internal/transcription/`: queue reading, OpenAI and Deepgram streaming, transcript persistence, and full-recording retry.
- `internal/auth/`: hidden CLI credential entry and XDG credential storage.
- `internal/assistant/`: bounded headless command execution and OpenCode event decoding.

The local socket carries status and stop commands. Go starts the helper with a pipe on stdin; closing it requests stop. The helper emits newline-delimited JSON lifecycle/statistics events on stdout and saves audio locally. The transcription process reads published PCM/timing files rather than putting audio or network backpressure on that control pipe. Go uses `github.com/gorilla/websocket` for the provider connection and `golang.org/x/term` for hidden credential input. Auth tests use `github.com/creack/pty`.

See also the [synthetic citation benchmark](features/citation-benchmark.md).

[All guides](README.md)

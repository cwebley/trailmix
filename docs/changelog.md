# Changelog

## Unreleased

Changes since v0.1.0. These commands and options may not be available in the latest download.

- [Prepare a meeting](meetings.md#prepare-a-meeting-without-recording) without recording. Reschedule it, record it by ID, or open the original note. Use `quick` for an unscheduled call without opening an editor.
- Find older meetings by date or ID. Inspect saved track coverage and transcription usage.
- [Retry transcription](transcription.md#retry-a-recording) now replays both saved tracks from the beginning with the original provider, including Deepgram. Previously, retry covered unfinished OpenAI ranges. A full replay can incur charges for audio already transcribed.
- [Inspect or restore a saved recap from the CLI](assistant.md#meeting-recaps) with `trailmix recap show ID` or `trailmix recap apply ID`. These commands complement the existing Neovim restore command.
- [Check recorder health and stop a specific recording](recording.md#check-the-recorder-and-target-stop) even when editor navigation stalls. The [macOS launcher and menu](macos.md) are optional source builds.
- Choose [native Rex](workspaces.md#native-rex-on-macos) instead of tmux. TrailMix prepares the editor in the background. Select the tab manually.
- Use `trailmix skill` or `trailmix skill --json` to inspect the installed CLI's operations.
- Release archives now include the user guides.

## v0.1.0

[Universal macOS download](https://github.com/cwebley/trailmix/releases/tag/v0.1.0) with the CLI and capture helper. Includes Deepgram streaming.

[All guides](README.md)

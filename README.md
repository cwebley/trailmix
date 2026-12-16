# TrailMix

Write the bits that matter.

TrailMix records meetings on macOS while you take Markdown notes in Neovim. Drop a timestamp next to a decision, then jump back to the words that led to it. You can search the transcript, ask a question or follow a recap citation without leaving your note.

```text
┌────────────────────────────┬───────────────────────────┐
│ Design review              │ Transcript                │
│                            │ 12:14  System             │
│ @12:14                     │ Let's ship the small fix  │
│ Ship the fix on Friday.    │ on Friday and keep the    │
│ Keep the redesign separate.│ redesign separate.        │
└────────────────────────────┴───────────────────────────┘
```

You can also use the CLI on its own to record separate microphone and system audio tracks. Local capture needs no provider account, editor or virtual audio driver.

[Installation](docs/getting-started.md) · [All guides](docs/README.md) · [Changelog](docs/changelog.md)

## Install

Requires macOS 15 or newer on Apple silicon or Intel. Download the universal archive and checksum from the [same release](https://github.com/cwebley/trailmix/releases). Stop any active recording before updating. In the download directory, replace `VERSION` with the version in the filename:

```sh
archive=trailmix-VERSION-darwin-universal
shasum -a 256 -c "$archive.tar.gz.sha256" &&
  mkdir -p "$HOME/.local/lib" "$HOME/.local/bin" &&
  tar -xzf "$archive.tar.gz" -C "$HOME/.local/lib" &&
  ln -sf "$HOME/.local/lib/$archive/trailmix" "$HOME/.local/bin/trailmix"
```

Keep `TrailMixCapture.app` beside the CLI. The helper is ad-hoc signed, not notarized. Add `~/.local/bin` to your `PATH`, then run `trailmix doctor` to check the installation without starting capture.

This README describes the source tree. For an older download, use the README that came with it. To build from source, see [Set up a new Mac](docs/getting-started.md).

## Try a local recording

Get consent before recording. System audio can include unrelated apps. macOS may ask for Microphone and Screen & System Audio Recording permissions.

1. Run `trailmix devices` to see available microphones.
2. Run `trailmix record`, then `trailmix status`. Wait for `recording` and check both tracks.
3. Speak a few words and play a short, non-sensitive clip.
4. Run `trailmix stop` and [listen to both files](docs/storage.md#local-files-and-timing) in the directory it prints.

This test stays on your Mac. TrailMix is early software. Test your headset and audio setup before relying on it for a long call.

## Take meeting notes

Install the matching [Neovim companion](docs/neovim.md) for Neovim 0.11 or newer. Use tmux by default or [choose native Rex](docs/workspaces.md#native-rex-on-macos). With Rex, select the meeting tab manually.

You can prepare a note without recording or contacting a provider:

```sh
trailmix new "Design review" --date tomorrow
trailmix meetings upcoming
```

**Before recording with notes**, [configure transcription](docs/transcription.md) and check what you're allowed to share. `start` and `quick` can send both audio tracks to OpenAI or Deepgram. Automatic recaps are on by default and can send notes and transcript text to a separate assistant. To turn them off before recording, run `trailmix config set recap.enabled false`. Hosted services may charge for use.

| Task | Command |
| --- | --- |
| Record a prepared meeting | `trailmix start --meeting ID` with the full ID from the list |
| Start a new meeting with an editor | `trailmix start` |
| Record a new meeting without opening an editor | `trailmix quick` |
| Check capture and transcription | `trailmix status` |
| Finish recording | `trailmix stop` |
| Find and reopen a note | `trailmix meetings list`, then `trailmix open --meeting ID` |

If the editor fails to open, **check `trailmix status` before retrying**. Recording can continue without the editor. Don't repeat Start to fix navigation.

In Neovim, press `<leader>mt` to insert a timestamp, `<leader>mT` to toggle the transcript and `<leader>ml` to jump to the passage near a timestamp. [Recaps and questions](docs/assistant.md) explains how to check a citation against the transcript.

## Learn more

- [Meeting notes](docs/meetings.md) and [workspace settings](docs/workspaces.md)
- [Optional Mac launcher, menu bar and shortcuts](docs/macos.md), available from source
- [Privacy and local storage](docs/storage.md) and [recording controls](docs/recording.md)
- [Troubleshooting](docs/README.md#if-something-goes-wrong) and [scripting](docs/scripting.md)
- [Development and testing](docs/development.md) · [MIT license](LICENSE)

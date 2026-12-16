# TrailMix guides

[Start here](getting-started.md) to install TrailMix and test both audio tracks locally. If you're updating a Mac with existing meetings, read [Upgrade in place](workspaces.md#upgrade-an-existing-mac-in-place) first.

## During a meeting

| I want to... | Guide |
| --- | --- |
| Prepare a note, record it later, or find an old meeting | [Meeting notes](meetings.md) |
| Choose a microphone, check capture or stop the intended recording | [Recording and stopping](recording.md) |
| Use timestamps and jump between notes and passages | [Neovim companion](neovim.md) |
| Record or stop from a Mac panel | [Launcher, menu bar and shortcuts](macos.md) |
| Ask a question or restore a saved recap | [Recaps and questions](assistant.md) |

## Setup and reference

- [Workspaces, settings and templates](workspaces.md) covers tmux and native Rex.
- [Streaming transcription](transcription.md) covers provider setup, costs, incomplete transcripts and retries.
- [Privacy and storage](storage.md) explains what leaves the Mac and where recordings and notes live.
- [Scripting and CLI output](scripting.md) describes JSON responses, exit codes and the generated agent guide.
- [Development](development.md) covers builds, tests and the source tree.
- [Changelog](changelog.md) lists changes by release.

## If something goes wrong

- **The editor didn't open.** Check `trailmix status` before doing anything else. Capture can continue without an editor. Don't repeat Start. For an unconfirmed Rex launch, [check the original server](workspaces.md#rex-server-and-ownership) before trying another Open.
- **Stop timed out.** Check [recorder identity and state](recording.md#check-the-recorder-and-target-stop). Don't use Toggle to recover. It can start a new recording.
- **Audio is missing.** Check both tracks and [macOS permissions](getting-started.md#test-capture-before-adding-a-provider). A saved transcript doesn't prove both tracks were captured.
- **The transcript has gaps.** [Check live audio and transcript health](transcription.md#live-audio-and-transcript-health) before retrying. A retry can bill both tracks again.

[Back to TrailMix](../README.md)

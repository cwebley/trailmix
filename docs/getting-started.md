# Set up a new Mac

TrailMix requires macOS 15 or newer on Apple silicon or Intel. Capture-only use needs no provider account, tmux, or Neovim. For meeting notes, use Neovim 0.11 or newer with tmux or [native Rex](workspaces.md#native-rex-on-macos). No FFmpeg or virtual audio driver is needed.

## Install the CLI and capture helper

**From a release.** Download the universal tarball and its `.sha256` file from the same [GitHub release](https://github.com/cwebley/trailmix/releases). Stop any active recording before updating. If you already have meetings, read the [upgrade guide](workspaces.md#upgrade-an-existing-mac-in-place) first. In the download directory, replace `VERSION` with the version in the filename and run:

```sh
archive=trailmix-VERSION-darwin-universal
shasum -a 256 -c "$archive.tar.gz.sha256" &&
  mkdir -p "$HOME/.local/lib" "$HOME/.local/bin" &&
  tar -xzf "$archive.tar.gz" -C "$HOME/.local/lib" &&
  ln -sf "$HOME/.local/lib/$archive/trailmix" "$HOME/.local/bin/trailmix"
```

The archive requires no Go or Apple build tools. It contains the CLI and `TrailMixCapture.app`; keep them together. The Neovim companion is installed separately from the matching repository version.

**From source.** Install Go 1.25 or newer and Apple's Command Line Tools with the macOS 15 SDK. Then clone the repo, check out the version you intend to use, and install:

```sh
git clone https://github.com/cwebley/trailmix
cd trailmix
make install
```

`make install` replaces `$PREFIX/lib/trailmix/` and links `$PREFIX/bin/trailmix` to the CLI there. `PREFIX` defaults to `~/.local`. Stop any active recording before updating. `make uninstall` removes the installed CLI and helper. For development, `make build` writes to `bin/`.

For either install, add `~/.local/bin` to your shell's PATH. To try it in this terminal, run:

```sh
export PATH="$HOME/.local/bin:$PATH"
command -v trailmix
trailmix version
trailmix doctor
```

Release helpers are ad-hoc signed, not notarized. If Gatekeeper or your organization's policy blocks the helper, ask IT for an approved install path. A valid local signature or archive checksum does not establish approval on a managed Mac. macOS may prompt for Microphone and Screen & System Audio Recording on first capture, or again after replacing the helper. It may attribute permissions to the terminal or hotkey launcher, so check from the launcher you plan to use.

`doctor` checks the helper and signature, capture permissions, workspace settings and tools, and whether the selected transcription backend has a saved key. It never starts capture, prompts for permission, or contacts a provider. Missing workspace tools or a key can show up before you've configured them. Use `doctor --json` for scripts.

## Test capture before adding a provider

In an approved test environment, speak a few words and play a short piece of non-sensitive audio:

```sh
trailmix devices
trailmix record
trailmix status   # Wait for recording; check both track frame counts
trailmix stop
```

Listen to both CAF files in the directory printed by `stop`. This records locally without sending audio anywhere. If macOS asks for access, grant it only if allowed and follow any quit/reopen instructions before trying again.

## Set up the meeting workspace

Choose [tmux or Rex](workspaces.md) first. Automatic recaps can send notes and transcript text to a separate assistant. Run `trailmix config set recap.enabled false` before starting if you do not want automatic recaps.

Notes default to `~/Documents/TrailMix`. Choose a work-approved local notes directory if needed, and install the matching [Neovim companion](neovim.md). Don't copy credentials, settings, or old recordings to the new Mac.

```sh
trailmix config set notes_root "$HOME/Documents/TrailMix"
trailmix auth deepgram
trailmix config set transcription.backend deepgram
trailmix auth deepgram status
trailmix doctor
```

`auth deepgram` prompts for a direct Deepgram project key. For an optional OpenAI override, save a direct OpenAI API key with `trailmix auth`, then use `trailmix start --backend openai`. The assistant for recaps and questions has [separate setup and auth](assistant.md#configure-the-assistant-command).

With consent, test hosted transcription using non-sensitive audio: `trailmix start`, then `trailmix status`, `trailmix stop`, and `trailmix transcript`. `start` requests the configured workspace and sends both audio tracks to the selected provider. See [Streaming transcription](transcription.md) before using it for a call.

[All guides](README.md)

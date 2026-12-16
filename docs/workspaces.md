# Workspaces and settings

## tmux

The default workspace requires tmux and Neovim 0.11+. When no tmux client is attached, TrailMix opens a terminal with the configured `terminal.command`, which defaults to Terminal.app. TrailMix checks PATH, `/opt/homebrew/bin`, and `/usr/local/bin` for executables. Use an absolute TrailMix executable path in external hotkeys.

Notes default to `~/Documents/TrailMix/YYYY-MM-DD/HH-MM-SS.md` in local time. Collisions get a numeric suffix. Each daily `trailmix-YYYY-MM-DD` tmux session has one window per meeting, starting in the daily notes directory. Original dates and paths survive midnight and recorder restart. `open` recreates closed targets and restores the note if its Neovim window switched to another buffer, preserving unsaved text there.

TrailMix prefers the invoking tmux client's best available identity, captured before recorder startup, then the most recently active eligible attached client. When several clients share a pane, tmux cannot identify the invoking client from `TMUX_PANE` alone. A tmux binding can supply `TRAILMIX_TMUX_CLIENT` using `#{client_name}` to make that choice explicit. From an external hotkey, leave it unset. With no attached client, TrailMix runs the terminal command and waits for a client to attach. TrailMix uses the invoking tmux server or the default server from an external hotkey.

## Recording indicator in tmux

While capture is active or has failed, the recorder sets the tmux user option `@trailmix_rec` on the server it was launched from (the default server from an external hotkey) and redraws attached clients. Add this to your status line:

```tmux
set -g status-right "#{?@trailmix_rec,#(~/.local/bin/trailmix status --tmux) ,}%R "
set -g status-right-length 60
```

`trailmix status --tmux` prints `● HH:MM` with the start time, `○ …` while starting, and a yellow `!txt` when live transcription is degraded. A failed or interrupted capture retains a yellow `!rec` warning after the recorder exits; the last recording's failure remains visible until a new recording replaces it. A normal stop clears the indicator. The command only runs while the option is set. The option is harmless if your status line never reads it. Use an absolute path; tmux jobs may not share your shell's PATH.

macOS also shows its own orange microphone indicator in the menu bar while any app, including TrailMix, uses the microphone.

## Terminal and focus

`terminal.command` is an executable/argument array, never a shell string. `{tmux}`, `{target}`, and `{dir}` are replaced with the tmux executable, the attach target, and the note's directory. When `TMUX` selects a server, `{tmux}` is a small wrapper in `TRAILMIX_HOME` that pins that server's socket, so the new terminal attaches where the meeting was created. The default opens a Terminal.app window through `osascript`. Other terminals:

```sh
trailmix config set terminal.command '["alacritty", "--working-directory", "{dir}", "-e", "{tmux}", "attach-session", "-t", "{target}"]'
trailmix config set terminal.command '["kitty", "--directory", "{dir}", "{tmux}", "attach-session", "-t", "{target}"]'
trailmix config set terminal.command '["wezterm", "start", "--cwd", "{dir}", "--", "{tmux}", "attach-session", "-t", "{target}"]'
trailmix config set terminal.command '["open", "-na", "Ghostty", "--args", "-e", "{tmux}", "attach-session", "-t", "{target}"]'
```

After selecting the note, TrailMix brings forward the terminal hosting that tmux client, found through its process ancestry. `terminal.focus` chooses how:

| Value | Behavior |
| --- | --- |
| `auto` | Default. Aerospace when installed, otherwise `macos`. Falls back to `macos` when Aerospace cannot identify one exact window. |
| `aerospace` | Focus the terminal's exact Aerospace window, across workspaces. Ambiguous matches report an error rather than focusing a guessed window. |
| `macos` | Activate the terminal app. macOS raises that app's frontmost window, which may not be the meeting's window. |
| `none` | Select the note in tmux and leave focus alone. |

## Upgrade an existing Mac in place

Changing workspaces changes where you open a note. TrailMix still looks up the meeting by its full ID in the same private home and uses the saved absolute paths. There's no import step. Upgrade each Mac separately. Never copy a work archive to a personal Mac.

1. Finish recording and wait for background jobs to finish. While the old tools are available, save and close notes and sidecars normally, including hidden buffers. Resolve swap warnings and uncertain launches on the original server. A missing tmux executable or terminal app doesn't prove an editor exited. If you're unsure, stop here.
2. Closing an editor can start a naming retry. Wait for any pending rename and other writes to finish after closure. Keep TrailMix and external sync tools from changing the files until you've verified the backup. Make a private, restorable backup of the notes and the entire TrailMix home together, including any recordings stored elsewhere. Keep the original paths and permissions. The defaults are `~/Documents/TrailMix` and `~/Library/Application Support/TrailMix`. Preserve any `notes_root` and `TRAILMIX_HOME` overrides, settings source and XDG roots. Verify the backup before replacing the CLI.
3. With the updated CLI, run `trailmix meetings list --json` without a date filter. Check an older full ID with `trailmix meetings show ID --json`. Look for it in `trailmix meetings pick` and cancel with `q`. If you use the [Mac picker](macos.md#optional-macos-meeting-launcher), relaunch the matching build in the same environment, filter by ID and dismiss with Escape. Neither check needs Open.
4. Once history and editor ownership are clear, follow [Native Rex](workspaces.md#native-rex-on-macos) below. Check the Rex and Neovim results in `doctor`. Open the exact ID and check the original note path. You don't need to keep tmux or Ghostty for a clean Rex workspace.

If a meeting is missing, first check the home and settings. A missing association leaves no row. A damaged one can produce partial history. A row with a missing note can mean the file moved. Missing recording evidence doesn't prove the meeting was prepared or that it never recorded. Conflicting IDs or note markers make the target unsafe. Preserve the originals, compare with the backup and report the issue without private content. Don't guess by title or date, rewrite associations or start a session to recreate history.

## Native Rex on macOS

Use a running local Rex 1.0.1 server and CLI (API revision 31) with Neovim 0.11 or newer. You don't need tmux, Ghostty, Remote Control or a focus tool. The server can host tabs without Rex.app attached. TrailMix never starts Rex or follows a remote server setting.

```sh
trailmix config set workspace.backend rex
trailmix doctor
trailmix open --meeting ID   # Use a full ID from trailmix meetings list
```

`trailmix start` and the picker's Record action keep the note and recording even when navigation fails. On a new recording with notes, TrailMix prepares a Neovim tab in the background or verifies the existing editor without switching its buffer. It uses the original meeting date, including for a prepared ID. The first tab starts a daily session. Later tabs require a verified editor in that session and an active window. TrailMix uses `--focus=false` for those tabs. The checks and launch are separate, so a concurrent change can still affect the view.

If navigation fails, check `trailmix status` first. Don't repeat Start. If the launch is unconfirmed, it may arrive late. Check the original server and leave the ownership record in place.

Open creates an editor or restores the note in its verified editor. Select the meeting tab manually in Rex. TrailMix cannot verify which connected app belongs to this Mac and user. Neither Record nor Open requests tab selection or activates Rex. After verifying the Rex editor, the CLI prints the note path, daily session label and full session and window IDs on stderr. The label alone doesn't identify the session. The menu and picker show a shorter direction on Open. If the server is unavailable, start the original local server yourself before using Open.

## Rex start controls

With Rex configured and the recorder idle, choose at most one flag:

```sh
trailmix start --open
trailmix start --meeting aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa --no-open
```

Either flag works with or without a prepared ID. Both start recording and can incur hosted transcription and assistant charges. Get consent first. Both prepare or reuse the editor without switching a dirty buffer. `--open` requests tab selection even with Rex in front, but client verification is unavailable, so select manually. `--no-open` skips client discovery and selection. Neither flag activates tmux. Both fail before recording if tmux is configured. If a tmux editor still owns the note under Rex, navigation fails without replacing it.

Exit 0 prints the usual recording status JSON on stdout. Rex directions on stderr say `tab selection unavailable` or `tab selection skipped`. A navigation failure exits 1 after status output. For example, `capture remains recording; navigation failed` means recording continues. For `Rex launch unconfirmed` or a selection that may arrive late, check the original server and tab manually. Don't repeat the request. For other navigation failures, use `trailmix open --meeting ID` after resolving the cause. Never repeat start to repair navigation.

Uncertain startup exits 1 and can leave stdout empty. For example, if stderr says `capture startup uncertain` or reports a reserved meeting, run `trailmix status`. Check the live ID and state before Open or Stop.

## Rex server and ownership

The default socket is `$XDG_RUNTIME_DIR/rex/server.sock` when that variable is nonempty, otherwise `~/Library/Application Support/rex/server.sock`. Use the same environment in launchers. For a different local server, set one absolute path. The socket must be yours, mode 0600, in a private directory you own, mode 0700. There's no fallback.

```sh
trailmix config set workspace.rex_socket /absolute/private/rex.sock
trailmix config set workspace.rex_socket ''   # Return to the standard socket
```

For linked settings edit the managed source instead. Use `"workspace": {"version": 1, "backend": "rex"}` with an optional `"rex_socket"` inside that object. The override survives a backend change.

Changing the preference doesn't move an editor. Open can reuse an existing verified tmux pane with manual directions even when Rex is preferred. Save and close editors before switching. For a verified Rex editor, run `trailmix open --meeting ID` once after closing it, before changing servers. Look for `Rex editor confirmed closed` even though the command exits nonzero. Stop there. Another Open can create a replacement editor. If the result is unclear, don't repeat Open to check closure. If TrailMix can't verify a launch, leave its ownership record in place. Restore access to the original server and check the editor. A lost launch reply can require manual investigation. Don't delete records or launch another copy.

To roll back, stop new launches and settings changes first. Resolve pending attempts with a compatible reader, save and close editors and confirm closure. Then use `trailmix config set workspace.backend tmux` for future opens. It doesn't transfer live editors. Before downgrading, clear the socket override too. Versions predating workspace settings require omitting the entire workspace section. Don't downgrade past the ownership reader while records need verification. If an older binary bypasses protections, require a verified export and restoration plan first. Never delete newer records to make it work.

## Settings and templates

```sh
trailmix config
trailmix config set notes_root "$HOME/notes/meetings"
trailmix config set template "$HOME/notes/meeting-template.md"
trailmix config set template ''       # Use the built-in heading and Rough notes section
trailmix config set microphone ''     # Use the system-default microphone
trailmix config set microphone 'ID'   # Pin an ID from trailmix devices
```

Settings use `$XDG_CONFIG_HOME/trailmix/settings.json`, falling back to `~/.config/trailmix/settings.json` if XDG is unset or relative. Credentials remain separate. CLI-set note and template paths become absolute immediately, including `~/` expansion. An unavailable pinned microphone is an error; TrailMix never substitutes another device or changes macOS audio settings. `record --mic ID` overrides the setting, and `record --mic ''` explicitly chooses the system default.

`config set` validates the entire file and changes only the requested setting. It won't rewrite a linked file, write through a linked configuration directory or replace read-only settings. It also refuses paths with extra macOS access grants, inheritable ACL restrictions or rules that prevent cleanup of temporary files. If you manage dotfiles elsewhere, edit the source there and run `trailmix config show` locally to check the result. That output includes command arguments. Keep secrets out of settings.

TrailMix writers share `settings.json.lock`. Pause external editors and dotfile syncing during a write. If the file changes or TrailMix can't confirm the save, check the current file before trying again. Older strict readers reject unknown fields, including `workspace` on versions that predate it. You don't need that field for tmux.

Templates are copied into new notes with only `{{date}}` and `{{time}}` substitutions. TrailMix adds `<!-- trailmix: meeting <stable-id> -->` to each note. Keep this marker when editing headings. The template is never opened as the meeting note or overwritten. Notes remain ordinary Markdown; recording and transcript metadata stays in TrailMix storage.

[All guides](README.md)

# Launcher, menu bar and shortcuts

The launcher and menu bar app are optional source builds. Neither installs a global shortcut. Use the same CLI build and environment for both.

## Optional macOS meeting launcher

From source on macOS 15+, run `make launcher` to build the CLI and its adjacent `bin/trailmix-launcher`. Neither the installer nor the release archive includes this picker. Run `bin/trailmix launcher` to show it, even if the menu is hidden or not running. A second invocation raises the same panel and clears the filter. No global shortcut is installed. If Option+R is free, you can bind it to `trailmix launcher` in your own launcher. The shortcuts below work only while the picker has keyboard focus.

Type to filter upcoming preparations and history by date, title or full ID. Use Up and Down to select, Return to inspect actions and Command-O to open that exact note through the configured workspace. Check the message in the panel if navigation fails. Browsing never prepares, records or stops. Escape or leaving the panel dismisses it. Command-Q quits the picker. It also exits after a minute hidden unless a preparation is pending. Closing the panel never stops a writer or cancels a submitted command.

Review each of these actions, then press Command-Y to confirm or Escape to dismiss:

- Command-P opens Prepare. Tab through title, ISO date, time, named zone, duration and optional agenda. Press Command-P again to review. If creation is unconfirmed, Command-P reviews the same request for retry. The panel retains its inputs in memory until success or quit. Keep the request ID and inputs for CLI recovery with `new --request-id`. Scheduling never starts recording.
- After Return, Command-R is available for an unrecorded preparation, including one in history. It records that exact meeting once. The picker cannot verify which app was in front before activation. Rex can prepare a background tab, but you select it manually. Recording never waits for the picker to close. Command-O restores the note and shows tab directions. Command-K starts a separate Quick recording with a new note and no editor. Record and Quick require the capture helper. Run `make build` as well as `make launcher`. Both write locally and send microphone and system audio to the displayed transcription provider. Automatic recap can send notes and transcripts to your configured assistant. Both services may charge.
- Command-S targets the current writer shown above the list, even when it has no note. Stop acknowledgement does not confirm a save.

The panel waits up to 45 seconds for a preparation or start command. Check `trailmix status` and `trailmix meetings show ID` after an uncertain start or failed navigation. Use `meetings list` if Quick returned no ID. Never retry blindly or remove a reservation. Quit and relaunch with `TRAILMIX_DISABLE_LAUNCHER_ACTIONS=1` to keep browsing and Open without Prepare, recording or Stop.

Use the same shell environment each time. The existing TrailMix home must be yours and not group- or world-writable. Use a clean absolute path for `TRAILMIX_HOME`. The picker uses a private per-user socket under `/private/tmp`. Quit it before changing homes, tmux clients, Rex socket roots, settings roots or builds. The CLI waits up to three seconds for focus acknowledgement. Exit 0 has no output. On `launcher_unavailable`, check the visible panel before retrying. An empty catalog shows "No meetings" in the panel.

Set `TRAILMIX_DISABLE_LAUNCHER=1` to block activation from that environment. To remove the panel, quit it and remove `bin/trailmix-launcher`. The menu, `meetings pick` and ordinary CLI commands work independently.

## Optional external shortcuts

These are uninstalled examples, not TrailMix settings. Keep your current keys. If Option+R is free, you can use it to show the panel. Option+Shift+R would run **Quick immediately**, without the panel's confirmation. Quick creates a note, records both tracks and can send audio and meeting content to paid transcription and recap services. Disable key repeat. Don't bind Stop without a freshly verified writer target.

A generic launcher with a visible result window could use this synthetic profile. Pass the executable and one argument separately, without shell expansion. Use `quick` instead of `launcher` only for a separate, deliberate recording gesture.

```json
{
  "executable": "/Users/demo/Meeting Tools/bin/trailmix",
  "arguments": ["launcher"],
  "cwd": "/Users/demo/Meeting Tools/bin",
  "env": {
    "HOME": "/Users/demo",
    "PATH": "/Users/demo/Meeting Tools/bin:/opt/homebrew/bin:/usr/bin:/bin",
    "TRAILMIX_HOME": "/Users/demo/Meeting Data",
    "XDG_CONFIG_HOME": "/Users/demo/.config",
    "XDG_DATA_HOME": "/Users/demo/.local/share",
    "XDG_STATE_HOME": "/Users/demo/.local/state",
    "XDG_CACHE_HOME": "/Users/demo/.cache",
    "XDG_RUNTIME_DIR": "/Users/demo/.run"
  }
}
```

The launcher or your own adapter must enforce the profile. Compare the resolved executable, working directory and effective environment with the approved CLI context before dispatch. Refuse a different build or home, missing roots or conflicting overrides. Pass only the listed environment, never tokens or raw shell state. This profile selects the user's default tmux socket with `TMUX`, `TMUX_TMPDIR`, `TMUX_PANE` and `TRAILMIX_TMUX_CLIENT` unset. Don't drop a conflicting socket hint and proceed. Quit the panel before changing profiles.

For AeroSpace, these illustrative entries assume a **user-supplied** adapter at the quoted absolute path. TrailMix doesn't supply it. It must perform the same checks and show results itself. Don't rely on output from `exec-and-forget` being visible.

```toml
alt-r = 'exec-and-forget "/Users/demo/Meeting Tools/shortcut" launcher'
alt-shift-r = 'exec-and-forget "/Users/demo/Meeting Tools/shortcut" quick'
```

If the result window is unavailable, refuse before dispatch. Show a fixed message for context errors. On a timeout or nonzero exit, show "Check the panel" for activation or "Check trailmix status before retrying" for Quick. Don't echo arguments, environment, stderr or meeting data into notifications or logs. Never retry automatically. A second activation raises the same panel. A second Quick is another recording request.

Test the launcher with a dummy command before changing a binding. Check arguments, environment and visible errors. macOS may attribute capture permissions to the terminal or launcher, so test permissions separately with consent.

## Optional macOS menu bar observer

From source on macOS 15+, `make menu` builds `bin/TrailMixMenu.app` and the adjacent CLI. It doesn't launch or install either. Use `make menu ARCHS="arm64 x86_64"` for a universal build. The ad-hoc signed menu isn't part of `make install` or the release archive.

To run it, start `bin/TrailMixMenu.app/Contents/MacOS/trailmix-menu` from the same shell environment you use for TrailMix. Keep the CLI beside the app for navigation. The existing TrailMix home must belong to you, with no group or other write access. Use an absolute, clean `TRAILMIX_HOME` if overriding the default. One observer holds `menu.lock` in that home. Don't remove the lock file while it's running.

The label shows state, confirmed capture time and warnings. Click to see both audio tracks, transcription and the last failure this observer saw. The expanded menu can show titles for up to three recent and three upcoming meetings. Open notes asks the CLI to check and open that exact ID. Reopen the menu for manual Rex directions or an error. History can be partial or unavailable. Use the arrow keys and Return in the menu.

Stop recording targets the writer shown when you opened the menu, even without notes. If the selection expires or changes, reopen the menu and check again. Acceptance doesn't confirm a save. Configured transcription, export and paid recap work can still run. Check `trailmix status` for the outcome. Hide for one minute or quit without affecting recording, CLI control or the tmux indicator. Starting the menu again requests fresh status.

[All guides](README.md)

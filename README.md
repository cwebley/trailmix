# TrailMix

Write the bits that matter.

TrailMix is a CLI-driven meeting-notes tool for Neovim on macOS 15+. It creates a dated Markdown note, starts native capture with hosted transcription, and opens the note through tmux by default. You can choose native Rex instead. The Neovim companion inserts timestamps, shows a searchable live transcript, and asks questions through a configurable headless assistant. The transcript and answers open on the right, with the transcript above answers when both are visible.

TrailMix is early software. Short controlled trials work end to end; long real calls have seen little use. Expect rough edges and file issues.

## Set up a new Mac

TrailMix requires macOS 15 or newer on Apple silicon or Intel. Capture-only use needs no provider account, tmux, or Neovim. For meeting notes, use Neovim 0.11 or newer with tmux or [native Rex](#native-rex-on-macos). No FFmpeg or virtual audio driver is needed.

### Install the CLI and capture helper

**From a release.** Download the universal tarball and its `.sha256` file from the same GitHub release. In the download directory, replace `VERSION` with the version in the filename and run:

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

### Test capture before adding a provider

In an approved test environment, speak a few words and play a short piece of non-sensitive audio:

```sh
trailmix devices
trailmix record
trailmix status   # Wait for recording; check both track frame counts
trailmix stop
```

Listen to both CAF files in the directory printed by `stop`. This records locally without sending audio anywhere. If macOS asks for access, grant it only if allowed and follow any quit/reopen instructions before trying again.

### Set up the meeting workspace

Notes default to `~/Documents/TrailMix`. Choose a work-approved local notes directory if needed, and install the matching [Neovim companion](#neovim-companion). Don’t copy credentials, settings, or old recordings to the new Mac.

```sh
trailmix config set notes_root "$HOME/Documents/TrailMix"
trailmix auth deepgram
trailmix config set transcription.backend deepgram
trailmix auth deepgram status
trailmix doctor
```

`auth deepgram` prompts for a direct Deepgram project key. For an optional OpenAI override, save a direct OpenAI API key with `trailmix auth`, then use `trailmix start --backend openai`. The assistant for recaps and questions has [separate setup and auth](#configure-the-assistant-command).

Once a hosted test is separately approved, use a short, non-sensitive clip: `trailmix start`, then `trailmix status`, `trailmix stop`, and `trailmix transcript`. `start` requests the configured workspace and sends both audio tracks to the selected provider. See [Streaming transcription](#streaming-transcription) before using it for a call.

## Meeting workspace

The default workspace requires tmux and Neovim 0.11+. When no tmux client is attached, TrailMix opens a terminal with the configured `terminal.command`, which defaults to Terminal.app. TrailMix checks PATH, `/opt/homebrew/bin`, and `/usr/local/bin` for executables. Use an absolute TrailMix executable path in external hotkeys.

```sh
trailmix quick    # New note and hosted transcription, no editor
trailmix start    # New note, hosted transcription, configured workspace
trailmix open     # Return to the active or latest meeting note; never capture
trailmix status   # Capture state, actual microphone, transcription health
trailmix stop     # Finalize capture; leave notes and focus alone
trailmix toggle   # Full start when idle; stop active capture otherwise
```

While recording, TrailMix prevents idle display sleep and idle system sleep so ScreenCaptureKit keeps its display target even when you are not using the keyboard or mouse. Normal sleep settings resume when capture stops or fails. This does not prevent closing the lid, manually putting the Mac to sleep, or guarantee capture survives locking the screen. Recordings stop automatically after 3 hours, so a forgotten session cannot run overnight; `status` then shows a warning naming the limit. Low-level `record --max-duration 90m` sets a different limit. With tmux, repeated `start` reopens the active meeting. With Rex, use `trailmix open` instead. An active low-level recording without notes blocks `start`; `toggle` can still stop it. Capture continues if the editor closes, transcription fails, or navigation fails. A navigation error reports the note path and, for tmux, may include an attach target. Follow the recovery directions or finish with `stop`. If a Rex launch is unconfirmed, don't repeat it. Startup can remain `starting` while macOS asks for permission. Only `recording` confirms capture.

Use `trailmix status --brief --json` for a read-only snapshot. Check `schema_version: 1`, `observer_version: 1` and `phase` even on exit 0. A verified writer returns both IDs and a `sample` with targeted control capability, capture seconds, clock age, microphone and system buffer health, and transcription state. Starting includes a pending reservation. Stopping and finalizing do not confirm a successful save. A failed writer reports a reason without private error text.

The socket deadline is two seconds. Only `idle` confirms the writer guard was free at observation. If the socket is absent or refuses the connection, TrailMix checks the existing guard with a nonblocking shared lock and releases it immediately. No guard file means `unknown`. The probe never creates one or reads history. Treat `unknown`, `unreachable` and `stale` as uncertainty. Poll at most once a second, one request at a time. Freeze elapsed time at the last confirmed value. Discard control on sleep, restart or failed reads, and after five seconds of sample or recording clock age, counting request time. Never use a replacement writer's IDs for an earlier click.

For a stop tied to one writer, first run `trailmix status --identity`. This read-only probe returns JSON with `meeting_id` and `instance`, even for capture without notes. Keep the pair you verified. Run `trailmix stop --meeting ID --instance TOKEN --json` with those exact values. Omit `--json` for text. An `accepted` result means the writer latched stop. It does not confirm file finalization, transcription drain or persistence. Configured export, transcription and paid recap work can still run.

Both commands use a two-second socket deadline. On exit 1, check the result: `target_mismatch` means the writer rejected the pair, `unsupported_recorder` means the recorder lacks this protocol, and `no_verified_writer` does not prove idle. After `indeterminate_delivery`, stop may already be underway. Probe again and compare both IDs. Check recording status separately. Disappearance does not prove success. Never substitute a new pair, plain `stop` or `toggle`. Plain `stop` is global. It cancels a `pending` start before capture or waits for the writer to finish. It doesn't wait for the editor or focus. If it reports `recorder_transition`, check `trailmix status` before taking another action. Don't retry blindly or use `toggle`. A cancelled start can leave a note or prepared reservation.

Notes default to `~/Documents/TrailMix/YYYY-MM-DD/HH-MM-SS.md` in local time. Collisions get a numeric suffix. Each daily `trailmix-YYYY-MM-DD` tmux session has one window per meeting, starting in the daily notes directory. Original dates and paths survive midnight and recorder restart. `open` recreates closed targets and restores the note if its Neovim window switched to another buffer, preserving unsaved text there.

TrailMix prefers the invoking tmux client's best available identity, captured before recorder startup, then the most recently active eligible attached client. When several clients share a pane, tmux cannot identify the invoking client from `TMUX_PANE` alone. A tmux binding can supply `TRAILMIX_TMUX_CLIENT` using `#{client_name}` to make that choice explicit. From an external hotkey, leave it unset. With no attached client, TrailMix runs the terminal command and waits for a client to attach. This slice uses the invoking tmux server or the default server from an external hotkey.

### Upgrade an existing Mac in place

Changing workspaces changes where you open a note. TrailMix still looks up the meeting by its full ID in the same private home and uses the saved absolute paths. There's no import step. Upgrade each Mac separately. Never copy a work archive to a personal Mac.

1. Finish recording and wait for background jobs to finish. While the old tools are available, save and close notes and sidecars normally, including hidden buffers. Resolve swap warnings and uncertain launches on the original server. A missing tmux executable or terminal app doesn't prove an editor exited. If you're unsure, stop here.
2. Closing an editor can start a naming retry. Wait for any pending rename and other writes to finish after closure. Keep TrailMix and external sync tools from changing the files until you've verified the backup. Make a private, restorable backup of the notes and the entire TrailMix home together, including any recordings stored elsewhere. Keep the original paths and permissions. The defaults are `~/Documents/TrailMix` and `~/Library/Application Support/TrailMix`. Preserve any `notes_root` and `TRAILMIX_HOME` overrides, settings source and XDG roots. Verify the backup before replacing the CLI.
3. With the updated CLI, run `trailmix meetings list --json` without a date filter. Check an older full ID with `trailmix meetings show ID --json`. Look for it in `trailmix meetings pick` and cancel with `q`. If you use the [Mac picker](#optional-macos-meeting-launcher), relaunch the matching build in the same environment, filter by ID and dismiss with Escape. Neither check needs Open.
4. Once history and editor ownership are clear, follow [Native Rex](#native-rex-on-macos) below. Check the Rex and Neovim results in `doctor`. Open the exact ID and check the original note path. You don't need to keep tmux or Ghostty for a clean Rex workspace.

If a meeting is missing, first check the home and settings. A missing association leaves no row. A damaged one can produce partial history. A row with a missing note can mean the file moved. Missing recording evidence doesn't prove the meeting was prepared or that it never recorded. Conflicting IDs or note markers make the target unsafe. Preserve the originals, compare with the backup and report the issue without private content. Don't guess by title or date, rewrite associations or start a session to recreate history.

### Native Rex on macOS

Use a running local Rex 1.0.1 server and CLI (API revision 31) with Neovim 0.11 or newer. You don't need tmux, Ghostty, Remote Control or a focus tool. The server can host tabs without Rex.app attached. TrailMix never starts Rex or follows a remote server setting.

```sh
trailmix config set workspace.backend rex
trailmix doctor
trailmix open --meeting ID   # Use a full ID from trailmix meetings list
```

`trailmix start` and the picker's Record action keep the note and recording even when navigation fails. On a new recording with notes, TrailMix prepares a Neovim tab in the background or verifies the existing editor without switching its buffer. It uses the original meeting date, including for a prepared ID. The first tab starts a daily session. Later tabs require a verified editor in that session and an active window. TrailMix uses `--focus=false` for those tabs. The checks and launch are separate, so a concurrent change can still affect the view.

If navigation fails, check `trailmix status` first. Don't repeat Start. If the launch is unconfirmed, it may arrive late. Check the original server and leave the ownership record in place.

Open creates an editor or restores the note in its verified editor. Select the meeting tab manually in Rex. TrailMix cannot verify which connected app belongs to this Mac and user. Neither Record nor Open requests tab selection or activates Rex. After verifying the Rex editor, the CLI prints the note path, daily session label and full session and window IDs on stderr. The label alone doesn't identify the session. The menu and picker show a shorter direction on Open. If the server is unavailable, start the original local server yourself before using Open.

#### Rex start controls

With Rex configured and the recorder idle, choose at most one flag:

```sh
trailmix start --open
trailmix start --meeting aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa --no-open
```

Either flag works with or without a prepared ID. Both start recording and can incur hosted transcription and assistant charges. Get consent first. Both prepare or reuse the editor without switching a dirty buffer. `--open` requests tab selection even with Rex in front, but client verification is unavailable, so select manually. `--no-open` skips client discovery and selection. Neither flag activates tmux. Both fail before recording if tmux is configured. If a tmux editor still owns the note under Rex, navigation fails without replacing it.

Exit 0 prints the usual recording status JSON on stdout. Rex directions on stderr say `tab selection unavailable` or `tab selection skipped`. A navigation failure exits 1 after status output. For example, `capture remains recording; navigation failed` means recording continues. For `Rex launch unconfirmed` or a selection that may arrive late, check the original server and tab manually. Don't repeat the request. For other navigation failures, use `trailmix open --meeting ID` after resolving the cause. Never repeat start to repair navigation.

Uncertain startup exits 1 and can leave stdout empty. For example, if stderr says `capture startup uncertain` or reports a reserved meeting, run `trailmix status`. Check the live ID and state before Open or Stop.

#### Rex server and ownership

The default socket is `$XDG_RUNTIME_DIR/rex/server.sock` when that variable is nonempty, otherwise `~/Library/Application Support/rex/server.sock`. Use the same environment in launchers. For a different local server, set one absolute path. The socket must be yours, mode 0600, in a private directory you own, mode 0700. There's no fallback.

```sh
trailmix config set workspace.rex_socket /absolute/private/rex.sock
trailmix config set workspace.rex_socket ''   # Return to the standard socket
```

For linked settings edit the managed source instead. Use `"workspace": {"version": 1, "backend": "rex"}` with an optional `"rex_socket"` inside that object. The override survives a backend change.

Changing the preference doesn't move an editor. Open can reuse an existing verified tmux pane with manual directions even when Rex is preferred. Save and close editors before switching. For a verified Rex editor, run `trailmix open --meeting ID` once after closing it, before changing servers. Look for `Rex editor confirmed closed` even though the command exits nonzero. Stop there. Another Open can create a replacement editor. If the result is unclear, don't repeat Open to check closure. If TrailMix can't verify a launch, leave its ownership record in place. Restore access to the original server and check the editor. A lost launch reply can require manual investigation. Don't delete records or launch another copy.

To roll back, stop new launches and settings changes first. Resolve pending attempts with a compatible reader, save and close editors and confirm closure. Then use `trailmix config set workspace.backend tmux` for future opens. It doesn't transfer live editors. Before downgrading, clear the socket override too. Versions predating workspace settings require omitting the entire workspace section. Don't downgrade past the ownership reader while records need verification. If an older binary bypasses protections, require a verified export and restoration plan first. Never delete newer records to make it work.

### Record without opening an editor

Use `trailmix quick` for an unscheduled call. It creates an untitled Markdown note and records both tracks without checking for a workspace or opening the note. It never selects a scheduled meeting. You still need valid settings, a writable notes directory and any configured template and microphone. If a recording is already active, even a note-free one, `quick` reports `recording_conflict` without creating a note or stopping capture.

For scripts and agents, get approval for recording, local writes and possible charges first. Audio goes to the configured transcription provider. Automatic recap, if enabled, can send notes and transcript text to the configured assistant after stop. Use `trailmix record` without `--transcribe` for capture alone.

Only `recording` confirms capture. After a timeout or launch error, run `trailmix status` and compare the meeting ID before using `open` or `stop`. Don't retry blindly or use `toggle`. Check `trailmix meetings list` for a retained note. A failed launch can leave the recording relationship unknown. A new `quick` while idle creates another meeting.

### Prepare a meeting without recording

```sh
trailmix new "Planning" --date tomorrow
trailmix new "Design review" --date 2026-10-12 --time 10:00 --timezone America/New_York --duration 45m --agenda-stdin --json < agenda.md
trailmix meetings upcoming --json
trailmix meetings reschedule aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa --date 2026-10-14 --json
```

Plain `new` and `meetings reschedule` write local files without opening an editor. Neither command starts recording, contacts a provider or changes a calendar. Use the returned Markdown path to edit the note. Plain `start`, `toggle` and `open` never choose an unrecorded prepared meeting. Use `start --meeting ID` to record it.

To prepare and open the same note in one command, use either tmux or Rex:

```sh
trailmix new "Architecture review" --date tomorrow --open --json
```

This commits the note first, then runs Open for the returned ID. It doesn't record. Exit 0 prints the usual preparation result, for example `{"schema_version":1,"id":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","path":"/notes/2027-01-02/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.md","schedule":{"date":"2027-01-02"}}`. Without `--json`, stdout shows the ID, schedule and path. Stderr includes the request ID and requested schedule. With Rex, follow the manual tab directions.

If Open fails after preparation, exit 1 still leaves that result on stdout. For example, stderr can say `prepared ID; navigation_failed: meeting navigation busy`. Keep the note and use `trailmix open --meeting ID` when the workspace is available. If a launch or selection might arrive late, check the original server manually instead of retrying. Never repeat creation to fix navigation. A matching request replay or interrupted preparation recovery returns the saved result with exit 0 and `no automatic Open` on stderr. It won't open a second editor or undo a reschedule.

Without a date, the note goes in today's folder and stays unscheduled. Otherwise TrailMix uses the initial scheduled date for the folder and template. A custom template keeps its heading. Without one, the title becomes the heading. A missing time expands to empty text. Use a regular local template and notes directory without symlinks. Optional UTF-8 agenda input, up to 1 MiB, goes in the note, not the catalog.

Use ISO dates or `today` and `tomorrow` in the specified zone, defaulting to the local calendar. Times require a named timezone such as `UTC` or `America/New_York`. TrailMix rejects skipped or repeated times. Duration is positive elapsed time in whole seconds. Rescheduling replaces the entire schedule, so include the time and duration again to keep them. It never moves or edits the note, even when open.

`meetings upcoming` only reads metadata. It shows date-only meetings through their scheduled day and timed meetings until their start. It sorts by scheduled date, then local start label and ID. Use `meetings list` to include unscheduled notes. Its date stays the original folder date.

For automation, pass a fresh random 32-character lowercase hex ID with `new --request-id` after the title. This becomes the meeting ID. Both writes print the ID and requested schedule to stderr before applying. After interruption or `preparation_busy`, retry creation with that ID, the same title, resolved schedule and agenda. A completed request returns the current schedule. A pending request requires the original settings and template. If the note differs, TrailMix leaves it alone and reports `preparation_pending`. Preserve the note and the private `prepared/` directory together. Don't use older writers with this home.

### Record a prepared meeting

Use the full ID from `new` or `meetings list`. Save the note first and keep its single identity marker intact. For example, to start an early call:

```sh
trailmix start --meeting aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
trailmix status
```

This records both audio tracks and writes local evidence. The default tmux workspace opens the original note. With Rex, select the prepared tab manually. Use `trailmix open --meeting ID` to restore the note in an existing editor. Don't repeat `start` after a navigation error. The schedule doesn't set the capture clock or move the file. Hosted transcription sends audio to the configured provider. Add `--backend deepgram` or `--backend openai` to override it for this recording. After stop, automatic recap can send notes and transcript content to your assistant. Both services may charge. Get approval before starting.

Only `recording` confirms capture. Repeating the same active ID returns status without opening another editor. Use `open` for navigation. A different active recording, low-level capture or an active backend override request conflicts. If startup times out or navigation fails, check `trailmix status` and compare the meeting ID before using `open` or `stop`. Never retry with `toggle`.

Each ID gets one recording attempt. Reservation removes it from upcoming meetings and prevents rescheduling. If launch fails, check `meetings show ID` as well as status. An `unresolved` reservation blocks another attempt even if the recorder appears idle. Preserve the note and private home for recovery. Don't delete a reservation or use an older binary to bypass it.

### Find a saved meeting

```sh
trailmix meetings list
trailmix meetings list --since 7d --json
trailmix meetings show aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa --json
trailmix meetings show aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa --coverage --json
```

Replace the example ID with the full 32-character hex ID from the list. Titles can repeat. Omit `--json` for text. The list uses saved meeting dates, newest first, then ID. `--since 7d` includes today and the previous six local calendar dates. Undated entries appear last with an issue.

Both commands read local metadata only. They don't open notes, check editors, contact providers, take locks or repair history. They list meeting associations, not capture-only recordings. A present note hasn't had its marker checked. A recap `candidate` means a file exists, not that it can be restored.

Capture and transcription describe saved state, not live activity. Capture can fail even when transcription of the saved audio completed. A published retry takes precedence over the original status. An association without a recording path has an unknown recording history.

For display, use `meeting.coverage.health_display` when available. Its `summary`, `warning` and `details` also appear under `health_display` in `trailmix transcript --json`. The transcript view can exclude pending IDs already present in the finalized passages. The transcript view warns when submission accounting is unavailable. The catalog reads only saved metadata, without checking the usage ledger. It flags session track errors when the session is newer or no status was published, without changing published counters. A published replay takes precedence. If a later session timestamp would hide it, transcript JSON includes `published_transcription` for display alongside the unchanged `transcription` field. When a legacy numeric zero stands in for missing telemetry, `health_display.missing_bounds` identifies the affected tracks or overall boundary. Saved activity is unverified. Use the raw fields for automation and `trailmix status --brief --json` to check the live recorder.

Add `--coverage` before optional `--json` to inspect saved status counters, not transcript accuracy or the contents of passage files. Check `meeting.coverage.problem` first. Missing or changing metadata can leave coverage unknown. Each track reports textless finals separately within its final count. Provisional text is not evidence. Pending ranges use capture seconds, including the start and excluding the end. Overlaps count once per track. Don't add the two tracks to estimate elapsed time. An unprocessed suffix is unsubmitted. Other unfinalized audio need not be silence. Uncertain submission time has no known position. A capture discontinuity counts a clock jump, not a measured duration of lost audio.

Check `partial` and `issues` even on exit 0. A damaged entry need not hide the rest of the list. If the selected association is missing, invalid, ambiguous or changed during inspection, `show` exits 1 with a code on stderr and no stdout. For `state_changed`, read again before using the result.

### Estimate transcription usage

```sh
trailmix usage --meeting aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
trailmix usage --since 30d --json
```

Use a full ID from `meetings list`. Both commands read local meeting associations and recording metadata only. They need no key, make no account requests and never repair ledgers. Capture-only directories outside the catalog aren't included. The window covers today and the previous 29 local calendar dates by saved meeting date. It excludes undated meetings. Attempt dates are unknown, so a retry today counts against the original meeting, not today's spending.

Each track counts separately. One audio minute is 2,880,000 written PCM bytes including padding. One minute on each track gives two minutes, or USD 0.034 at the compiled OpenAI reference rate. A full replay counts again. This is a comparison at USD 0.017 per minute, not a verified historical price or invoice. Local writes don't prove receipt. `uncertain_bytes` are pending or unresolved reservations, not written audio.

Check `partial` and `issues` for exclusions. Missing or invalid ledgers have unknown units. Deepgram minutes have no price. The estimate excludes incomplete pre-ledger history, uncertain sends and assistant usage. Assistant telemetry is unavailable even when all transcription ledgers are complete. `estimated_subtotal_usd` is null without a usable priced estimate. Each ledger is a separate snapshot. Read again after recording or retry finishes. A missing or ambiguous selected ID exits 1 without a report.

### Revisit a meeting

```sh
id=$(trailmix meetings pick) && trailmix open --meeting "$id"
```

The picker needs a terminal on stdin and stderr. Choose a row by number. It prints only the full ID to stdout. Enter or `q` cancels with exit 1 and no ID. For scripts, select a full ID from `meetings list --json` instead.

`open --meeting ID` opens that exact note in the managed Neovim workspace, including a prepared note or yesterday's note during another recording. It doesn't start capture, change the active recording or fall back to the latest note. The plugin's existing automatic pickup of saved recaps still applies. Use plain `open` to return to the recording.

Explicit open and both saved recap commands check the note through its stored path. They require a regular file up to 32 MiB without hard links or symlinks, including symlinked parent directories. The standard macOS `/tmp` and `/var` aliases work. A linked notes root can work with plain `open` but fail with `note_path_invalid` here. Don't move files by hand to work around this check.

Only one command can select or launch an editor at a time, even for different meetings. If you see `meeting navigation busy`, wait for navigation to finish and retry `open --meeting ID`. A simultaneous start may already be recording despite a navigation error. Check `status` before taking another action. Historical navigation doesn't lock out `stop` or `new`.

### Naming a meeting

Notes start with second-resolution filenames, such as `10-31-00.md`. By default, the first successful recap selects a short descriptive title for an unnamed note that still has its exact built-in heading and timestamp-only filename. Custom headings, manually assigned names, and custom filenames are preserved. Later recaps do not change the selected name, even if the first rename is still pending. A named note uses the start hour and minute plus a descriptive slug, such as `10-31-engineering-product-standup.md`.

Renaming waits until capture/retry is idle and the meeting's editors and sidecars are closed. Save your notes and close the editor normally; the plugin starts a detached retry during closure. It never saves, closes, or discards a buffer to make a rename happen. Known recovery swap files keep the name pending and are never deleted automatically. Disable automatic naming with `trailmix config set recap.auto_name false`; this also stops pending automatic names from being applied. You can still choose a name explicitly:

```sh
trailmix title --meeting MEETING_ID "Engineering product standup"
```

The command updates the main heading, moves existing transcript and answers sidecars, and updates saved note associations. The meeting ID, original capture times, audio storage, and passage citations do not change. Filename collisions receive a numeric suffix rather than overwriting another meeting.

The explicit command also requires capture to be stopped and the meeting's editor to be closed. Use `trailmix open` to reopen the latest meeting at its new path. Close copies of the note or sidecars in external editors too; TrailMix checks managed editors and registered Neovim instances but cannot discover arbitrary unregistered editors. Do not open those files while renaming runs. Renaming refuses unsafe or ambiguous known editor state rather than risking unsaved text. Error rollback retains recovery copies when it cannot safely restore files, but this is not a crash-recoverable multi-file transaction. Do not rename meeting files with a plain filesystem move; TrailMix also stores their paths outside the notes directory.

Pending automatic names are stored privately with the recording. There is no permanent naming daemon. Closure retries have a bounded wait; a crash, slow shutdown, or active capture may leave a name pending. To retry an existing selection without a provider request:

```sh
trailmix title --meeting MEETING_ID --pending
```

Opening a historical note does not select a new name. Explicit recap generation or enqueueing may select one if the note is still eligible.

### Optional macOS meeting launcher

From source on macOS 15+, run `make launcher` to build the CLI and its adjacent `bin/trailmix-launcher`. Neither the installer nor the release archive includes this picker. Run `bin/trailmix launcher` to show it, even if the menu is hidden or not running. A second invocation raises the same panel and clears the filter. No global shortcut is installed. If Option+R is free, you can bind it to `trailmix launcher` in your own launcher. The shortcuts below work only while the picker has keyboard focus.

Type to filter upcoming preparations and history by date, title or full ID. Use Up and Down to select, Return to inspect actions and Command-O to open that exact note through the configured workspace. Check the message in the panel if navigation fails. Browsing never prepares, records or stops. Escape or leaving the panel dismisses it. Command-Q quits the picker. It also exits after a minute hidden unless a preparation is pending. Closing the panel never stops a writer or cancels a submitted command.

Review each of these actions, then press Command-Y to confirm or Escape to dismiss:

- Command-P opens Prepare. Tab through title, ISO date, time, named zone, duration and optional agenda. Press Command-P again to review. If creation is unconfirmed, Command-P reviews the same request for retry. The panel retains its inputs in memory until success or quit. Keep the request ID and inputs for CLI recovery with `new --request-id`. Scheduling never starts recording.
- After Return, Command-R is available for an unrecorded preparation, including one in history. It records that exact meeting once. The picker cannot verify which app was in front before activation. Rex can prepare a background tab, but you select it manually. Recording never waits for the picker to close. Command-O restores the note and shows tab directions. Command-K starts a separate Quick recording with a new note and no editor. Record and Quick require the capture helper. Run `make build` as well as `make launcher`. Both write locally and send microphone and system audio to the displayed transcription provider. Automatic recap can send notes and transcripts to your configured assistant. Both services may charge.
- Command-S targets the current writer shown above the list, even when it has no note. Stop acknowledgement does not confirm a save.

The panel waits up to 45 seconds for a preparation or start command. Check `trailmix status` and `trailmix meetings show ID` after an uncertain start or failed navigation. Use `meetings list` if Quick returned no ID. Never retry blindly or remove a reservation. Quit and relaunch with `TRAILMIX_DISABLE_LAUNCHER_ACTIONS=1` to keep browsing and Open without Prepare, recording or Stop.

Use the same shell environment each time. The existing TrailMix home must be yours and not group- or world-writable. Use a clean absolute path for `TRAILMIX_HOME`. The picker uses a private per-user socket under `/private/tmp`. Quit it before changing homes, tmux clients, Rex socket roots, settings roots or builds. The CLI waits up to three seconds for focus acknowledgement. Exit 0 has no output. On `launcher_unavailable`, check the visible panel before retrying. An empty catalog shows "No meetings" in the panel.

Set `TRAILMIX_DISABLE_LAUNCHER=1` to block activation from that environment. To remove the panel, quit it and remove `bin/trailmix-launcher`. The menu, `meetings pick` and ordinary CLI commands work independently.

### Optional external shortcuts

These are uninstalled examples, not TrailMix settings. Keep your current keys. Option+R is a personal candidate for showing the panel. Option+Shift+R would run **Quick immediately**, without the panel's confirmation. Quick creates a note, records both tracks and can send audio and meeting content to paid transcription and recap services. Disable key repeat. Don't bind Stop without a freshly verified writer target.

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

Before changing any binding, separately authorize a dummy executable trial through that launcher. Check argument boundaries, context and visible failures. A dummy trial cannot verify capture permissions. macOS may attribute Microphone and Screen & System Audio Recording to the launcher rather than your terminal. Check that separately in an approved capture trial. To withdraw these examples, leave the CLI and recorder alone. Restore a previously recorded binding only with separate permission.

### Optional macOS menu bar observer

From source on macOS 15+, `make menu` builds `bin/TrailMixMenu.app` and the adjacent CLI. It doesn't launch or install either. Use `make menu ARCHS="arm64 x86_64"` for a universal build. The ad-hoc signed menu isn't part of `make install` or the release archive.

To run it, start `bin/TrailMixMenu.app/Contents/MacOS/trailmix-menu` from the same shell environment you use for TrailMix. Keep the CLI beside the app for navigation. The existing TrailMix home must belong to you, with no group or other write access. Use an absolute, clean `TRAILMIX_HOME` if overriding the default. One observer holds `menu.lock` in that home. Don't remove the lock file while it's running.

The label shows state, confirmed capture time and warnings. Click to see both audio tracks, transcription and the last failure this observer saw. The expanded menu can show titles for up to three recent and three upcoming meetings. Open notes asks the CLI to check and open that exact ID. Reopen the menu for manual Rex directions or an error. History can be partial or unavailable. Use the arrow keys and Return in the menu.

Stop recording targets the writer shown when you opened the menu, even without notes. If the selection expires or changes, reopen the menu and check again. Acceptance doesn't confirm a save. Configured transcription, export and paid recap work can still run. Check `trailmix status` for the outcome. Hide for one minute or quit without affecting recording, CLI control or the tmux indicator. Starting the menu again requests fresh status.

### Recording indicator in tmux

While capture is active or has failed, the recorder sets the tmux user option `@trailmix_rec` on the server it was launched from (the default server from an external hotkey) and redraws attached clients. Add this to your status line:

```tmux
set -g status-right "#{?@trailmix_rec,#(~/.local/bin/trailmix status --tmux) ,}%R "
set -g status-right-length 60
```

`trailmix status --tmux` prints `● HH:MM` with the start time, `○ …` while starting, and a yellow `!txt` when live transcription is degraded. A failed or interrupted capture retains a yellow `!rec` warning after the recorder exits; the last recording's failure remains visible until a new recording replaces it. A normal stop clears the indicator. The command only runs while the option is set. The option is harmless if your status line never reads it. Use an absolute path; tmux jobs may not share your shell's PATH.

macOS also shows its own orange microphone indicator in the menu bar while any app, including TrailMix, uses the microphone.

### Terminal and focus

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

### Settings and templates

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

### Neovim companion

Add the plugin to your lazy.nvim configuration. The plugin and CLI come from the same repository; keep their versions in step.

```lua
return {
  {
    "cwebley/trailmix",
    lazy = false,
    opts = {
      cli = vim.fn.exepath("trailmix"), -- or an absolute path
      mapping = "<leader>mt", -- normal and insert mode; false disables the mapping
      ask_mapping = "<leader>ma", -- normal and visual mode; false disables it
      transcript_mapping = "<leader>mT", -- normal-mode toggle; false disables it
      transcript_jump_mapping = "<leader>ml", -- note to transcript; false disables it
      note_jump_mapping = "<leader>mh", -- transcript to note, then next-closest; false disables it
      note_jump_back_mapping = "<leader>mH", -- previous candidate; false disables it
    },
  },
}
```

`:TrailMixAddTimestamp` inserts a standalone `@MM:SS` line above the cursor, or `@HH:MM:SS` after an hour, leaving the cursor on the original line. It calls `status` asynchronously and requires the same meeting to be actively recording. `elapsed_seconds` comes from capture's roughly one-second updates. Historical status, an unreachable recorder, or a capture clock older than five seconds is rejected.

Only one insertion request can be pending. Moving the cursor, editing, leaving the buffer/window, or changing the meeting ID cancels that request. Calls time out after four seconds. Closing and reopening Neovim works because the note carries its identity.

TrailMix launches Neovim with a private local control socket for `open`. The plugin supplies timestamp editing, transcript inspection, and meeting questions. No Neovim lifecycle command is needed. Your editor configuration and hotkeys are installed by you; this checkout does not modify them.

Existing shortcuts can stay as they are. See [optional external shortcuts](#optional-external-shortcuts) before considering a change. Never use `toggle` to recover an uncertain start or stop.

### Transcript split

From a meeting note:

```vim
:TrailMixTranscript
:TrailMixTranscriptToggle
:TrailMixTranscriptJump
```

`TrailMixTranscript` opens a read-only vertical split on the right and leaves focus in your notes. It resolves the note's embedded meeting ID, even when a newer recording exists. Repeating the command reuses the split. It also works after stopping capture or reopening Neovim.

Within the same editor tab, closing and reopening transcript or answer views restores their cursor and viewport. A paused transcript stays paused when reopened; press `G` to resume following the latest text.

In normal mode, `<leader>mT` toggles the current meeting's transcript open or closed, from the note, answer view, or transcript itself. The `T` is uppercase; `<leader>mt` still inserts a timestamp. If answers are visible, the transcript opens above them in the right column. Closing either view lets the other fill that column. `:TrailMixTranscriptToggle` does the same without a mapping. Set `transcript_mapping` in the plugin's `opts` to change or disable the binding.

The split shows finalized passages in capture order, with source labels and time ranges. Partial provider text appears in a dimmed `Transcribing…` section. The header separates capture from transcription. A short tail means one unfinalized range of at most one second at the end of a track. A longer gap, an interior gap or unsubmitted audio gets a warning. A successful retry can cover the available audio without fixing a capture failure. Press `d` or run `:TrailMixTranscriptHealth` in the split to see errors and the bounds of merged incomplete ranges from the latest loaded snapshot. Press `q` or Escape to close the details. Refresh failures preserve the previous transcript and display a warning rather than replacing it with an empty result.

- Use normal Neovim window navigation, `/`, `n`, `N`, selection, and yank.
- A newly opened streaming transcript follows the latest preview, or the last finalized text if there is no preview. Moving the cursor, scrolling back, searching, or selecting pauses following. Press `G` in the transcript to resume; a counted motion such as `10G` stays paused.
- Refreshes preserve the passage under the cursor and the viewport when earlier finals arrive late. Rendering waits until a search or visual selection finishes.
- `q` closes the transcript window. Closing the last view stops its polling. Moving it to another tab or splitting its window is supported.

`TrailMixTranscriptJump` uses the standalone timestamp on the current line, or the nearest preceding timestamp, and focuses the transcript near that time. Anchors inside backtick or tilde fences are ignored. With no preceding anchor, navigation starts at `00:00`; the note remains untimed for AI context. Invalid anchors and times beyond the recorded duration report an error. The view includes up to about ten seconds of preceding passage context when it fits. Passage ranges locate the conversation, not individual words.

### Moving between notes and transcript

| Key | Command | From the note | From the transcript |
| --- | --- | --- | --- |
| `<leader>ml` | `:TrailMixTranscriptJump` | Transcript near the governing timestamp | Reports that you are already there |
| `<leader>mh` | `:TrailMixNoteJump` | Next-closest timestamp, after a jump from the transcript | Note timestamp closest in time to the passage under the cursor |
| `<leader>mH` | `:TrailMixNoteJumpBack` | Previous candidate | Same as `<leader>mh` |
| `<leader>mt` | `:TrailMixAddTimestamp` | Live timestamp while recording | Stamps the passage into the note; in visual mode, also quotes the selection |

`TrailMixNoteJump` works on the passage whose header, text, or trailing blank line holds the cursor. Timestamps in a note need not be in order, so it ranks every valid anchor by its distance in time from the passage start, earlier anchors first on ties, and ignores fenced or malformed ones. It reports the choice, for example `@00:55 · 3s before · 1 of 3`. Repeating it from the note steps to the next-closest anchor and wraps; `TrailMixNoteJumpBack` steps the other way. Moving the cursor off that anchor or editing the note ends the cycle, and the next jump must start from a passage again. If the note is not visible in the current tab, the jump opens it in a vertical split to the left of the transcript, reusing any loaded note buffer and its unsaved edits. A note without timestamps still opens and receives focus. The same keybind works in saved `.transcript.md` exports, using the passage header above the cursor. It resolves the note from a loaded buffer, the adjacent note file, or the saved meeting association, and checks the meeting ID before opening it.

From the transcript, `<leader>mt` inserts the passage's start as a timestamp line above the note's cursor and leaves focus in the transcript, so several moments can be stamped in a row. It works after the meeting too, because passages keep their capture times. With a visual selection, the timestamp comes from the first selected passage and the selected transcript text follows as a Markdown quote, one quote paragraph per passage; passage header lines are left out. Each stamp is one undo step in the note. The timestamp locates the passage, not the selected words.

Use `:TrailMixTranscript PASSAGE_ID` from the note or its transcript to jump to a finalized passage. After `retry` replaces a transcript, old links find the passage on the original track that covers the cited moment. If the replacement has no text there, the editor says so rather than jumping to nearby text.

The plugin reads local snapshots asynchronously, with one request at a time and a four-second timeout. It polls visible views every second, including stopped meetings so retry results appear. Hidden tabs do not make requests. Set `transcript_refresh_ms` in the plugin's `opts` to change the interval, with a minimum of 100 ms. Each refresh rereads every finalized passage, so cost grows with the meeting. A three-hour fixture of continuous speech on both tracks (about 2,600 passages, 1.2 MB of JSON) measured about 40 ms per CLI read and 10 ms of Neovim main-thread work per refresh on an Apple M4 Pro. No capture or provider request is started by viewing a transcript.

The editor uses this CLI interface, which is also available for scripts:

```sh
trailmix transcript --meeting MEETING_ID --json
```

It returns the verified `meeting_id`, `passages`, `transcription` status, and `duration_seconds` when session metadata exists. `--meeting` and `--output` are mutually exclusive. Omitting both retains the CLI's current-or-last-recording behavior. The JSON interface checks the association, recording, status, and passage identities without falling back to a newer meeting.

### Meeting recaps

The built-in meeting template starts with a dated heading and `## Rough notes`. Type your notes underneath. Custom template files are left unchanged.

After a workspace meeting stops and transcription finishes draining, the recorder queues a detached recap job. Generation runs even when Neovim is closed and uses the same assistant/provider settings as meeting questions. The worker uses a live unsaved note snapshot when one unambiguous registered editor can supply it; otherwise it uses saved notes. It saves results in private recording storage. Recap generation never rewrites the main note file; automatic naming is a separate guarded transaction that changes only the heading and filenames after editors close.

Automatic generation is enabled by default for future meetings. Disable provider requests after stop with `trailmix config set recap.enabled false`. The plugin option `recap_on_stop = false` disables automatic discovery and insertion in that editor, not the recorder's background generation.

The result appears in the same note, above your rough notes:

```markdown
# Meeting title

## Summary

## Observations

## Questions to follow up

## My commitments

## Rough notes
```

TrailMix updates the live buffer, not the file on disk. It does not save, reload the note, or change focus. You can keep typing while generation runs; current rough notes are preserved when the result arrives. If they changed since the request snapshot, a notice says to regenerate to include those edits. Save the note yourself when ready. Recap insertion is undoable.

```vim
:TrailMixRecap
:TrailMixRecapCancel
:TrailMixRecapRestore
```

`TrailMixRecap` generates again and replaces the previous generated sections, including your edits within them. The comments `<!-- trailmix: recap begin -->` and `<!-- trailmix: recap end -->` identify those sections; keep them. An internal result-ID comment identifies the recap already inserted, so reopening a saved note does not discard edits to the same recap. Rough notes are never replaced. `TrailMixRecapRestore` inserts the latest privately saved result without running the assistant again. Closing or replacing the source buffer while a request runs leaves the result in private storage rather than applying it to another buffer.

For an older plain note without `## Rough notes`, the first recap keeps the meeting identity and heading at the top and wraps the remaining original content in a Rough notes section without changing its text. Ambiguous layouts, duplicate boundaries, and existing unmarked recap sections are refused rather than overwritten. Add a single `## Rough notes` boundary yourself to clarify a custom template. Manually organized recaps are not automatically adopted or replaced.

The plugin checks loaded meeting notes for ready results, including hidden buffers and other tabs. It verifies the meeting marker against the current associated main-note path; copied notes and sidecars are not insertion targets. Opening a historical note may insert an existing saved result, but never starts a new provider request. Existing meetings are not backfilled simply by upgrading.

Automatic insertion defers while a cursor is inside the generated recap region. It also refuses ambiguous layouts, non-writable buffers, and known multiple editing copies across registered Neovim instances. A swap-file warning blocks automatic insertion for that buffer session; resolve recovery yourself, then use `TrailMixRecapRestore` explicitly. TrailMix never deletes swaps or chooses a recovery action. Editor registrations contain only process IDs and local control-socket paths under `TRAILMIX_HOME/recap-editors/`, with owner-only permissions. Arbitrary external editors cannot all be discovered. Keep copies in unregistered editors closed while automatic naming is pending.

The first recap's title is selected automatically for eligible unnamed notes, then applied through the safe rename transaction once editors close. Generated title suggestions from later recaps do not replace that selection. Failed recap jobs retain their inputs and errors, and retries are bounded rather than running indefinitely. `TrailMixRecapCancel` cancels the local request or asks the detached worker to cancel its active job; an already completed result remains available for explicit restore.

Important claims link to finalized transcript passages. Place the cursor on a recap citation and run `:TrailMixFollowCitation` to open its evidence; `:TrailMixBack` returns to the note. The prompt separates facts from interpretations, checks questions against the transcript, and restricts personal commitments to clearly accepted work. Capture and transcription warnings remain visible. Valid citations prove that the passage exists, not that the assistant interpreted it correctly; review the result and its sources. Audio track names are not speaker identities.

To read a saved recap without opening an editor, use the full meeting ID:

```sh
trailmix recap show "$id"
trailmix recap show "$id" --json
```

Both show and apply use the [historical note path checks](#revisit-a-meeting) and the same file restrictions for the saved result. Show reads local content. It returns the saved Markdown without the original notes snapshot. A missing result is an error, never a request to generate one.

For a separate, undoable buffer edit, run `trailmix recap apply "$id"`. It restores the latest saved result at the time of that command, replacing generated sections including edits inside them. It preserves rough notes, even in a hidden buffer. Review the result and save it yourself or undo once. Neither command launches an assistant.

Apply needs one matching note loaded in a verified TrailMix tmux or Rex editor with the updated plugin. It won't launch an editor or resolve swap recovery. If the buffer or saved result changes during selection, inspect it before retrying. For an unconfirmed response, check the buffer first. Close conflicting copies yourself. TrailMix cannot detect arbitrary external editors.

CLI generation saves the recap privately. With automatic naming enabled, an eligible closed note may also be renamed:

```sh
trailmix recap --meeting MEETING_ID           # Generate from saved notes
trailmix recap --meeting MEETING_ID --latest  # Read the latest saved result
trailmix recap --meeting MEETING_ID --status  # Inspect job and editor-conflict state
trailmix recap --meeting MEETING_ID --enqueue # Explicitly queue an older meeting
trailmix recap --meeting MEETING_ID --cancel  # Cancel an active background job
trailmix recap --meeting MEETING_ID --recover REQUEST_ID # Revalidate a retained failed response without a provider call
```

Job states are `none`, `queued`, `generating`, `ready`, `failed`, and `cancelled`. The same status response includes `title_state`, `title`, and `title_error` when a naming selection exists. A ready recap can still have a pending name because an editor, recovery swap, or active capture blocks renaming. There is no permanent daemon. A worker killed by a crash or reboot is reported as interrupted/failed when status is next read; use `--enqueue` to retry it explicitly. Status reads never invoke the assistant. A `ready` result means it is saved privately, not that an editor has saved it into the Markdown note.

`--recover` revalidates a failed request's saved assistant response against its retained finalized evidence. It does not run the assistant or take a fresh notes snapshot. Recovery refuses active jobs, invalid output, mismatched identities, and replacement of a different saved successful result. A recovered result follows normal safe editor pickup and automatic naming; it does not save a live buffer.

The editor uses `--stdin` with one JSON object containing `notes` and `note_path` to include unsaved text. Optional `editor_pid` and `editor_swap_paths` metadata keep automatic naming deferred for the calling editor and its known recovery files, including if it closes or crashes during generation. Results return JSON with generated Markdown, a suggested title, and the exact notes snapshot. Request snapshots and results live under the recording's private `recaps/` directory, not beside the note. Generation uses the existing context/output limits, timeout and cancellation handling. Recap output must follow the structured format requested in its prompt, even when `assistant.format` is `markdown`.

### Ask about a meeting

From a meeting note or its transcript:

1. Select text in visual mode and press `<leader>ma`. A quote preview appears separately from an empty question prompt. Type your question and press Enter. From the transcript without a selection, the passage under the cursor supplies context. From the note without a selection, the question has no selected text. `:TrailMixAsk` also works; an Ex range supplies its lines as context.
2. The answer view opens on the right and shows `Working…`. If the transcript is open, answers appear beneath it; otherwise they fill the right column. Focus stays in the note or transcript where you asked, and the selected quote remains visible in the pending answer.
3. Every request includes the question, selected text, the associated meeting notes, and the meeting's finalized transcript. Loaded notes contribute unsaved edits, even when hidden or in another tab. If the note is not loaded, TrailMix reads its saved file. Other meetings' notes are not included. Transcript selections omit display headers and retain finalized passage IDs; provisional text cannot be used as selected evidence.
4. The completed question, selected quote, and answer append to `NAME.answers.md` beside `NAME.md`. Selected transcript quotes include links to their source passages. The main note is neither saved nor edited by asking. Questions and agenda bullets trigger nothing until you explicitly ask.
5. Move into the answer window and press `gf` on a time-label citation such as `[12:14]`. The transcript above the answer jumps to the evidence, opening if needed. Backspace or `:TrailMixBack` returns focus to the answer and its reading position. Both views remain visible.

```text
Transcript and answers open:      Answers only:
┌──────────────┬──────────────┐   ┌──────────────┬──────────────┐
│              │ Transcript   │   │              │              │
│ Meeting note ├──────────────┤   │ Meeting note │ Answers      │
│              │ Answers      │   │              │              │
└──────────────┴──────────────┘   └──────────────┴──────────────┘
```

```vim
:TrailMixAsk
:TrailMixAnswers
:TrailMixAskCancel
:TrailMixFollowCitation
:TrailMixBack
```

`TrailMixAnswers` reopens saved answers without running an assistant. Owned `.answers.md` files opened with ordinary `:edit` also receive buffer-local citation and back mappings. `gf` keeps its normal behavior away from a TrailMix citation. `q` closes answer or transcript windows; it does not cancel an active question. Use `TrailMixAskCancel` to cancel. Exiting Neovim cancels pending commands. Closing a view, looking at evidence, or switching notes cannot make a late answer reopen a window or steal focus.

Answer views enable window-local word wrapping, including when reopened or restored after following a citation. This wraps the display without inserting line breaks in the saved Markdown or changing your note window's settings.

Submitting a question scrolls its answer window to the latest content without taking focus. It follows the completed answer when it arrives. Moving the cursor, scrolling, searching, or selecting text in that answer window pauses following so you can read earlier answers. Press `G` there to resume; a counted motion such as `10G` stays paused. Opening saved answers preserves your reading position. The assistant currently returns the completed answer in one update rather than streaming partial text.

Answers are Markdown with links of the form `[12:14](trailmix://meetings/MEETING_ID/passages/PASSAGE_ID)`. For Ask and recap, the assistant cites short references such as `[[passage:P017]]`. TrailMix resolves them against the request's saved finalized passages and writes links using the original passage IDs and capture times. Unknown or malformed references fail without appending an answer or replacing a recap. The error points to the private request directory for diagnosis. Answers with no transcript citations receive a visible `No transcript evidence cited` note. Valid references establish that evidence exists, not that it supports every claim; review the cited passage. The prompt preserves tentative notes, distinguishes agenda questions from established facts, and labels requested general explanations separately from meeting evidence.

#### Configure the assistant command

The default uses your existing OpenCode installation, provider configuration, and authentication:

```json
{
  "assistant": {
    "command": ["opencode", "run", "--format", "json", "--agent", "trailmix-ask"],
    "format": "opencode-json",
    "timeout_seconds": 180
  }
}
```

For OpenCode, TrailMix injects a process-local agent with tools disabled and sharing disabled. Each request gives it a fresh name and rewrites `--agent trailmix-ask` to select it, so an agent of the same name in your OpenCode configuration cannot merge in extra permissions. It does not install or modify OpenCode configuration files. TrailMix adds `--standalone` when OpenCode supports it so a shared server cannot miss the private agent. Do not use `--attach` with the TrailMix-managed agent. The subprocess receives the full prompt on stdin in a private request directory. OpenCode's existing model and provider settings determine billing; append `--model provider/model` to `assistant.command` to override them. Recap status shows a brief diagnosis for recognized OpenCode JSON errors even on a nonzero exit. Full runner output stays in the private request directory. The launcher checks PATH, then `~/.opencode/bin`, `/opt/homebrew/bin`, and `/usr/local/bin` for the default executable.

To use another headless CLI, point TrailMix at a command or wrapper that reads the composed prompt from stdin, returns only a Markdown answer on stdout, sends diagnostics to stderr, and exits nonzero on failure:

```sh
trailmix config set assistant.command '["/absolute/path/to/meeting-assistant"]'
trailmix config set assistant.format markdown
trailmix config set assistant.timeout_seconds 180
```

The command is an executable/argument array, never a shell-interpolated prompt. Executable names can resolve through PATH; executable paths must be absolute. The wrapper receives the citation instructions with the question and context. Copy references from that prompt; they are local to the request and may change in the next one. Tool permissions for custom commands are controlled by that command. Changing the command or appending model flags does not require a Neovim restart; settings are read per request.

Requests are bounded by the configured timeout, from 1 to 1,800 seconds. Cancellation terminates the runner's process group. Context above 2 MiB is rejected before invoking the assistant rather than silently truncated; the selected model may have a smaller context limit. Each output stream is bounded to 4 MiB. Failed requests retain input snapshots and diagnostics under the recording's `answers/REQUEST_ID/` directory. Concurrent CLI requests serialize their answer-file appends.

CLI equivalents:

```sh
trailmix ask --meeting MEETING_ID --question 'What did we decide about Friday?'
trailmix answers --meeting MEETING_ID
```

Without `--question`, `ask` reads one JSON object on stdin containing `question` and optional `notes`, `note_path`, `selection`, `selection_source`, and `selection_passage_ids`. The selection source is `note` or `transcript`; omitting it treats selected text as note text. Transcript selections require nonempty text and unique finalized passage IDs from the selected meeting. It returns JSON with the saved answer Markdown and paths. The editor uses this form to include unsaved notes. Each request uses one meeting; cross-meeting search and MCP remain future work.

#### Files alongside your notes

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

## Streaming transcription

OpenAI GPT Live and Deepgram Nova-3 both stream live into the same transcript panel. Save a direct API key for the backend you want:

```sh
trailmix auth deepgram status   # Check for a locally saved key
trailmix auth deepgram          # Only needed if the key is not saved
trailmix config set transcription.backend deepgram
trailmix start                  # Uses the saved default
trailmix start --backend openai # Override for one new meeting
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

Both backends send microphone and system audio over separate encrypted streams. Check workplace policy and get any required consent before sending either track. Nova-3 uses English streaming with `mip_opt_out=true`. That flag does not replace a review of your account terms. Nova-3 interim text can change; only reconciled final intervals become saved evidence. TrailMix skips conflicting overlapping finals without stopping the stream. Per-track status counts them as `overlapping_finals`, and uncovered audio stays pending. A clean close does not fill an unmentioned tail. `status` identifies the backend and model pinned to the recording. The helper saves original CAF audio and a second, mono signed PCM16 queue at 24 kHz. Go reads that queue independently of capture. Network delays do not block the native audio callback. The queue uses about 346 MB per hour for two continuously delivered tracks, in addition to the original CAF files and timing journals. CAF keeps each device's delivered format: system audio arrives as 48 kHz stereo 32-bit float, about 1.4 GB per hour, and a 48 kHz mono float microphone adds about 0.7 GB per hour. A three-hour meeting can therefore use roughly 7 GB.

For GPT Live, the local energy detector closes a turn after 600 ms below RMS 0.008, or after 15 seconds of uninterrupted audio. Capture gaps also close turns. Audio is sent while the turn is open. Entirely below-threshold turns are cleared rather than turned into evidence. This is a simple detector to evaluate on the real headset and call audio; quiet speech can be missed. A trailing speech turn shorter than 100 ms gets provider-only zero padding. Its evidence range excludes that padding.

`transcript` prints finalized text in capture order, followed by incomplete ranges and provisional text. Textless finals count toward coverage and remain in `transcript --json`, but do not appear in the editor, plain-text output, or Markdown export. Run it again to refresh. `status` includes per-track transcription health, incomplete ranges, submitted duration, estimated cost, and final counts. Source labels are `microphone` and `system`, not speaker names. Passage ranges identify submitted audio, not individual word timestamps.

If Deepgram returns a final beyond the submitted audio, the track error includes its stream-relative start, duration, and end, the number of samples submitted, the fractional overrun, and the samples already queued ahead. The counts use the 24 kHz PCM stream. This diagnostic contains no transcript text. Find it in `trailmix status --json` or the transcript panel's `d` view.

On stop, the helper drains its resamplers and closes the local files. Go then allows up to 12 seconds for remaining network work. A stopped recording can have degraded transcription; check both states. Missing credentials, rejected sessions, disconnects, and finalization timeouts retain local audio. Neither backend automatically retries after an unexpected network failure. GPT Live can roll over a planned session at the provider's expiry timestamp or after a conservative 55-minute lifetime, preserving the meeting clock.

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

### Provider facts checked September 23, 2026

- The [Realtime transcription guide](https://developers.openai.com/api/docs/guides/realtime-transcription) recommends `gpt-live-transcribe`, a transcription session with `session.update`, 24 kHz PCM, and client-side turn commits. This model does not support server VAD, word timestamps, confidence scores, or speaker labels.
- The [server events reference](https://developers.openai.com/api/reference/resources/realtime/server-events) supplies committed item IDs and transcript events. Finals can arrive out of turn order. TrailMix binds commit acknowledgments to local turns, then reconciles finals by item ID within each connection.
- The [model page](https://developers.openai.com/api/docs/models/gpt-live-transcribe) lists $0.017 per input audio minute and rate limits for paid tiers. Two continuously submitted tracks estimate to $2.04 per meeting hour, before retry overhead. Local duration-based estimates and provider usage are retained; neither is a verified invoice total.
- The [Realtime lifecycle guide](https://developers.openai.com/api/docs/guides/realtime-conversations) gives a general 60-minute session limit. TrailMix also respects an earlier returned `expires_at`. Hosted session rollover remains untested.

[Deepgram's listed Pay as You Go rate](https://deepgram.com/pricing) for Nova-3 English streaming is about $0.58 per meeting hour with two continuously submitted tracks, before credits or taxes. Deepgram says [opting out of model improvement does not change listed Pay as You Go or Growth rates](https://developers.deepgram.com/changelog/2026/3/5). TrailMix reports submitted and uncertain audio durations for Deepgram, not an estimated bill. Published rates can change, and recap and Q&A costs are separate.

## Agent guide

Run `trailmix skill` for Markdown or `trailmix skill --json` for the same rules and operation records. Neither reads settings or meeting history, starts helpers, contacts providers or installs anything. Examples use synthetic arguments. A listed command does not grant permission to run it.

Read the manifest from the binary you intend to use. Require `schema_version: 1` and `manifest_version: 1`. Match the operation key and check its effects before acting. The minimum CLI label is conservative: this build, not a claim about earlier releases. Labels such as `dev` need not be unique. If a version, effect or operation is unfamiliar or missing, stop and check the installed help. Regenerate after changing binaries. Breaking changes to operation semantics require a new manifest version.

## Scripting and output

The Neovim companion drives the CLI, and scripts can do the same. Commands with machine-readable output print exactly one JSON object on stdout. Its first field is `schema_version`:

| Command | Stdout |
| --- | --- |
| `skill --json` | `manifest_version`, `cli_version`, `rules` and `operations` with argv examples excluding the executable |
| Plain `status`, plain `stop`, `record`, `quick` | Recording status |
| `status --brief --json` | `observer_version`, `phase`, optional `reason`, and live `meeting_id`, `instance` and `sample` |
| `status --identity`, `stop --meeting ID --instance TOKEN --json` | `result`, plus `meeting_id` and `instance` on `identity` or `accepted` |
| `start`, `toggle`, `open` | Recording status, or the meeting association when nothing is recording |
| `meetings list [--since 7d] --json`, `meetings show ID --json` | Saved metadata under `meetings` or `meeting`, with `partial` and `issues` |
| `open --meeting ID` | Selected meeting association, even during another recording |
| `recap show ID --json` | Saved content: `meeting_id`, `recap_id` and `markdown` |
| `recap apply ID` | Local buffer edit: `meeting_id`, `recap_id` and `applied` |
| `title --meeting ID TITLE` | Updated meeting association |
| `transcript --json` | Finalized passages with transcription and capture health (plain text without `--json`) |
| `retry` | Final transcription state; the helper's repair progress goes to stderr |
| `ask`, `answers` | The saved answers view |
| `recap --meeting ID [--stdin | --latest]` | Generated recap, suggested title and source notes snapshot |
| `recap --meeting ID --status` | Job state, associated note path and known editor conflicts |
| `recap --meeting ID --enqueue`, `--cancel` | Queued, cancelled or existing recap job state |
| `devices`, `auth status`, `config show` | Microphones, credential presence, or settings |
| `usage --meeting ID --json`, `usage --since 30d --json` | `date_basis`, `meetings` with per-track attempt bytes, `priced_attempts`, `estimated_subtotal_usd`, `partial` and `issues` |
| `doctor --json` | The check list, under `checks` |

`meetings pick` prints a bare full ID on stdout, with the menu on stderr. Cancellation exits 1 without an ID. Plain `recap show ID` prints saved Markdown. Use `--json` for structured recap output.

`status --tmux` and `version` print a plain line, and `auth`, `auth logout`, and plain `doctor` print text for people.

Exit status is 0 or 1. Errors go to stderr, prefixed with `trailmix:`. `status --brief --json` exits 0 for every reported phase, including `unknown` and `unreachable`. Read `phase` to check for `idle`. `status --identity` and `stop --meeting ID --instance TOKEN --json` print a JSON `result` and exit 1 on a rejected, unavailable or uncertain exchange. Invalid arguments leave stdout empty. Other commands can also print JSON and exit 1: plain `status`, plain `stop`, `record`, `quick`, `start` and `toggle` when the session reports an error; `quick` when capture does not reach `recording`; `start` and `toggle` also when capture does not reach `recording` or the editor cannot open; `retry` when transcription remains incomplete; and `doctor --json` when a check fails. The JSON then describes that failed state, so read stdout before treating a nonzero exit as "no result". Other failures print nothing on stdout.

`schema_version` is 1. It increases when a field is removed or changes meaning; new fields can appear without a change. The Neovim companion reads only its own version and reports a mismatch as "update the trailmix CLI and plugin together", so install both from the same checkout or release.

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

## Try your meeting setup

For each normal trial, record 20–30 seconds, speak, play remote speech or other recognizable audio, then stop and listen to both tracks:

1. Mac microphone with Bluetooth headphones for playback.
2. Bluetooth microphone with Bluetooth headphones for playback.
3. Simultaneous local and remote speech. Check both tracks, microphone bleed, and timing.
4. Disconnect the headphones during capture. Check for a reported error, missing-track warning, or output-route change. Stop explicitly if capture continues.

Also start a recording, close the starting terminal, and stop it from another terminal. Check an existing output directory is rejected.

Record the headset model, microphone ID, audible quality, timing offsets, discontinuities, and any permission/device trouble. Native capture remains provisional until this works in a real call. FFmpeg plus BlackHole is the fallback if native capture proves unsuitable.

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

In a source checkout, see [developer fixture replay](docs/features/transcription-fixture-replay.md) to compare the current adapters with the same audio. Loopback is the default and does not contact a provider.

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

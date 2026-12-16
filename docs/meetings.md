# Meeting notes

Choose `new` to prepare a note, `quick` to record without an editor, or `start` to record with your [workspace](workspaces.md). Get consent before recording. Both Quick and Start send audio for [transcription](transcription.md) when configured. [Automatic recaps](assistant.md) are on by default and can send text to a separate service.

| Command | Effect |
| --- | --- |
| `trailmix quick` | New note and hosted transcription, no editor |
| `trailmix start` | New note, hosted transcription, configured workspace |
| `trailmix open` | Return to the active or latest meeting note; never capture |
| `trailmix status` | Capture state, actual microphone, transcription health |
| `trailmix stop` | Finalize capture; leave notes and focus alone |
| `trailmix toggle` | Full start when idle; stop active capture otherwise |

While recording, TrailMix prevents idle display sleep and idle system sleep so ScreenCaptureKit keeps its display target even when you are not using the keyboard or mouse. Normal sleep settings resume when capture stops or fails. This does not prevent closing the lid, manually putting the Mac to sleep, or guarantee capture survives locking the screen. Recordings stop automatically after 3 hours, so a forgotten session cannot run overnight; `status` then shows a warning naming the limit. Low-level `record --max-duration 90m` sets a different limit. With tmux, repeated `start` reopens the active meeting. With Rex, use `trailmix open` instead. An active low-level recording without notes blocks `start`; `toggle` can still stop it. Capture continues if the editor closes, transcription fails, or navigation fails. A navigation error reports the note path and, for tmux, may include an attach target. Follow the recovery directions or finish with `stop`. If a Rex launch is unconfirmed, don't repeat it. Startup can remain `starting` while macOS asks for permission. Only `recording` confirms capture.

## Record without opening an editor

Use `trailmix quick` for an unscheduled call. It creates an untitled Markdown note and records both tracks without checking for a workspace or opening the note. It never selects a scheduled meeting. You still need valid settings, a writable notes directory and any configured template and microphone. If a recording is already active, even a note-free one, `quick` reports `recording_conflict` without creating a note or stopping capture.

For scripts and agents, get approval for recording, local writes and possible charges first. Audio goes to the configured transcription provider. Automatic recap, if enabled, can send notes and transcript text to the configured assistant after stop. Use `trailmix record` without `--transcribe` for capture alone.

Only `recording` confirms capture. After a timeout or launch error, run `trailmix status` and compare the meeting ID before using `open` or `stop`. Don't retry blindly or use `toggle`. Check `trailmix meetings list` for a retained note. A failed launch can leave the recording relationship unknown. A new `quick` while idle creates another meeting.

## Prepare a meeting without recording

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

## Record a prepared meeting

Use the full ID from `new` or `meetings list`. Save the note first and keep its single identity marker intact. For example, to start an early call:

```sh
trailmix start --meeting aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
trailmix status
```

This records both audio tracks and writes local evidence. The default tmux workspace opens the original note. With Rex, select the prepared tab manually. Use `trailmix open --meeting ID` to restore the note in an existing editor. Don't repeat `start` after a navigation error. The schedule doesn't set the capture clock or move the file. Hosted transcription sends audio to the configured provider. Add `--backend deepgram` or `--backend openai` to override it for this recording. After stop, automatic recap can send notes and transcript content to your assistant. Both services may charge. Get approval before starting.

Only `recording` confirms capture. Repeating the same active ID returns status without opening another editor. Use `open` for navigation. A different active recording, low-level capture or an active backend override request conflicts. If startup times out or navigation fails, check `trailmix status` and compare the meeting ID before using `open` or `stop`. Never retry with `toggle`.

Each ID gets one recording attempt. Reservation removes it from upcoming meetings and prevents rescheduling. If launch fails, check `meetings show ID` as well as status. An `unresolved` reservation blocks another attempt even if the recorder appears idle. Preserve the note and private home for recovery. Don't delete a reservation or use an older binary to bypass it.

## Find a saved meeting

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

## Estimate transcription usage

```sh
trailmix usage --meeting aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
trailmix usage --since 30d --json
```

Use a full ID from `meetings list`. Both commands read local meeting associations and recording metadata only. They need no key, make no account requests and never repair ledgers. Capture-only directories outside the catalog aren't included. The window covers today and the previous 29 local calendar dates by saved meeting date. It excludes undated meetings. Attempt dates are unknown, so a retry today counts against the original meeting, not today's spending.

Each track counts separately. One audio minute is 2,880,000 written PCM bytes including padding. One minute on each track gives two minutes, or USD 0.034 at the compiled OpenAI reference rate. A full replay counts again. This is a comparison at USD 0.017 per minute, not a verified historical price or invoice. Local writes don't prove receipt. `uncertain_bytes` are pending or unresolved reservations, not written audio.

Check `partial` and `issues` for exclusions. Missing or invalid ledgers have unknown units. Deepgram minutes have no price. The estimate excludes incomplete pre-ledger history, uncertain sends and assistant usage. Assistant telemetry is unavailable even when all transcription ledgers are complete. `estimated_subtotal_usd` is null without a usable priced estimate. Each ledger is a separate snapshot. Read again after recording or retry finishes. A missing or ambiguous selected ID exits 1 without a report.

## Revisit a meeting

```sh
id=$(trailmix meetings pick) && trailmix open --meeting "$id"
```

The picker needs a terminal on stdin and stderr. Choose a row by number. It prints only the full ID to stdout. Enter or `q` cancels with exit 1 and no ID. For scripts, select a full ID from `meetings list --json` instead.

`open --meeting ID` opens that exact note in the managed Neovim workspace, including a prepared note or yesterday's note during another recording. It doesn't start capture, change the active recording or fall back to the latest note. The plugin's existing automatic pickup of saved recaps still applies. Use plain `open` to return to the recording.

Explicit open and both saved recap commands check the note through its stored path. They require a regular file up to 32 MiB without hard links or symlinks, including symlinked parent directories. The standard macOS `/tmp` and `/var` aliases work. A linked notes root can work with plain `open` but fail with `note_path_invalid` here. Don't move files by hand to work around this check.

Only one command can select or launch an editor at a time, even for different meetings. If you see `meeting navigation busy`, wait for navigation to finish and retry `open --meeting ID`. A simultaneous start may already be recording despite a navigation error. Check `status` before taking another action. Historical navigation doesn't lock out `stop` or `new`.

## Naming a meeting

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

[All guides](README.md)

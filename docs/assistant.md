# Recaps and questions

**Before your first meeting:** Automatic recaps are on by default. The assistant can receive notes, including unsaved changes, and transcript text. To turn off automatic generation for future meetings, run `trailmix config set recap.enabled false`. [Configure the assistant](#configure-the-assistant-command) separately from transcription.

## Meeting recaps

The built-in meeting template starts with a dated heading and `## Rough notes`. Type your notes underneath. Custom template files are left unchanged.

After a workspace meeting stops and transcription finishes draining, the recorder queues a detached recap job. Generation runs even when Neovim is closed and uses the same assistant/provider settings as meeting questions. The worker uses a live unsaved note snapshot when one unambiguous registered editor can supply it; otherwise it uses saved notes. It saves results in private recording storage. Recap generation never rewrites the main note file; automatic naming is a separate guarded transaction that changes only the heading and filenames after editors close.

The plugin option `recap_on_stop = false` disables automatic discovery and insertion in that editor, not the recorder's background generation.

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

Both show and apply use the [historical note path checks](meetings.md#revisit-a-meeting) and the same file restrictions for the saved result. Show reads local content. It returns the saved Markdown without the original notes snapshot. A missing result is an error, never a request to generate one.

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

## Ask about a meeting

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

## Configure the assistant command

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

[All guides](README.md)

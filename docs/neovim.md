# Neovim companion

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

Existing shortcuts can stay as they are. See [optional external shortcuts](macos.md#optional-external-shortcuts) before considering a change. Never use `toggle` to recover an uncertain start or stop.

## Transcript split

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

## Moving between notes and transcript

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

See [recaps and questions](assistant.md) for the assistant commands and citation navigation.

[All guides](README.md)

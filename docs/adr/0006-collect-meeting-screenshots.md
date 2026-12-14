# ADR 0006: Collect native screenshots and attach them to meeting notes

Status: Proposed. Not implemented. Independent of the audio and recap proposals.

## Context

Someone who takes a screenshot during a call may want to find it later, read the surrounding transcript and attach it to a note without editing mid-call. Collecting files saved by native shortcuts avoids building a new capture tool or recording the screen continuously.

## Decision

### Keep the macOS shortcuts

The user chooses a dedicated local folder such as `~/Pictures/Screenshots` in [macOS Screenshot options](https://support.apple.com/en-us/102646), then opts in by pointing TrailMix at it. TrailMix does not change the save location, intercept keys, or ask for new screen capture permissions for this feature.

- With a workspace meeting recording and collection enabled, copy new still images from that folder into the meeting's private gallery. This works for files saved by `⌘⇧3`, `⌘⇧4`, and the still modes of `⌘⇧5`. Ignore existing files, video files, and clipboard-only captures. Outside a meeting, TrailMix does nothing. The macOS originals always stay put.
- Setup must say that **any new supported image saved to this folder during a meeting can be collected**, including unrelated screenshots. Offer a pause for the current meeting. Don't require per-image approval or add an in-call prompt. Recommend a folder outside synced storage.
- Treat a folder event as a signal to check for a finished file, not as a capture timestamp. Deduplicate repeated events and don't ingest files carried over from an earlier meeting or from a paused interval. Pin collection to the verified meeting ID. Show a defensible file-based estimate as `~12:34`, never as exact frame time. If the time is unknown but the meeting is clear, keep the image untimed. If meeting ownership is ambiguous near start, stop, or a switch, leave the original for manual import. Manual import takes an explicit meeting and optional time; the user can also set time from a transcript passage later.

### Browse with the keyboard; attach only on request

`<leader>ms` opens the gallery for the note or transcript's verified meeting, never the latest meeting by default. Show the selected image's position, timestamp or untimed state, and optional description. `j` and `k` step through images, `Enter` opens the current image locally, `t` jumps to the transcript, and `q` closes the gallery. Back from the transcript restores the same selection. If the target time falls in a transcript gap, say so and label any nearby context as such. The gallery still works without a transcript.

`a` attaches the selected image at the position in the meeting note the user was editing. When opening from a transcript without an established note insertion point, ask the user to choose a spot rather than guessing. Attachment copies the image into a stable meeting-specific assets folder beside the note, then inserts ordinary Markdown using the existing [timestamp syntax](../../README.md#neovim-companion):

```markdown
@12:34
![Settings dialog](./assets/MEETING_ID/SCREENSHOT_ID.png)
```

An untimed attachment has no timestamp unless the user sets one. Don't autosave the note. Repeated attachments can reuse the same asset. The note and assets travel together; the note alone does not carry the image. Make it clear that removing a private gallery copy does not remove an asset explicitly attached to a note, and neither action deletes the macOS original. Only attachments go beside the note; no pixels go to recap or Q&A providers.

Try inline preview for the gallery and attached images on Ghostty → tmux → Neovim. Keep it optional and don't change terminal settings automatically. If inline preview isn't reliable, keep the keyboard list and explicit local viewer. Try one window that can step through the gallery before building a terminal renderer from scratch.

## Tradeoffs and gate

Watching a folder preserves muscle memory and works without custom capture UI. It trades exact timing and knowledge of the capture gesture for a simple setup. Intercepting the normal shortcuts or adding a separate TrailMix hotkey is deferred unless this proves too unreliable in practice. Screen replay is a separate proposal.

Use a private `TRAILMIX_HOME`, generated images, and known synthetic transcript cues. Take screenshots before, during, and after a test meeting, including a pause, a delayed save at stop, and a second meeting. Confirm only unambiguous files are collected, estimates reach the intended context, and the originals are untouched. Reopen the older meeting, find the right image with the keyboard, jump to the transcript, and attach it without autosaving or losing the original note position. Confirm the attachment still opens after deleting the source file and moving the note together with its assets. Repeat with inline preview disabled. No real meeting data or provider calls are needed.

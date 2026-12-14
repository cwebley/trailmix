# Product vision

## Shipped baseline

The [shipped CLI](../../README.md) starts a workspace meeting with tmux and Neovim. Low-level `record` needs neither. There is no general history picker.

## Approved direction

TrailMix should evolve from a CLI-driven recording and Neovim meeting-notes tool into a local-first meeting application that remains excellent for terminal users.

The product should support:

- Meeting preparation.
- Scheduled and impromptu meetings.
- Reliable recording.
- Transcription with multiple engines.
- Meeting discovery.
- Recaps and questions.
- Historical evidence.
- Usage estimates.
- Keyboard-driven macOS interaction.
- Optional terminal workspaces.
- Optional calendar and speaker context.
- Complete CLI and agent accessibility.

The central architectural decision:

> A meeting exists independently of its recording.

A user can create a meeting, prepare talking points, reschedule it, record it later, or never record it at all.

A prepared note without a recording is a valid meeting, not necessarily an error.

## First end-to-end journey

Find yesterday's meeting, distinguish failed capture from completed transcription, inspect the saved recap, reopen the existing note, restore the recap without generating another one, then inspect estimated spend and unknowns. No Rex, active recorder or provider account should be needed. The first guarded restore targets Neovim. An unmanaged editor can show saved results without claiming safe insertion.

Defer cross-meeting search and automatic agenda comparison. The first milestone is [discovery alone](implementation/001-meeting-catalog.md).

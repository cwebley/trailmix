# Decisions and open questions

## Review decisions that supersede earlier proposals

| Decision | Consequence |
|---|---|
| Meetings exist independently of recordings. | Preparation is valid without audio. Empty legacy directories are ambiguous. One recording initially. |
| Start with associations only. | The early combined discovery, coverage and cost proposal is split. No second database or migration in 001. |
| Keep scheduling separate from capture and file location. | Rescheduling is not a move, a merge, an external update or permission to record. |
| CLI first, no required daemon. | Every meaningful action needs an explicit noninteractive path. The generated skill follows shipped operations incrementally. |
| Capture ownership stays with the writer. | Never block explicit stop on focus. Stale or incompatible observers cannot stop a new recording. |
| Preserve existing shortcuts now. | The eventual personal preference is Option+R for the launcher and Option+Shift+R for quick recording, not a mandatory toggle binding. |
| Keep tmux, offer a system editor and implement native Rex in Release 3. | Keeping tmux available does not mean silently falling back. No shim or nested tmux. Reuse verified active editors across preference changes. |
| Personal Rex tabs may show titles even in shared views. | Labels are optional, not identity. Keep the menu bar label private. No work policy change. |
| Separate transcription, recap and question choices. | Keep OpenCode and generic commands. No automatic OpenRouter or other fallback after failure. |
| Preserve pins and historical citations. | Retry and new-model evidence are different operations. Offline qualification precedes live local processing. |
| Keep speakers and calendar independent. | No attendance inference, cross-meeting voice database or automatic recording. |

## Corrections and limits

The local recovery note predates full Deepgram replay. See `internal/transcription/deepgram_retry_test.go`. Today's retry preserves citation anchors, not immutable original wording. New revision history is future work. Existing lifecycle locks and status repair make some apparently observational commands unsuitable for discovery. The [source map](02-architecture.md) identifies the specific paths.

No external qualification was performed. The proposed Rex APIs, assistant auth and billing, Google scopes, local engine performance and macOS activation behavior need separate verification. Possible gaps are not a diagnosis of real meeting history.

## Open questions

Do not block the initial catalog on these.

- Exact scheduling metadata schema and migration policy.
- Whether the initial picker is purely terminal-based or minimal interactive selection.
- Final shortcut assignments.
- macOS application packaging and launcher IPC.
- Fresh-install workspace default migration.
- Exact Rex target ownership API.
- First new subscription CLI adapter after qualification.
- Current provider prices and billing semantics.
- Local Whisper engine and model selection.
- Speaker diarization engine.
- Calendar authorization scope.
- Google Meet event and artifact availability.
- Meaningful coverage severity thresholds.
- Multi-segment recordings.
- Safe prepared-meeting and quick-recording merge semantics.

Resolve each at its owning slice. Treat proposed names, JSON fields, deadlines and private formats as reviewable even where the user journey is decided.

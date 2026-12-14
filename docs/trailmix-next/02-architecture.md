# Architecture

## Approved boundaries

```text
Human / script / skill / Neovim / macOS observer
             | versioned CLI operations
             +-- discovery: read saved metadata only
             +-- meeting commands: identity, schedule, note safety
             +-- recorder control: detached writer -> native helper
             |                                  -> PCM + timing -> transcription
             +-- navigation: workspace target -> editor -> optional OS focus
             +-- generation: evidence snapshot -> assistant -> validated result
```

A client requests an action. It never owns the recording. Closing a client, losing a terminal or failing to focus must leave control available. No daemon is needed to browse history. Keep workspace choice, status display, capture, transcription and assistant selection independent.

1. Recorder ownership remains independent of all user interfaces.
2. The CLI is the authoritative operational contract.
3. Every application action should have an equivalent noninteractive CLI operation where meaningful.
4. The generated skill describes the installed CLI, not future functionality.
5. Stable meeting identity is independent of file names and terminal windows.
6. Reading metadata must not initiate mutation or provider work.
7. Provider destinations and potential charges are explicit.
8. No silent provider or workspace fallback.
9. No duplicate meeting notes or conflicting managed editors.
10. Existing supported configurations remain compatible.
11. No permanent central daemon is required.
12. Optional observers and integrations may fail without affecting capture.
13. Raw evidence outlives interpretations and generated summaries.
14. Application-specific consent and platform permissions remain separate.
15. Do not weaken strict historical validators to accommodate new formats.

## Shipped behavior to preserve

Do not replace TrailMix's existing implementation wholesale.

Preserve:

- Detached Go recorder.
- Native capture helper supervision.
- Unix-socket recording control.
- Independent local microphone and system tracks.
- Recorder-owned stable meeting IDs.
- Native capture timing and discontinuities.
- Durable transcription evidence.
- Strict recording-format and transcription-pin validation.
- Existing OpenAI and Deepgram retry.
- Historical citation resolution.
- Unique note creation and meeting markers.
- Private Neovim control sockets.
- Unsaved buffer restoration.
- Registered editor discovery.
- Guarded title transactions and rollback.
- Detached recap generation.
- Saved recap results.
- Undoable Neovim recap insertion.
- Citation validation.
- Existing generic assistant command support.
- Existing OpenCode behavior.
- Existing schema-version-1 output compatibility.
- Capture-only operation without workspace dependencies.

## Source map at review

### Recording lifecycle

`internal/recorder/cli.go:75` acquires the shared lifecycle lock for start, record, toggle, open, stop and title commands.

`internal/recorder/workspace.go:55` permits waiting up to 50 seconds to acquire it.

The lock currently includes potentially slow navigation. A hung editor or terminal operation can delay stop.

`internal/recorder/recorder.go:153` already has idempotent internal recording-stop behavior.

`internal/recorder/recorder.go:240–335` handles shutdown, capture finalization, transcription drain, transcript export and subsequent detached recap scheduling.

Preserve recorder ownership and shutdown ordering.

### Meeting associations

`internal/recorder/workspace.go:21–164` defines the existing association format, note creation and note validation.

The existing `meetingNote` embeds `navigation.Target`.

Current validation requires the tmux-style daily session convention. This validation is used outside navigation, including recap and answer processing.

Avoid breaking historical associations while extracting workspace-specific behavior.

`internal/recorder/recorder.go:196–215` associates the recording directory with the meeting and publishes the latest meeting.

### Read-only operations

Current helper functions are not universally side-effect-free.

`internal/recorder/client.go:104–145` can create a lock file while establishing recorder state.

`internal/recorder/recap_jobs.go:334` can repair and persist interrupted worker state.

Do not simply call existing command handlers when implementing a strictly read-only catalog.

### Navigation

`internal/navigation/navigation.go:73` hardcodes tmux-oriented preflight.

`navigation.go:196–258` performs tmux selection or terminal attachment.

`navigation.go:260–435` contains the existing editor creation, tag discovery, private socket launch, readiness, process validation and buffer restoration.

`navigation.go:482–560` derives desktop focus from terminal process ancestry.

`internal/navigation/title.go` implements managed-pane inspection, editor safety and reversible retitling.

`internal/navigation/recap.go` already discovers managed and registered editor sockets independently of tmux.

### Recap

`internal/recorder/recap.go:305–335` loads a saved recap and validates its identity.

`lua/trailmix/recap.lua:470–546` contains the existing explicit, guarded restore workflow.

Preserve this rather than introducing an independent Markdown overwrite path.

`internal/recorder/recap_jobs.go` implements detached scheduling and bounded attempts.

Current automatic recap jobs permit up to two provider attempts. Future billing-aware profiles must account for uncertain submission and retries.

### Coverage

`internal/recorder/recap.go:706–743` produces the generic coverage warning when:

- Overall transcription is not complete.
- No finalized passages exist.
- Either track is missing.
- Either track is incomplete.
- Either track reports an error.
- Any pending range exists.
- Any provisional text remains.

There is no minimum threshold for a gap.

Frequent warnings have been reported. Their cause is unknown.

Uncovered Deepgram tails are one hypothesis to test with synthetic intervals.

`internal/transcription/store.go:327–357` is relevant to pending interval accounting.

### Usage

`internal/transcription/usage.go` persists per-attempt written and uncertain audio bytes, replay flags, provider/model identity and legacy completeness.

Existing accounting converts 48,000 PCM bytes to one submitted second per track.

The current compiled OpenAI estimate is $0.017 per submitted minute. This is existing source behavior, not an independently verified current price.

The ledger does not estimate Deepgram charges.

Existing usage attempts lack reliable attempt timestamps. Do not silently misattribute historical replay costs.

### Transcription providers

`internal/transcription/intent.go` validates exact supported backend/model/segmentation combinations.

`turn_backend.go` represents committed turns and is not a general-purpose interface for all transcription engines.

`stream.go:163` dispatches separate Deepgram processing.

`retry.go:53` supports both existing providers.

`deepgram_retry_test.go` verifies Deepgram full retry and historical citation anchors.

### Assistant execution

`internal/assistant/runner.go` combines reusable process supervision with OpenCode-specific behavior.

Preserve bounded execution, process-group cancellation, prompt and output limits, managed-agent constraints and citation validation.

Extract OpenCode-specific behavior before introducing additional adapters.

## Proposed change boundaries

Keep discovery next to private recorder types at first. Share pure projections of saved state across readers. Keep locks, repair, export, focus, credential access and network calls out of those projections. A catalog result is never a capability to mutate: resolve the exact identity and check current ownership again at the point of action.

Extract adapters under existing tests rather than moving all packages together. Treat legacy associations, recording format, CLI JSON, skill manifest and evidence revisions as separate version contracts. See [migration](15-data-migration-and-rollback.md) and [qualification](16-testing-and-qualification.md).

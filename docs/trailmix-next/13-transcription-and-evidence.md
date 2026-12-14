# Transcription engines and local Whisper

## Shipped baseline

`internal/transcription/intent.go` validates exact pins. Both hosted backends support full replay. `retry.go` publishes `recovered.json` only after successful complete replacement and guards against losing all text on a previously populated track. Old links retain track/time anchors, not necessarily old words. See `deepgram_retry_test.go`.

## Approved direction and proposed interfaces

Introduce a small compiled-in capability registry, not arbitrary runtime plugin loading.

Profiles declare:

- Live capability.
- Offline capability.
- Replay support.
- Partial results.
- Final timing behavior.
- Segmentation strategy.
- Speaker capability.
- Usage support.
- Local versus hosted execution.
- Pricing availability.

Do not force distinct engines into a generic committed-turn protocol.

OpenAI uses committed turns.

Deepgram uses provider-defined finalized spans.

Local Whisper may use overlapping decode windows.

Normalize emitted evidence, timing, health, provisional results and accounting at the shared boundary.

Preserve strict recording intent validation.

## Local Whisper

Begin with qualified offline batch transcription on synthetic audio.

Measure:

- Model initialization.
- Memory usage.
- Two-track throughput.
- Sustained backlog.
- Timestamp alignment.
- Capture gap handling.
- Window overlap and duplication.
- Cancellation.
- Privacy and network independence.

Explicit model provisioning only.

No implicit model download while recording.

Do not assume Whisper provides speaker diarization.

Only advertise live capability after separate qualification.

## Evidence revisions

Distinguish retry from cross-model retranscription.

Existing retry remains pinned to original recording intent.

A new model or engine should produce a separate evidence revision.

Preserve original evidence, citations and timing.

Support:

- Revision identity.
- Profile and engine revision.
- Original recording identity.
- Parent revision.
- Provenance.
- Coverage.
- Explicit promotion.
- Rollback without another provider request.

Hosted retranscription requires explicit destination, submitted tracks, potential costs and authorization.

Historical transcripts can initially be considered implicit original revisions.

Do not rewrite all historical recordings merely to add revision awareness.

## Proposed evidence publication

Map historical current evidence to an implicit original revision on read. A different engine writes a candidate, validates meeting and track bounds, coverage and reference integrity, then publishes a revision manifest. Only explicit promotion changes the current pointer. Check the expected parent under exclusive publication; an interrupted build or competing promotion leaves the previous selection usable.

Bind new citations to revision and passage IDs. Keep legacy links resolvable through their original anchors. A revision switch must not silently rewrite saved recaps, answers or annotations. Record model provenance without secrets. Qualify batch processing before exposing any live capability. No archived worker or model is assumed available.

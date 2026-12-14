# Release 5: Meeting intelligence

Distinguish who spoke from who was invited.

## Approved scope

- Anonymous speaker diarization.
- Manual speaker identification.
- Optional Google Calendar integration.
- Calendar-assisted speaker suggestions.
- Google Meet artifact references.
- External meeting evidence.
- Optional recording download.
- Call departure detection only if practical.

Anonymous diarization and calendar integration are independent and need not block one another.

## Proposed delivery

Develop anonymous interval annotations and a synthetic calendar reader independently. Add corrections and optional suggestions. Start Meet with references; gate downloads separately.

## Acceptance and rollback

Test crosstalk, bleed, wrong suggestions, overlapping occurrences, cancellation and offline mode. No event should create a note or start recording implicitly.

Disable integrations without losing local evidence. Unlink references independently of local notes. Defer departure detection unless exact call identity is reliable.

[Roadmap](../roadmap.md) | [Isolation rules](../16-testing-and-qualification.md)

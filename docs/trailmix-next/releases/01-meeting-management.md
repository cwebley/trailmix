# Release 1: Meeting management

Find a meeting without launching anything. Then prepare, record and revisit one by stable ID.

## Approved scope

- Read-only meeting catalog.
- Meeting details and availability.
- Shared coverage assessment.
- Prepared notes and agendas.
- Scheduling and rescheduling.
- Start recording against an existing meeting.
- Impromptu quick recording.
- Terminal meeting picker.
- Historical note opening.
- Saved recap preview and restoration.
- Usage estimates.
- Versioned CLI skill.

## Proposed delivery

Follow the [eight implementation slices](../implementation/README.md) in order. Split writes from previews where necessary. Keep shipped start, stop and low-level capture working.

## Acceptance and rollback

Find yesterday's synthetic meeting, restore its saved recap and inspect a partial cost estimate. Confirm an unrecorded preparation is valid and legacy absence remains unknown. Do not wait for the Mac app.

Roll back read views independently. Gate preparation writes on an explicit compatibility plan. Never drop prepared notes.

[Roadmap](../roadmap.md) | [Isolation rules](../16-testing-and-qualification.md)

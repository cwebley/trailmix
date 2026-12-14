# Speaker diarization

## Shipped baseline

The current transcript records microphone and system sources. Neither is a speaker identity. Calendar, Meet and speaker attribution are not required by the shipped workflow.

## Approved direction and proposed interfaces

Current TrailMix labels microphone and system tracks, not individual speakers.

Keep distinct:

1. Audio source.
2. Anonymous speaker attribution.
3. User-confirmed identity.

Example:

```text
System · Speaker 1
System · Speaker 2
Microphone · Unassigned
System · Alex (confirmed)
```

Anonymous diarization is already useful independently of calendar or named identities.

Associate speaker annotations with timed evidence intervals and evidence revisions.

Support:

- Multiple speakers on the system track.
- Overlapping speech.
- Uncertain assignments.
- Microphone bleed.
- Manual correction.
- Meeting-specific names.

Do not assume microphone means the user.

Do not assume calendar invitees attended or spoke.

Do not automatically identify the same speaker across meetings.

Do not create a persistent voiceprint database.

Keep original passages, timestamps and citations intact.

Recaps should distinguish confirmed personal commitments from anonymous statements.

## Google Calendar and Meet

Calendar integration is optional and not required for recording.

Start with a synthetic read-only event source.

Support:

- Upcoming and current meetings.
- Manual event selection.
- Overlapping events.
- Recurring event occurrence identity.
- Prepared notes linked to events.
- Early or late recording against a selected event.
- Offline operation.
- Cancelled and rescheduled events.
- Linking an impromptu recording later.
- Choosing no event.

Do not create permanent notes for every invitation automatically.

Do not automatically start recording because of the scheduled start.

Do not automatically modify Google Calendar when rescheduling locally.

Treat external calendar writes as a separate future capability requiring explicit authorization.

Calendar context is not automatically included in hosted assistant prompts.

### External artifacts

Investigate authorized access to:

- Google Meet recording links.
- Google-generated transcripts.
- Chat artifacts.
- Calendar events.
- Optional local artifact downloads.

Start with references rather than bulk copying.

External transcript evidence must remain independently identifiable.

### Leaving a call

TrailMix captures local audio. It cannot continue receiving the original call's audio after the user leaves unless an independent source supplies it.

However, an ongoing local recording can capture unrelated subsequent audio or another call.

Reliable call departure detection is a stretch goal.

If supported:

- Associate with the exact call.
- Distinguish participant departure from conference end.
- Handle brief reconnections.
- Prompt when uncertain.
- Use identity-targeted stop.
- Never assume scheduled end means actual departure.

Do not introduce disproportionate infrastructure, browser scraping or invasive monitoring to achieve this optional feature.

Google API capabilities and availability remain unverified.

## Proposed data boundaries

Keep annotations keyed by meeting, revision and time interval, with confidence, source and correction history. Corrections affect interpretation, not audio or passage IDs. A changed revision needs review before reusing annotations. A calendar suggestion cannot mark an identity confirmed.

Keep account-scoped occurrence references separate from local schedule edits. Present conflicts rather than overwriting either side. A linked artifact has its own origin, access and timing; never silently splice it into local evidence. Require a separate action for download. Verify API availability, organization policy, scopes, retention and revocation before real integration.

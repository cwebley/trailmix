# PR 001: Read-only meeting catalog

Status: implemented locally. See the closeout below.

## Objective

Given isolated synthetic TrailMix history, list recent meetings and inspect a selected meeting without starting a recorder, launching an editor, writing files, accessing credentials or contacting a provider.

## Proposed commands

```text
trailmix meetings list
trailmix meetings list --since 7d
trailmix meetings list --since 7d --json
trailmix meetings show ID
trailmix meetings show ID --json
```

## Proposed source scope

```text
internal/recorder/cli.go
internal/recorder/catalog.go
internal/recorder/catalog_test.go
internal/recorder/output_test.go
README.md
```

Add a narrow transcription metadata reader only if needed to share validation. Keep broader coverage calculations in PR 002.

Keep the catalog near existing private recorder types initially. Avoid a large package refactor.

## Included

- Existing association enumeration.
- Deterministic ordering.
- Local date filtering.
- Stable ID resolution.
- Metadata-only views.
- Capture and transcription health where available.
- Note and recording availability.
- Saved recap availability if safely inspectable.
- Partial history and malformed data reporting.
- Legacy compatibility.
- Prepared-meeting-aware availability model.
- Human-readable output.
- Versioned JSON.

## Excluded

- New meeting creation.
- Provider accounting aggregation.
- Full-text transcript search.
- Opening notes.
- Recap generation or restoration.
- Editor inspection.
- Automatic metadata repair.
- New database.
- New workspace backend.
- Persistent migration.
- Live recorder control changes.

## Important design question

Existing associations may have an empty recording directory because startup has not completed or failed.

Do not automatically classify all empty-directory historical associations as deliberately prepared meetings.

Define an explicit future preparation state and represent ambiguous legacy records honestly.

## Synthetic fixtures

1. Completed meeting with saved recap.
2. Failed capture with complete transcription.
3. Interrupted recording.
4. Successful transcription retry.
5. Meeting without recap.
6. Missing note.
7. Missing recording.
8. Incomplete legacy association.
9. Invalid association or ID mismatch.
10. Duplicate display titles.
11. Explicit prepared meeting fixture.
12. Historical empty-directory association with unknown preparation state.
13. Read-only directory and absent lock files.
14. Concurrent association replacement during inspection.

## Acceptance criteria

- Correctly list valid meetings.
- Isolate failed records without silently misreporting them.
- Never resolve an ambiguous ID to another meeting.
- Avoid interpreting unknown as complete or zero.
- Avoid exposing note bodies, prompts, transcripts or answers.
- Preserve schema-version-1 output conventions. Test a partial JSON list with exit 0 and a fatal JSON show with exit 1, stable stderr code and empty stdout.
- No creation or modification of lock files.
- No metadata repair.
- No capture calls.
- No navigation calls.
- No provider calls.
- Existing command behavior unchanged.
- Documentation reflects only implemented syntax.

## Why not reuse the existing handlers?

- `internal/recorder/cli.go:Run` resolves paths before dispatch. Route the new command outside the lifecycle-lock cases. `recorder.go:config` computes paths and checks socket length without loading settings or starting a helper. Avoid adding those dependencies.
- `workspace.go:readMeeting` checks filename ID against the payload. Keep that rule. `validateNote` reads the entire note and checks the daily tmux convention. Discovery should check file availability without reading Markdown. A present file is not proof of marker ownership. Revalidate on open in PR 006.
- `newNote` saves first. `serveWithRecordingWriter` adds the directory and latest pointer later, before all startup work has succeeded. Neither the pointer nor a directory proves capture.
- `client.go:lastStatus` can create the home and recorder lock. `recap_jobs.go:recapJobStatus` can persist repairs. Even `recap.go:latestRecap` takes an artifact lock and validates the note. Avoid all three. Don't call `meeting.Ensure`, writer APIs or current-state command handlers.
- `internal/transcription/retry.go:ReadWithCitationAnchors` establishes replacement precedence but loads passage content. A minimal projection must not emit the underlying objects or assume the embedded session transcription is current.

## Proposed projection and failure policy

1. Enumerate only direct association JSON entries under the selected home's `meetings/`. No latest-pointer discovery, note-tree scan or capture-only directory crawl. A missing store returns an empty list without creating it. A denied root fails, not an empty history.
2. Accept exact full IDs per `meeting.ValidID`, 32 hex characters. Reject traversal, abbreviations, titles, duplicate/conflicting identities and filename mismatches. Validate legacy structure separately from file availability. Never join against an empty directory. Refuse unsafe paths, symlinks and special files. Use bounded regular-file reads with race-safe path checks. Never trust a path from a malformed record.
3. Project association ID, local date and optional saved display title only. Sanitize terminal controls. Use saved date descending, then ID ascending for ties. Proposed `7d` means today plus six prior local calendar dates, inclusive, not 168 hours. Capture now and zone once. Test midnight and DST. Reject zero, negative and malformed windows. Flag undated rows rather than inventing dates. Revisit the date basis explicitly for scheduling in 003.
4. Keep note presence, recording relationship, saved capture outcome, transcript state and recap presence independent. Verify recording identity against matching recorder or legacy transcription metadata before attribution. Reject conflicts, report unknown for insufficient proof. Prefer frozen `session.json.capture` where available. Label older session state as a snapshot. Never claim live status or infer interruption just from an old snapshot.
5. Prefer validated replacement status over original transcription status. Corrupt replacement means invalid, not permission to claim the original is current. For mixed content files, prefer presence-only checks or narrow bounded metadata projection. Do not load passage collections, request folders or recap bodies into the model. If safe projection is unavailable, say unknown. A regular `recaps/latest.json` is a candidate, not a validated restorable recap.
6. Recheck the association after inspection and the replacement pointer around original-status reads. On change, retry once or return `state_changed`, never combine mismatched records. No snapshot guarantee across meetings.
7. For list, return valid rows and sanitized issue codes with `partial:true` on isolated faults. For show, fail on invalid, absent or conflicting association identity. A valid association with a missing note remains inspectable. As in the [CLI contract](../04-cli-contract.md), fatal errors exit 1 with a stable code on stderr and no stdout, even with `--json`. Valid partial reports exit 0. Never include raw file data, paths or error strings in diagnostics.

## Proposed output

Human list: date, ID, optional title, note and recording presence, saved capture and transcript states. Show adds provenance and reasons. Use the same item shape in `meetings[]` and `meeting`. Example show result for synthetic history:

```json
{
  "schema_version": 1,
  "meeting": {
    "id": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
    "date": "2026-10-12",
    "note": "present",
    "recording": "present",
    "capture": {"state": "failed", "source": "session.capture"},
    "transcription": {"state": "complete", "source": "recovered"},
    "recap": "candidate"
  },
  "partial": false,
  "issues": []
}
```

Use `not_recorded` only with explicit preparation evidence, `unknown` for an unbound legacy association, `missing` for a vanished expected path, `unavailable` for denied access, `invalid` for contradictory metadata and `not_applicable` for a prepared meeting's capture outcome. Exercise explicit preparation in a projection unit fixture, not a new production storage format.

## Review and rollback

Start with table tests for projection, then fixture-tree discovery, then dispatch and subprocess goldens following `TestJSONCommandsCarryTheSchemaVersion`. Use the [isolation gates](../16-testing-and-qualification.md). Put sentinel content in forbidden files. Trap opens of note bodies and credentials, writes, external commands, socket and network calls. Compare trees before and after, including an absent home. Force a replacement between reads with a barrier. Check both stdout and stderr.

Done when the fixtures and negative checks pass, existing output stays compatible and help, README and an operation example describe only the shipped metadata reads. No migration. Removing the command must leave every association usable by the previous binary.

## Local closeout

Implemented metadata-only `meetings list [--since 7d] [--json]` and `meetings show ID [--json]`. The CLI contract test runs the synthetic operation examples. Discovery checks exact association claims, rechecks the selected file, and reports saved capture and transcription separately. It checks the replacement envelope, not passage accuracy or recap ownership.

Isolated checks passed: race-enabled catalog, JSON command, note creation and selected capture health tests, meeting and cliout package tests, `go vet ./...`, `go mod verify` and `git diff --check`. The macOS subprocess test restricts network, forks, fixture writes and sensitive reads. No full suite, live integrations, private history or desktop trials. No migration or new writer. Roll back by using the previous binary. PR 002 owns coverage assessment and needs a separate start request.

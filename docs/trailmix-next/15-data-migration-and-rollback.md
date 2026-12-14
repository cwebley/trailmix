# Data migration and rollback

## Shipped baseline

`internal/meeting/identity.go` accepts legacy transcription identity and rejects conflicting IDs. The association embeds navigation fields. `internal/recorder/title.go` supports guarded rollback, not a crash-proof multi-file transaction. See `title_test.go` for collision, unrelated pointer, unknown field and recovery-copy cases.

## Approved direction

First releases should avoid migrations where possible.

Use existing meeting associations as the initial discovery source.

Do not introduce a second authoritative database without demonstrated need.

Keep existing schema-version-1 command consumers working.

Use additive, versioned private records for:

- Scheduling metadata.
- Workspace bindings.
- Evidence revisions.
- Speaker annotations.
- Calendar associations.
- Assistant usage.
- Price provenance.

Explicitly distinguish configuration rollback from binary downgrade.

Older binaries may not understand new workspace safety, evidence or scheduling state. Define downgrade behavior before introducing required new persistent formats.

Every release should be independently useful and reversible where practical.

## Proposed rollout gates

1. Read old fixtures without writing. Preserve unknown fields and unrelated pointers on any later write. Reject unknown required formats instead of guessing.
2. Before each writer ships, test mixed versions, interrupted publication and recovery. Use exclusive creation, durable intent and validated replacement where appropriate. Do not rely on an old writer preserving new safety state.
3. For reorganization preview the note, owned sidecars, association and matching pointers. Recheck ownership and collisions after editor closure. Roll back only changes still owned by the transaction. Retain recovery copies and report ambiguity if rollback is unsafe.
4. Reverting a preference changes future choices only. It must not retarget active editors or historical pins. Disable new writes before downgrade. If an older binary could bypass safety, require a compatible reader or explicit verified export and restoration plan instead. Never erase newer evidence to make downgrade work.

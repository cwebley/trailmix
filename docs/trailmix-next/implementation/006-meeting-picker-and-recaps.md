# PR 006: Historical open, picker and saved recaps

Choose yesterday's note while a newer meeting exists. Start with `workspace.go:openNote`, `recap.go:latestRecap` and `lua/trailmix/recap.lua`.

## Proposed scope

Split `open --meeting ID` and terminal `meetings pick` from `recap show ID` and `recap apply ID`. Pin the chosen ID. Preview only saved content. Apply through the matching managed editor's guarded undoable restore. No blind Markdown write, auto-save or regeneration.

## Failure and acceptance tests

Recheck marker, result identity, changed buffer, swap and editor conflicts after selection. Test cancellation, moved note, hidden unsaved text, newer active capture, absent result and one-step undo. Fail closed without a suitable editor. Assert no assistant launch.

## Rollback and contract updates

Keep existing `--latest` and `:TrailMixRecapRestore`. No migration. Document navigation, content read and local buffer change separately.

See [design](../09-workspaces-and-editors.md) and [shared completion criteria](README.md).

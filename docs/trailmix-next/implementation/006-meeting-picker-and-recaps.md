# PR 006: Historical open, picker and saved recaps

Choose yesterday's note while a newer meeting exists. Start with `workspace.go:openNote`, `recap.go:latestRecap` and `lua/trailmix/recap.lua`.

## Proposed scope

Split `open --meeting ID` and terminal `meetings pick` from `recap show ID` and `recap apply ID`. Pin the chosen ID. Preview only saved content. Apply through the matching managed editor's guarded undoable restore. No blind Markdown write, auto-save or regeneration.

## Failure and acceptance tests

Recheck marker, result identity, changed buffer, swap and editor conflicts after selection. Test cancellation, moved note, hidden unsaved text, newer active capture, absent result and one-step undo. Fail closed without a suitable editor. Assert no assistant launch.

## Rollback and contract updates

Keep existing `--latest` and `:TrailMixRecapRestore`. No migration. Document navigation, content read and local buffer change separately.

See [design](../09-workspaces-and-editors.md) and [shared completion criteria](README.md).

## Local closeout

The terminal picker returns a full ID. Explicit open uses the selected association without taking the recorder lifecycle lock. Saved preview returns Markdown, not source notes. Apply checks the managed pane, live buffer and saved bytes before one undoable edit. It never saves or generates.

Passed isolated `go test -race ./...`, three repeated race runs of the historical and picker tests, `go vet ./...`, `go mod verify` and `make test-neovim`. The CLI test uses fake capture, simulated pane selection and headless Neovim. It checks a newer active recording, hidden unsaved text, concurrent replacements, conflicts, undo and no assistant launch. With navigation held at a pane query, a second open reports busy, preparation works and both recordings stop. Prepared capture starts even though its navigation reports busy. Picker input was simulated. No live desktop, capture or provider trial. Unregistered external editors remain outside discovery.

To roll back, remove the new command routes and matching plugin entry point. No migration or changes to stored results. Keep plain open, `--latest` and `:TrailMixRecapRestore`. PR 007 is the next gate.

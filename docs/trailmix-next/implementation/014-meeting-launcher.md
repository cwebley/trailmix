# PR 014: Build keyboard selection and safe launcher activation

Proposed Release 2 slice. [Queue and shared gates](README.md#release-2) | [Milestone](../releases/02-macos-experience.md)

After 013, add an optional floating meeting picker. Select an item first and expose its actions second. This slice activates and browses. Recording and preparation actions arrive in 015.

## Contract

- Propose `trailmix launcher` as an explicit local activation request. Specify versioned same-user IPC, home binding, bounded acknowledgement and single-instance startup. Accept only a narrow activation message, never arbitrary shell text. Refuse incompatible peers, unsafe endpoints and ambiguous homes. Do not silently switch workspace or install a helper.
- A second invocation raises the existing panel. Support menu-hidden use. Activation, dismissal and loss of focus never record, stop or create notes. Distinguish an unavailable UI from an empty catalog. Do not require the app to run for ordinary CLI commands.
- Present display-only active recording status from the fresh model, upcoming preparations and browsable history. Show dates and enough identity to distinguish duplicate titles. Type to filter, navigate with arrows, Enter to inspect actions, Escape to cancel. The panel has no recording or Stop dispatch until 015. The separate 013 menu retains its own targeted Stop. Retain selection by ID, not index. Invalidate actions if the item disappears or changes.
- Offer explicit open by verified ID. Surface navigation failure without assuming capture failed. Keep focus and editor requests separate from control. Do not parse human CLI output.

## Acceptance and rollback

Use a fake activation transport and keyboard event harness. Race two activations, a slow launch, old protocol, wrong home, canceled filter, tied titles and reordered or damaged rows. Assert one panel, no hidden writes or recording and no dispatch on Escape. Simulate an active writer replacing the selected one. Assert no panel control requests, even on repeated keys. Test filtering and focus order without a live desktop.

Disable activation and the panel independently. Leave menu, terminal picker, CLI and tmux available.

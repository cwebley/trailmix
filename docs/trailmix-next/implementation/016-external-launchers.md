# PR 016: Document optional external shortcuts and qualify Release 2

Proposed Release 2 slice. [Queue and shared gates](README.md#release-2) | [Milestone](../releases/02-macos-experience.md)

After 015, define the opt-in launcher integration and run the synthetic milestone gate. No mandatory binding, installed config, service registration, backend selection or live shortcut migration.

## External launch contract

- Document absolute executable paths, argument boundaries, working directory, PATH, XDG roots, TrailMix home, selected tmux socket, visible errors and launcher-specific permission attribution. Reject mismatched contexts rather than targeting a different home. Keep secrets out of arguments and diagnostics.
- Show uninstalled examples for a generic external launcher and AeroSpace. Option+R for the panel and Option+Shift+R for quick are personal candidates only. Quick is a recording action with possible provider charges, not activation. Never map a toggle as recovery. Omit a stop shortcut unless it can carry a verified target safely.
- Test argument construction and error presentation in memory with an allowlisted synthetic environment. Cover spaces, wrong executable, missing XDG values, conflicting sockets, repeated activation and unavailable UI. No real launcher invocation. A dummy executable through a real launcher needs separate permission before any binding changes.

## Release gate and rollback

Run the full isolated development suite plus native build and headless observer tests. In one deterministic scenario block A's navigation, accept targeted stop before unblocking it, drain and persist, start B, restart the observer and deliver A's delayed stop. Verify B continues, stale replies cannot enable control and the UI reports uncertainty until refreshed. Explicitly stop B by its own identity. Repeat with an unsupported peer and assert zero unconditional stops.

Record outcomes for menu disabled, launcher disabled, both absent, private tmux display and CLI-only operation. Build the CLI in isolation. In a synthetic home compare its help and generated Markdown and JSON skill output with actual actions and operation contract tests. Assert no future operations appear. Don't inspect an installed copy. Report skips separately. Real permission prompts, launcher focus, hotkeys, audio, provider charges and deployment remain unverified without separate trials.

Withdraw examples independently. If a later approved migration fails, restore only the user's previously recorded binding under separate authorization. Keep the CLI and writer intact. No automatic push, tag or release.

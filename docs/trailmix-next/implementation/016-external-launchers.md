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

## Local closeout

Documented two uninstalled shortcut examples. The in-memory adapter test reads the README profile and checks dispatch and visible failures. The replacement test holds navigation through targeted acceptance and final persistence, then delivers the old request after observer restart. Both the replacement and legacy-peer cases kept B recording until its own targeted Stop. The legacy socket rejected versioned requests without any plain Stop.

In a fresh source copy with synthetic roots, `make test VERSION=fixture`, `go vet ./...` and `go mod verify` passed. The first run lacked a UTF-8 locale and failed the tmux editor fixture. The full rerun used `LANG=en_US.UTF-8`. Native builds and headless models passed. The picker fixture worked without a menu. Disabled activation refused the launcher command, and menu tests needed no picker. With both apps absent the isolated CLI exercised the operation examples and matched help and both skill formats to the contract. The private tmux workspace test passed its indicator checks.

Skipped the optional OpenCode configuration check because the executable was unavailable, explicit fixture replay and the subprocess-only crash helper as a standalone test. No live permission, focus, shortcut, audio, billing or deployment trials. Withdraw the examples without changing recorder state. The next external gate is a separately authorized dummy launcher trial, not a binding change or publication.

# Release 2: Everyday macOS experience

Stop the intended recording even when an editor hangs.

## Approved scope

- Reliable and identity-targeted stop.
- Remove navigation delays from recorder-control paths.
- Clickable macOS menu bar observer.
- Keyboard-driven graphical meeting launcher.
- Current and upcoming prepared meetings.
- Quick recording and explicit stop controls.
- Optional external hotkey integrations.
- Better coverage presentation.

## Proposed delivery

Follow the [Release 2 implementation queue](../implementation/README.md#release-2), PRs 009 through 016. Fix writer-side control and contention first. Test observer state using fake time and a fake socket, then launcher selection. Validate a dummy external launcher only under separate approval.

## Acceptance and rollback

Block navigation, stop successfully, restart the observer and deliver a stale stop to a replacement writer. Require visible uncertainty and no unintended capture.

Disable menu and launcher independently. Keep CLI control and tmux display available. Never downgrade targeted to untargeted stop.

[Roadmap](../roadmap.md) | [Isolation rules](../16-testing-and-qualification.md)

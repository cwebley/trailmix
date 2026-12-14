# macOS menu, launcher and shortcuts

## Shipped baseline

The optional tmux display uses a start clock, not elapsed time. macOS microphone use can belong to another app. Neither proves that TrailMix is saving both tracks. There is no native TrailMix launcher today.

## Approved direction and proposed interfaces

Build an optional native macOS observer independent of recorder lifetime.

The menu should expose:

- Current recording and elapsed capture time.
- Starting, stopping and finalizing.
- Audio health.
- Transcription health.
- Failure, stale and unknown states.
- Open notes.
- Explicit Stop.
- Recent meetings.
- Diagnostics.
- Upcoming prepared meetings.

Do not report a failed status read as stopped.

Use elapsed capture time, not time of day.

Support a floating, keyboard-driven meeting launcher:

- Type to filter.
- Arrow keys to navigate.
- Enter to select.
- Escape to dismiss.
- Fast access to new recording.
- Open prepared notes.
- Record a selected scheduled meeting.
- Prepare new meetings.
- Browse history.

Selecting a meeting should expose its actions rather than unexpectedly record it.

While recording, the same launcher displays recording controls. Avoid making Stop the initially selected action.

## Hotkeys

No required global default shortcuts.

The user prefers eventual personal bindings:

```text
Option+R          Open the consistent graphical launcher
Option+Shift+R    Start an impromptu meeting
```

A separate explicit stop shortcut is optional.

Aerospace is one external launcher, not a required dependency.

Proposed future personal bindings:

```toml
alt-r = 'exec-and-forget "$HOME/.local/bin/trailmix" launcher'
alt-shift-r = 'exec-and-forget "$HOME/.local/bin/trailmix" quick >/dev/null'
```

Do not change current shortcuts without separate authorization.

Support other external launchers through the CLI.

The macOS application may expose activation through local IPC. Starting it must not initiate recording or create duplicate observers.

## Existing indicator

The existing tmux status line integration in `internal/recorder/indicator.go` remains available independently.

No requirement to implement a custom Rex toolbar or OSC status reporter.

## Proposed observer behavior

Use a single optional menu process, for example a SwiftUI MenuBarExtra. Reconnect on restart, read a fresh snapshot and reject late replies from prior instances. Show a stale clock as stale, not a ticking estimate. Disable blind control when identity is unknown. Keep last failure distinct from an active capture. Leave titles, paths and transcript text out of the persistent menu bar label. Menu hiding and crowding make keyboard access important.

Test permission attribution, PATH, XDG, storage root, selected tmux socket and visible error delivery separately before any launcher change. Start with a dummy executable under separate approval. A launcher migration, menu activation and backend selection are independent choices. The candidates above do not replace today's binding.

# Workspace and editor architecture

## Shipped baseline

`internal/navigation/navigation.go` couples terminal selection, Neovim control and focus. `terminal.focus=auto` may use macOS app activation if exact AeroSpace targeting fails. That existing focus policy does not authorize switching workspace backends.

## Approved direction and proposed interfaces

Support:

```text
System        Default Markdown application or TextEdit
tmux          Ghostty, iTerm or Terminal.app with Neovim
Rex           Native Rex with Neovim
Capture-only  No workspace
```

Rex is native and independent of tmux.

Do not implement a Rex-hosted tmux bridge as a roadmap dependency.

Do not implement a fake tmux compatibility executable.

## Basic system editor

Use standard macOS document opening behavior.

Support meeting preparation, capture, saved notes, transcript exports, saved recaps and meeting management without requiring Neovim.

Do not promise:

- Unsaved buffer inspection.
- Verified editor reuse.
- Inline timestamp integration.
- Live transcript splits.
- Automatic recap insertion.

For unmanaged editors, default to conservative file-mutation behavior. In particular, avoid automatically renaming a note that may be open externally.

Display title should be independent of successful file rename.

## Shared workspace interface

Prefer a narrow boundary covering:

- Preflight.
- Ensure or locate editor.
- Select verified backend target.
- Inspect managed editors for safety.
- Reversible target metadata updates.

Keep common Neovim RPC, readiness, process identity, marker checks, buffer restoration, editor registration and swap protection shared.

## Editor reuse and safety

The user agrees with:

- Remember an active editor while it exists.
- Reuse it when possible.
- Never silently create a conflicting second managed editor.
- Once verified closed, use the current workspace preference when reopening.
- Refuse dangerous operations when state is uncertain.

Do not permanently bind a meeting to the workspace where it was created.

Use durable creation intent and reconciliation to prevent duplicate editors after launch timeouts.

Treat backend IDs and socket names as hints until validated.

## Rex

Assume:

- Rex server and Mac GUI are separate.
- A phone can be connected concurrently.
- Session selection requires an explicit client and window ID.

Requirements:

- Verify the existing workspace and editor target.
- Select the specific Mac client.
- Never choose the phone based on most recent activity.
- Do not infer Mac GUI process identity from server ancestry.
- Separate Rex selection from exact macOS focus.
- Fail visibly on ambiguous ownership.
- Preserve recording through navigation failure.
- Support safe title changes and editor reuse.

Personal Rex tab titles may include meeting titles, including when visible in shared views.

The current reported Rex window-label capability should be verified later.

Keep session names stable where possible.

Rex recording tabs can display:

```text
REC 12:34 · Engineering planning
```

Clear or restore the label only after verifying the recording and target.

Tab labels are not authoritative recording state.

## Proposed ownership protocol

Persist a launch intent before spawning. Under per-meeting coordination, reconcile any earlier intent, validate the backend target, socket, process, marker and path, then reuse, refuse or create. After timeout, reconcile before another launch. Treat recycled IDs, hidden buffers, unresolved swap and unreachable registered editors as unsafe for mutation. Inspect sidecars too. Do not save or discard unsaved text. Separate target selection success from focus failure.

Extract tmux first. Preserve invoking-client preference, daily session, clock window, pinned server socket and terminal attach behavior. Keep the tmux indicator independent. For Rex, use a fake server and distinct Mac and phone clients before any real trial. Treat window labeling and exact focus APIs as unverified. Keep session names stable for Sesh. Don't change notification settings or simulate activity. No OSC reporter or toolbar widget is required. Personal title visibility does not grant permission on a managed Mac.

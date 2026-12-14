# Setup and configuration

## Shipped baseline

`internal/settings/settings.go` stores XDG settings separately from credentials. The existing workspace expects tmux and Neovim. Capture-only needs neither. `internal/recorder/doctor.go` checks the current configuration without a provider request.

## Approved direction and proposed interfaces

Introduce explicit interactive `trailmix setup`.

First interactive invocation with no configuration may offer setup.

Existing valid settings or user-supplied dotfile configuration bypass it.

Noninteractive commands, agents, hotkeys, stop, status and low-level capture must never block waiting for setup prompts.

Proposed workspace selection:

```text
How would you like to take meeting notes?

1. Default macOS application
2. TextEdit
3. Neovim with tmux
4. Neovim with Rex
5. Configure later
```

For tmux:

```text
Which terminal should open meeting notes?

1. Terminal.app
2. Ghostty
3. iTerm
4. Other
```

Additional choices may include notes location, recording indicator, transcription and assistant selection.

Setup should preview the result before saving.

Keep configuration separate from credentials.

Consider rerunnable section-specific setup:

```text
trailmix setup workspace
trailmix setup transcription
trailmix setup assistant
trailmix setup indicators
```

Existing installations should retain current behavior. A fresh installation should be able to use the system editor without installing a multiplexer.

Define an explicit migration rule before changing defaults.

## Proposed setup transaction

Read and validate existing settings first. Do not overwrite broken or unknown configuration with defaults. Preview changed fields and missing tools, preserve unrelated keys and allow cancellation without writing. Save only after confirmation. Never copy credentials into the preview. Keep terminal commands as argv arrays with validated substitutions, not shell fragments.

Doctor should check only the selected workspace's requirements, distinguish absent optional capabilities from blockers and never open an editor or test a provider to prove access. Selecting an unavailable backend should explain how to configure it or explicitly switch. Defer the fresh-install default until migration and downgrade tests exist.

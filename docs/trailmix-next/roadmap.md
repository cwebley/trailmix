# TrailMix Next roadmap

PR 000 records the agreed design and workflow. Start only the slice the user requests. Each release should be useful without the next one.

## [Release 1: Meeting management](releases/01-meeting-management.md)

Find a meeting without launching anything. Then prepare, record and revisit one by stable ID. Follow the [eight implementation slices](implementation/README.md) in order. Split writes from previews where necessary. Keep shipped start, stop and low-level capture working.

## [Release 2: Everyday macOS experience](releases/02-macos-experience.md)

Stop the intended recording even when an editor hangs. Fix writer-side control and contention first. Test observer state using fake time and a fake socket, then launcher selection. Validate a dummy external launcher only under separate approval.

## [Release 3: Setup and workspaces](releases/03-setup-and-workspaces.md)

Take notes with a basic editor or reuse a verified Neovim target. Extract tmux under regression tests. Add setup, system opening, presets and backend-aware doctor. Share editor ownership checks before native Rex. Simulate clients before any approved focus trials.

## [Release 4: Models and local processing](releases/04-models-and-local-processing.md)

Choose where audio or text goes and keep historical evidence usable. Separate execution from profiles. Extract OpenCode and generic runner behavior. Qualify candidates independently. Build evidence revisions before model changes, then qualify offline batch on synthetic audio.

## [Release 5: Meeting intelligence](releases/05-meeting-intelligence.md)

Distinguish who spoke from who was invited. Develop anonymous interval annotations and a synthetic calendar reader independently. Add corrections and optional suggestions. Start Meet with references; gate downloads separately.

Native Rex belongs in Release 3. It does not depend on local Whisper or Google access. The terminal picker precedes the graphical launcher. Baseline stop safety applies throughout, even though the broader control redesign belongs in Release 2.

Start with the [Release 1 queue](implementation/README.md). Follow the [handoff](HANDOFF.md) to record results in each slice spec. Update this roadmap when the plan changes. Track shipped syntax in the repository README, not in future examples.

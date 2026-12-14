# Release 4: Models and local processing

Choose where audio or text goes and keep historical evidence usable.

## Approved scope

- Compiled model profile registry.
- Separate assistant and transcription capabilities.
- Independent recap and question profiles.
- OpenCode adapter isolation.
- Pi, Claude Code, Codex and agy qualification.
- Generic command compatibility.
- Optional direct OpenRouter.
- Assistant usage accounting.
- Versioned evidence.
- Local Whisper qualification and offline transcription.

## Proposed delivery

Separate execution from profiles. Extract OpenCode and generic runner behavior. Qualify candidates independently. Build evidence revisions before model changes, then qualify offline batch on synthetic audio.

## Acceptance and rollback

Demonstrate quota failure without rerouting, cancellation without publication, pinned replay and reversible promotion. Publish measurements before making local performance claims.

Disable unqualified profiles. Roll back the selected revision locally. Do not change historical intent or send another request.

[Roadmap](../roadmap.md) | [Isolation rules](../16-testing-and-qualification.md)

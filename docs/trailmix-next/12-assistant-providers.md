# Assistant providers

## Shipped baseline

`internal/assistant/runner.go` supports OpenCode JSON and a generic command. `runner_test.go` checks fresh agent names, tool restrictions and error redaction. `internal/recorder/recap_jobs.go` allows two automatic attempts per job. That limit does not prove two billable requests.

## Approved direction and proposed interfaces

Preserve generic `assistant.command` and Markdown stdin/stdout support.

Isolate existing OpenCode behavior into an adapter.

Candidates for qualification:

- OpenCode.
- Pi.
- Claude Code.
- Codex.
- agy.
- Generic command.
- Optional direct OpenRouter.

Do not promise subscription eligibility, supported automation, disabled tools, privacy or zero marginal cost until verified.

Independently validate:

- Supported authentication.
- Subscription terms.
- Quotas and overages.
- Unintended API billing.
- Headless operation.
- Tool restrictions.
- Project context access.
- Extensions, hooks and integrations.
- Session history and retention.
- Cancellation.
- Structured output.
- Effective provider and model identity.
- Usage telemetry.

The user explicitly rejects automatic fallback to direct OpenRouter.

A quota or authentication failure must not redirect an existing request to another potentially billable service.

Separate recap and question profiles.

Preserve shared prompt construction, evidence selection, timeout handling, response validation, citation checks and result publication outside adapters.

For paid or uncertain requests, make retry policy explicit.

## Proposed adapter boundary

The shared runner accepts a bounded prompt and profile, then returns Markdown, effective identity, usage if available and a classified outcome. Keep argv separate from prompt stdin. Preserve private working directories, process-group cancellation, the 2 MiB input guard, 4 MiB per output stream and configurable timeout. Never publish on malformed citations. Keep diagnostics private. Use fake processes for hangs, child escape attempts, quota errors and invalid output.

For Pi, evaluate supported sign-in without copying tokens. Require evidence that tools, extensions, project instructions and saved sessions can be disabled before entrusting meeting text. Apply the same review to each candidate. For direct OpenRouter require its own credential, chosen model, routing and data policy. Compare repeated question and recap costs separately. An uncertain send counts toward the retry decision, not as a free retry. No candidate beyond shipped modes is qualified by this plan.

# GLM 5.3 Flash (z-ai/glm-5.3-flash) — Dashboard Build Findings

**Status:** root-caused; fixes #1 (reasoning setting) and #2 (reasoning-starvation guard) implemented in YourQL Local. See [Implementation](#implementation).

**Source:** `~/.yourql/yourql.db`, table `diagnostic_log` (detailed logging on).
**Session observed:** 2026-12-12, 17:43–18:02 UTC. Task: build a "Customer Insights" dashboard from the ClassicModels MySQL sample DB (customers/employees/offices/orders/payments/products).
**Request params sent by YourQL:** `max_tokens=20000`, `temperature=0.1`, `stream=true`, 11 tools defined, system prompt = RBS/1 dashboard-builder rules.

## Headline problem: reasoning tokens eat the entire output budget

For **11 consecutive rounds (17:44–17:58, ~14 minutes)**, every GLM response ended with `finish_reason="length"` at exactly `completion_tokens=20000` — and produced **zero content characters and zero tool calls**. The entire 20k-token completion was consumed by hidden reasoning tokens (`delta.reasoning` / `reasoning_details`), so the model never got to emit a tool call or visible text.

Evidence per dead round (all identical pattern):
- `finish_reason: "length"`, `completion_tokens: 20000` (11/11 rounds)
- content_chars = 0, no `tool_calls` in any delta
- reasoning chars ran 40k–73k per response (e.g. round 1: 72,945 reasoning chars, all planning/restructuring prose like *"Let me plan this dashboard… Then KPIs use…"*)
- wall time per dead round: 50–165 s; total ~855 s across the 11 rounds

The engine correctly detected this (`WAIT: no tool calls; finish_reason=length` in assistant rows) and retried, but GLM hit the same wall every time. Prompt tokens grew only slowly (7016→8072), so this is **not** context bloat — it's the model spending all output on reasoning.

## What finally worked (17:58–17:59)

After 11 dead rounds, GLM suddenly produced real tool calls for ~90 seconds:
- 17:58:11 `query_database` ×3 (finish=tool_calls, 17,814 completion tokens)
- 17:58:15–17:58:19 `write_query` ×6 across 3 rounds (fast: 0.5k–1.3k tokens each)
- 17:58:46 `write_html` — **rejected by validator**: JS syntax error at HTML line 578 col 33 ("unexpected EOF or newline in regular expression"), i.e. the model emitted truncated/broken JavaScript, consistent with hitting the length cap mid-document despite the system prompt's chunking instructions
- 17:59:40 round hit `finish_reason="length"` again at 20k tokens; content contained **raw tool-call markup as text** (`<arg_key>append</arg_key><arg_value>…`) instead of a structured tool call — the model was emitting the tool invocation as literal content while also burning budget on reasoning
- 17:59:51 stream canceled (`SSE stream error: context canceled`, round 18)

## Two cancellations, then model switch

- 17:59:51 cancel (CoreWeave provider), 10 s after request start
- 18:02:04 cancel (Wafer provider), 62 s after request start; that response had streamed 41k reasoning chars of SQL planning before dying with **no finish_reason**
- After 18:02 the session switched to `deepseek/deepseek-v4.1-flash`, which completed builds successfully earlier the same day (build_result rows at 02:0x with validation_errors=0)

## Root cause (refined)

The original write-up called this "a model-level issue (reasoning not counted separately from max_tokens)". That is the *mechanism*, but the **root cause is on the client side**:

- `pkg/services/llm_openai.go` `openAIChatRequest` sent only `model`, `messages`, `max_tokens`, `temperature`, `tools`. It sent **no `reasoning` object and no `max_completion_tokens`**.
- OpenRouter counts hidden reasoning inside `completion_tokens`, so with no separate thinking budget the model is free to spend the entire `max_tokens` on thinking.
- Because YourQL sent no reasoning directive, *every* provider fell back to its own default reasoning behavior — which is why all 9 providers (CoreWeave, DigitalOcean, Doubleword, Makora, Modal, Particle AI, Relace, Together, Wafer) behaved identically. That is expected **given our request**, not proof the model is unusable.
- The 14-minute stall is a second, independent defect: the builder detected `finish_reason=length` with no tool call but only retried the identical request; it never adapted or gave up.

The truncated `write_html` and the collapsed raw tool markup are **downstream symptoms** of the same budget exhaustion, not separate bugs.

## Provider variability

OpenRouter routed GLM across 9 different providers during the session. The uniform reasoning-only behavior is explained by the client never setting a reasoning budget, so each backend applied its own default.

## Implementation

### #1 — Reasoning setting (request payload)

Added a per-provider **Reasoning Effort** setting and wired it into the OpenAI-compatible request.

- **Setting + persistence**
  - `pkg/models/llm_provider.go`: `ReasoningEffort *string`; DB column `llm_providers.reasoning_effort` (`pkg/models/database.go`).
  - `pkg/services/llm_provider.go`: read/write through `CreateLLMProvider`, `UpdateLLMProvider`, `GetLLMProviderByID`, `ListLLMProvidersByWorkspace`, `GetDefaultLLMProvider`.
  - `app.go`: `LLMProviderSetting.ReasoningEffort`, exposed via `CreateLLMProvider`/`UpdateLLMProvider` (value normalized to `none|minimal|low|medium|high`, empty = auto).
- **Request shape** (`pkg/services/llm_openai.go`)
  - New `openAIReasoning` object and `applyReasoning` helper.
  - **OpenRouter** (`base URL contains "openrouter"`): sends `reasoning: {effort: …}` (or `reasoning: {enabled: false}` for `none`).
  - **Other OpenAI-compatible endpoints**: sends top-level `reasoning_effort: …`.
  - **Auto (default)**: sends nothing — non-reasoning models and strict providers are unaffected.
  - All three request paths (`ChatCompletionWithPayload`, `ChatCompletionWithTools`, streaming) call `applyReasoning`.
  - The streaming parser now also accumulates `delta.reasoning` (OpenRouter/GLM/DeepSeek) in addition to `delta.reasoning_content` (OpenAI/o-series), so reasoning is visible and logged.
- **UI** (`frontend/src/components/settings/tabs/ModelsTab.svelte`): a "Reasoning Effort" select (Auto / None / Minimal / Low / Medium / High) for OpenAI-compatible providers, plus a hint; the configured value is shown on the provider card. Wails bindings already carried the 7th argument and `models.ts` the field.

Recommended value for agentic tool-use builds (GLM, DeepSeek R1-style, o-series): **Low** or **None**. Raising `Max Tokens` alone is not a fix — a heavy reasoner can consume any ceiling.

### #2 — Reasoning-starvation guard (adaptive retry, then fail fast)

`pkg/services/vizpage_builder.go`:
- `isReasoningStarved(msg)` classifies a round as starved when `finish_reason=length`, no content, and no tool calls.
- On the **first** starved round the builder rebuilds its client with reasoning forced **off** (`builderClient(provider, "none")`, which never mutates the stored provider) and emits a "retrying with reasoning disabled" phase.
- On a **second consecutive** starved round it aborts with an actionable error instead of burning the remaining rounds:
  > model "…" is spending its entire output budget on hidden reasoning and produced no tool call across N consecutive rounds. Lower its Reasoning effort in Settings → Model Configurations, raise Max Tokens, or choose a different model
- Non-starved rounds reset the counter, so a legitimate stop is unaffected.
- The starved round's nudge now tells the model to stop deliberating and call the next tool directly.

### Deliberately rejected

Parsing the raw `<arg_key>/<arg_value>` tool markup back into a tool call. That markup means a provider failed to translate (or the model, mid-truncation, fell back to emitting the call as text). Salvaging it is fragile and can desync the conversation; the raw text is more useful as a **signal** that the model/provider is not producing structured tool calls.

### Tests

`pkg/services/llm_reasoning_test.go`:
- `TestApplyReasoning` — OpenRouter object vs standard `reasoning_effort` vs auto-sends-nothing (incl. JSON shape `{"reasoning":{"enabled":false}}`).
- `TestIsReasoningStarved` — classifier table.
- `TestBuilderClientReasoningOverride` — override applied without mutating the provider.

### Scope / follow-ups

- The chat agent loop (`pkg/engine/loop.go`) benefits from #1 automatically (it uses the same client), but #2 was implemented only in the dashboard builder, which is where this finding occurred. Extending the same guard to the chat loop is possible if it recurs there.
- Worth an A/B of GLM vs `deepseek/deepseek-v4.1-flash` with the reasoning setting in place before writing GLM off.

## Follow-up: stalled streams (`context deadline exceeded`)

A later build (a Qwen model, 2026-12-12) surfaced a related but distinct
failure: the model narrated one line and then the stream went silent; the round
sat `Waiting for model — 300s` and died with `SSE stream error: context deadline
exceeded (Client.Timeout or context cancellation while reading body)`. The root
cause was **not** reasoning-starvation (#2 only fires on a *completed* round) but
our own transport: the streaming clients used `http.Client.Timeout = 300s`, an
**absolute** deadline that force-closes any stream running longer than 5 minutes
(a `Timeout` on an SSE body is the wrong tool). Fixed by moving streaming onto a
dedicated `streamClient` with **no total timeout** plus an idle watchdog
(`ErrStreamStalled`, default 180 s, `YOURQL_SSE_IDLE_SECONDS` override), and by
having `BuildVizPage` retry a stalled round (disabling reasoning copy-on-write on
the first stall) instead of aborting the build. See `RISK_ANALYSIS_LOG.md`
(2026-12-12, streaming) and `AGENT_READ_FIRST.md` §3.10.

## Raw numbers

| Metric | Value |
|---|---|
| GLM LLM calls logged | 19 requests / 19 responses (17:43–18:02) |
| Dead rounds (finish=length, 0 content, 0 tool calls) | 11 of first 12 |
| completion_tokens on dead rounds | 20000 each (11×) = 220k tokens wasted |
| Wall time on dead rounds | ~855 s total (50–165 s each) |
| Providers seen | 9 (see above) |
| Successful GLM tool-call rounds | 5 (17:58:11–17:59:40), then canceled twice |
| Post-GLM session model | deepseek/deepseek-v4.1-flash |

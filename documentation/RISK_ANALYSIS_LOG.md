# Risk/Reward Analysis Log

> Companion to `AGENT_READ_FIRST.md`. Agents should document every
> non-trivial risk/reward decision here, most recent entry first, so the
> project accumulates a real history of trade-off decisions.

This log uses the template defined in `AGENT_READ_FIRST.md` §4.4.

---

<!-- Add new entries above this line -->

## 2026-12-24 — Databricks SQL Warehouse data source (new driver)

- **Change:** Added a `databricks` data source type — `pkg/services/db_databricks.go`
  (registered via `init()`), backed by the pure-Go `github.com/databricks/databricks-sql-go`
  driver. Auth is a personal access token (PAT). `BuildDSN` composes
  `https://token:<pat>@<host>:<port><http_path>?catalog=&schema=`; `GetSchema`
  introspects with `SHOW TABLES` + `DESCRIBE TABLE` only. Also added the
  frontend fields (Host/Port/Token/HTTP Path/Catalog/Schema), the HDVB
  driver/dialect mappings (`driverForDataSource` → `databricks`,
  `DialectForDataSource` → `ansi`), an agentic-loop dialect hint, and a
  Databricks-specific datasource descriptor (single `secret` token prompt).
- **Fundamental goal impact:** **Serves it.** Users on Databricks can now ask
  questions of their warehouse from YourQL; previously the type was absent.
- **Risk category(ies):** Data safety (credentials), answer accuracy
  (introspection), regression (driver surface), UX.
- **Failure mode(s):**
  1. **Write reaches the warehouse.** Not possible — every query still flows
     through the single choke point (`executeSQLWithMode` →
     `engine.ValidateReadOnlySQL`); introspection issues only `SHOW`/`DESCRIBE`.
     The driver adds no new execution path.
  2. **Credential leak.** The PAT lives in the existing `Password` field
     (`json:"-"`, never sent to the frontend); the DSN is built per call and not
     logged (the log line names host/http_path/catalog/schema only). The
     datasource descriptor emits a `secret` prompt with no default and never the
     token value.
  3. **Incorrect schema → wrong queries.** `GetSchema` falls back to
     `current_catalog()`/`current_schema()` and uses only stable statements;
     `DESCRIBE` failures skip the table rather than failing the connection.
  4. **Build/cross-compile regression.** The kernel backend is gated behind
     `cgo && databricks_kernel`; the default build uses the pure-Go stub, so the
     desktop build stays cgo-free apart from existing drivers.
- **Reward:** A new first-class warehouse connection, reusing the established
  `DBDriver`/registry/`Extra`-JSON pattern (no schema migration).
- **Mitigations / tests:** `pkg/services/db_databricks_test.go` (DSN composition,
  HTTP-path normalization, validation errors, metadata, dialect/driver mapping,
  token-only descriptor incl. redaction). Full `go build`/`go vet`/`go test`
  green; frontend `svelte-check` 0 errors and `vite build` ok.
- **Decision:** Proceed. Purely additive, read-only, isolated and testable; the
  driver ships labelled "WIP" until validated against a live workspace.

## 2026-12-17 — Dashboard duplication (preserve one, branch another)

- **Change:** Added `DuplicateVizPage(id)` (`pkg/services/vizpages.go`), exposed
  as the `DuplicateVizPage` binding and surfaced as a **Duplicate** action in the
  dashboard **settings** dialog — the same placement as Duplicate for a
  discussion (no list-row or toolbar button). The copy carries name
  (`<name> (copy)`, de-duplicated), description, prompt, artifacts, data source,
  model, refresh mode, tags, and rebuilt parameters. The most recent successful
  run is cloned (payload included) so the copy renders immediately, but only when
  its `bundle_hash` still matches the page. The copy is always active,
  unpinned, version 1, and starts with a fresh chat thread. Duplicating from the
  UI opens the copy.
- **Fundamental goal impact:** **Serves it.** Dashboards are the artifact users
  invest in; branching one to try a different angle previously meant rebuilding
  it by hand, which is the opposite of "describe it and it appears".
- **Risk category(ies):** Data integrity, storage growth, UX.
- **Failure mode(s):**
  1. **Copy drifts from the original unexpectedly.** It cannot — the copy is an
     independent row; the source is never written to, and `version` resets to 1.
  2. **Stale payload cloned.** Guarded twice: the clone requires
     `status='success'`, `result_json IS NOT NULL`, and `bundle_hash` equal to
     the page's; the document assembler independently refuses a
     hash-mismatched payload. With no matching run, the copy simply starts
     unrun.
  3. **Storage growth** — the run payload is copied rather than referenced. A
     deliberate trade for an instant-render copy; a duplicate can be deleted, and
     dashboards are not duplicated in bulk.
  4. **Name collisions.** `uniqueCopyName` strips a prior ` (copy N)` suffix and
     probes for a free name, so a copy of a copy is named after the root and
     never `X (copy) (copy)`.
  5. **Chat thread ambiguity.** The authoring conversation is intentionally not
     copied — it belongs to the original; the copy gets its own thread.
- **Reward:** One click to protect a working dashboard and iterate on a variant.
- **Mitigations:** `TestVizPageDuplicatePreservesAndSeparates` (artifacts, tags,
  parameters, prompt, version/pinned/status, cloned run renders, source
  untouched) and `TestVizPageDuplicateNamesAreUnique`. `gofmt`/`go vet`/
  `go build`/`go test ./...` and the frontend `vite build`, `svelte-check` (0
  errors), `contrast`, `smoke` all pass.
- **Decision:** Proceed.

## 2026-12-17 — Tool messages always carry a string content (fix 400 on strict providers)

- **Change:** A tool that returns no text (`render_chart` in particular) recorded
  a transcript action with an empty `ResultPreview`. On replay, that produced a
  `tool`-role message with no `content` (the field is `omitempty`), and some
  OpenAI-compatible providers reject the whole request with
  `text content parts must carry a string "text" (got undefined)`. Added
  `engine.ToolResultText`, which substitutes `(no output)` for empty tool
  results, and applied it at every tool-message construction site
  (`engine.BuildToolMessages`, `services.buildToolMessages`,
  `vizpage_builder`) plus a guard in the OpenAI wire encoders
  (`toOpenAIWireMessages`, `toOpenAIMessages`).
- **Fundamental goal impact:** **Serves it.** An opaque 400 from a downstream
  provider with no actionable message is exactly the failure the user cannot
  diagnose; the local-model path never saw it because it was lenient.
- **Risk category(ies):** Correctness, compatibility, regression.
- **Failure mode(s):**
  1. **Placeholder leaks into the visible conversation.** It cannot — the
     placeholder only exists in the *request* built for the model, never in a
     stored message or the rendered answer.
  2. **The model misreads `(no output)` as an error.** Mildly possible; it is
     inert text in a tool result for a tool that genuinely produced none.
  3. **Wire-encoder guard silently rewrites content.** Intentional, and limited
     to `role == "tool"` with empty content — the only shape that 400s.
- **Reward:** Continuations that included a chart render no longer abort with an
  unexplained 400.
- **Mitigations:** `TestToolResultTextFillsEmpty`,
  `TestBuildToolMessagesNeverAllowsEmptyToolContent`,
  `TestOpenAIWireToolMessageAlwaysHasContent`,
  `TestToOpenAIMessagesToolContentNonEmpty`. Reproduced live: the exact
  diagnostic payload replayed against OpenRouter returns 400 with the reported
  message, and 200 once the tool content is present.
- **Decision:** Proceed.

## 2026-12-16 — Archive data sources and model configurations (declutter without deleting)

- **Change:** Added an **Archive** action to Data Sources and Model
  Configurations. A new additive column `archived INTEGER DEFAULT 0` on
  `data_sources` and `llm_providers` (`ensureColumn`, plus the `CREATE TABLE`
  bodies for fresh installs) backs `SetDataSourceArchived` /
  `SetLLMProviderArchived`, exposed as the `ArchiveDataSource` /
  `ArchiveLLMProvider` bindings and surfaced in the `DataSourceSetting` /
  `LLMProviderSetting` DTOs. Each Settings tab gained a **Show archived** toggle
  (mirroring the Dashboards and Discussions list headers); archived rows render
  dimmed with an `Archived` badge and an **Unarchive** button. Archived entries
  are hidden from the surfaces that *choose* one — the New Discussion modal and
  the Settings → General defaults pickers — while the dialogs that edit an
  existing discussion or dashboard keep showing the current selection with an
  `(archived)` suffix so a `<select>` can never silently blank out. Archiving the
  current default is refused, and an archived entry cannot be made the default
  (both mirror the existing delete guards), so a default is never hidden.

- **Fundamental goal impact:** **Serves it.** Data sources are about to multiply
  (demo datasets), and a long list of never-used connections makes the real ones
  hard to find. Archive keeps the list to what the user is actually working with
  while preserving the things that reference the rest.

- **Risk category(ies):** UX/Comfort, data integrity, regression.

- **Failure mode(s):**
  1. **"Where did my connection go?"** — the biggest risk of any hide feature.
     Mitigated by the always-visible **Show archived** toggle (one click away in
     the same header), the dimmed row with an `Archived` badge, and the fact
     that nothing is destroyed.
  2. **Archived still resolves** — a bundle/dashboard or old discussion can keep
     using an archived connection. This is deliberate (archiving must never
     break a published dashboard) and is why the RBS connection catalog, which
     filters on `is_active`, was **left untouched**.
  3. **Two similar booleans** now coexist (`is_active` and `archived`).
     `is_active` is machine-facing (the RBS catalog reads it) and still always 1;
     `archived` is purely UI-organizing. Documented at the `ensureColumn` site
     and here so the two are not conflated later.
  4. **Default-guard changes touch existing code paths.** `SetDefaultDataSource`
     and `SetDefaultLLMProvider` previously used an `EXISTS` probe; they now
     `SELECT archived` and refuse archived rows, so the "not found" branch moved
     to an `sql.ErrNoRows` check. Covered by tests.
  5. **Migration** is additive (`INTEGER DEFAULT 0`), so every existing row stays
     visible and nothing is hidden by upgrade.

- **Reward:** Users can keep dozens of demo connections and models configured
  and still see a working list, with one click to reveal and restore any of them.

- **Mitigations:** `TestArchiveDataSourceLifecycle` and
  `TestArchiveLLMProviderLifecycle` (archive → still resolvable → still listed
  with the flag → cannot be default → unarchive → default → cannot be archived).
  `gofmt`/`go vet`/`go build`/`go test ./...` and the frontend `vite build`,
  `svelte-check` (0 errors), `contrast` and `smoke` are all green.

- **Decision:** Proceed. Additive schema, reversible user action, and no change
  to how data sources resolve for running conversations or dashboards.

## 2026-12-16 — Reasoning starvation: stop showing the model's thinking as the answer, and stop truncating the prompt's own instructions

- **Change:** Three linked fixes for the "incomplete response" reports on the
  `NFL Week 14` conversation (messages 588/591/594, which began
  `[13044 chunks, 2540477 bytes] …`):
  1. **No reasoning-as-answer.** The OpenAI/Anthropic/Ollama streaming clients
     no longer copy `rawText` (which accumulates hidden *reasoning* deltas) into
     `msg.Content` when the model produced no content and no tool call. The
     fallback was added for "partial/broken tool-call JSON" but in practice it
     rendered a reasoning model's private thinking as the reply, truncated to
     2 000 chars behind a debug counter — and it filled `Content`, which hid the
     round from the empty-response and starvation paths. `rawText` is still
     returned as the raw-output payload for tech details.
  2. **Starvation guard in the discussion loop.** `engine.IsReasoningStarved`
     (finish_reason=`length`, no content, no tool calls) now drives a one-shot
     retry through a new `LoopConfig.RetryWithoutReasoning` hook; the provider
     is copied (never mutated) with reasoning disabled. A second consecutive
     starved round — or no retry client — stops with the new
     `response.reasoning_starved` message naming the fix (Reasoning effort /
     Max Tokens / different model). The counter resets on any productive round.
     The dashboard builder's own guard had been silently defeated by (1); it
     now works again.
  3. **Budget the schema, not the prompt tail.** `buildToolSystemPrompt` no
     longer truncates the assembled prompt at 16 000 chars. The column-level
     schema is the large, variable part, so when inlining it would overflow the
     budget the prompt is rebuilt with the table list plus the
     `list_tables`/`describe_table` tools (`schemaShouldUseTools` is the shared
     decision, so prompt and tools never disagree). Only if the *prose* still
     overflows is the prompt truncated, with an honest note. The old note
     ("schema truncated due to context limits. The user's question follows
     below.") was both wrong and actively harmful — the model reasoned about it
     in message 591.

- **Fundamental goal impact:** **Serves it.** Correct, complete answers on the
  first try, and failures that explain themselves instead of showing garbage.

- **Risk category(ies):** Correctness, UX/Comfort, regression.

- **Failure mode(s):**
  1. **Empty `Content` reaches other callers.** Only the discussion loop, the
     dashboard builder and the summarizer consume these clients. The loop has
     the empty-response paths; the builder's `isReasoningStarved` *requires*
     empty content and had been broken by the old fallback; `summarize` now
     returns `""` (no summary) instead of dumping thinking. All improve.
  2. **`reasoning_effort: "none"` sample.** The retry sends
     `reasoning:{enabled:false}` to OpenRouter and `reasoning_effort:"none"`
     elsewhere — the same shape the builder has used in production since
     0.4.8.
  3. **A truncating (non-reasoning) model** also matches the signature; the
     message therefore names Max Tokens as well as Reasoning effort.
  4. **Schema tools need rounds.** On a size-triggered fallback the model must
     call `list_tables`/`describe_table`; those are not charged to the
     exploration budget (only `query_database` is) but they do consume rounds.
  5. **Old conversations keep their junk messages** (markup is baked at
     creation time) — accepted; only new answers change.

- **Reward:** The `NFL Week 14` prompt (21 893 chars inlined, schema cut
  mid-table with 5 of 7 sheets missing) becomes a 4 287-char prompt that keeps
  the instructions, safety rules and chart guidance and hands the model
  `list_tables`/`describe_table` for the parts it needs.

- **Mitigations:** `engine.IsReasoningStarved` + three new loop tests
  (retry-then-recover, fail-after-two, fail-fast with no retry client);
  `pkg/services/prompt_budget_test.go` (large schema → tools, small schema →
  inline, oversized prose → honest truncation); the pre-existing
  `TestIsReasoningStarved` and builder tests still pass; empty rounds now log
  (`… returned no content and no tool calls (finish_reason=…, N chunks, M
  bytes streamed)`). `gofmt`/`go vet`/`go build`/`go test ./...` and the
  frontend `vite build`, `svelte-check`, `contrast` and `smoke` all green.

- **Decision:** Proceed. The starvation hook is opt-in per call site, the
  provider copy rule is preserved, and the schema-tools fallback is the same
  mechanism that already existed for data sources with ≥ 10 tables.

## 2026-12-13 — Results layout revised: the table is shown, only the chrome collapses

- **Change:** Reversal of the earlier "collapse everything" pass. The first pass
  put the raw table, the SQL/CSV toolbar and the intermediate steps all behind a
  single "View details (N rows)" expander — which hid the *data* the user asked
  for. `AssistantResponse.ToHTML()` now renders the results **table visible**
  directly beneath the response (summary or prose), and collapses only the
  *chrome*: the `results-toolbar` (row count, SQL toggle + popover, ↓ CSV) and
  any intermediate exploration steps — plus the chart summary, which per
  `SUMMARIZE_DATA_VIZ_CONFLICT.md` still moves inside for chart answers.
  `FormatResultsHTML` was split into `formatResultsToolbarHTML` +
  `formatResultsTableHTML` (still composed by `FormatResultsHTML` for callers
  that want the whole card); `ToHTML` composes the two itself, keeping both
  inside the shared `.results-card` so `closest('.results-card')` keeps
  resolving for the CSV button and the "show all rows" control.

- **Fundamental goal impact:** **Serves it.** Answer visibility. Collapsing the
  table treated the answer itself as "details"; the data is the deliverable and
  belongs on screen, while the SQL/CSV chrome and the behind-the-scenes trace
  are what belong one click away.

- **Risk category(ies):** UX/Comfort, regression.

- **Failure mode(s):**
  1. **Toolbar handlers break** — the SQL toggle, CSV export and "show all
     rows" button resolve their target via `closest('.results-card')` /
     `.querySelector('.result-table')`. The card wrapper is preserved around
     both halves, so both still resolve. Covered by
     `tableOutsideDetails` + toolbar-in-expander assertions in
     `pkg/engine/rendering_test.go`.
  2. **Export/markdown ordering** — the HTML→markdown exporter strips
     `results-toolbar`/`results-card`/`table-container` wrappers and renders the
     table itself; it now sees the table outside the `<details>`, so it is
     exported directly (previously via the details body). The `</details>`
     summary blockquote moves above the table instead of below it.
  3. **Chart answers** now show the underlying table beneath the chart; the
     summary still moves inside the expander. Accepted — the chart stays the
     primary answer and the data is available without a click.
  4. **Existing conversations** keep their old (fully collapsed) HTML because
     message markup is baked at creation time — only new messages change
     (accepted; presentation-only).

- **Reward:** The answer reads top-to-bottom as response → data → optional SQL
  and tracing, with no click needed to see the rows.

- **Mitigations:** Five focused tests in `pkg/engine/rendering_test.go`
  (summary / prose / table-only / chart / respond-path), all asserting the table
  renders outside the expander while the toolbar renders inside it.
  `gofmt`/`go vet`/`go build` and `go test -count=1 ./...` green.

- **Decision:** Proceed. Presentation-only; the table is the answer and is shown,
  the chrome stays one click away.

## 2026-12-13 — One-shot rule scoped to the current answer (fix: model refused to query on a later turn)

- **Change:** The `query_database` one-shot rule was phrased as an absolute,
  session-level lockout with no turn scope: the `is_exploration` parameter
  description said *"Once you deliver a final query (is_exploration: false), you
  cannot run any more queries"*, and `safety.oneshot` said *"…your database
  session closes immediately… no more queries of any kind."* Because
  `buildToolLlmMessages` replays prior turns' tool transcripts, each new user
  message begins with the model looking at *its own* earlier
  `query_database(is_exploration: false)` call — so the rule's precondition
  looked already satisfied and the model concluded it was permanently locked
  out. Observed live: *"My database session closed the moment I delivered that
  final results table… the rules I operate under are one-shot… I'm locked out of
  the database entirely."* Fix: scope both strings, and the
  `response.oneshot_violation` correction message, to **the current answer**,
  and state explicitly that each new user message is an independent run with a
  fresh exploration budget. Strings edited in
  `pkg/services/agent_loop_config.go`; example text in
  `documentation/enhancements/AGENT_LOOP_CONFIG.md` and
  `documentation/architecture/FINAL_MESSAGE.md` updated to match.

- **Fundamental goal impact:** **Serves it.** Answer accuracy/trust. The engine
  already permitted queries on every new turn — the model was self-censoring and
  inventing a nonexistent "session". Correct, confident answers on follow-up
  questions depend on removing that false constraint.

- **Risk category(ies):** Prompt/behavior, correctness.

- **Failure mode(s):**
  1. **Weakened one-shot enforcement** — the rule still forbids a second
     user-visible query *within* an answer, so per-answer finality is preserved;
     only the misleading cross-turn implication is removed. Go-side enforcement
     (`AgenticLoop.pendingFinal`, `loop.go`) is unchanged and still authoritative.
  2. **Model now runs redundant queries** on follow-ups instead of answering from
     context — bounded by the existing exploration budget; acceptable.
  3. **Users who overrode the strings** keep their override (config precedence
     unchanged); only the defaults changed.

- **Reward:** The model will query the database for follow-up questions instead
  of refusing with a fabricated "my session closed" rule; the constraint is
  stated in the terms that are actually true (per answer, not per session).

- **Mitigations:** Change is default-prompt text only; no runtime/schema change.
  `gofmt`/`go vet`/`go build` and `go test -count=1 ./...` all green. The rule
  and the violation message now agree on scope.

- **Decision:** Proceed. Wording-only fix that removes a real, observed refusal
  pattern while keeping the underlying one-shot guarantee intact.

## 2026-12-13 — Results: response on top, raw details collapsed behind one "View details" expander

- **Change:** `pkg/engine/rendering.go` `AssistantResponse.ToHTML()` used to
  collapse the raw table only when a summary or a chart was present; a plain
  query response rendered the table (with its SQL/CSV toolbar) fully expanded,
  with the intermediate exploration steps below it. Now the **response** — the
  summary when summarization is on, otherwise the assistant's own prose —
  always renders first, and everything else (raw table + SQL/CSV toolbar +
  intermediate steps) is tucked behind a single `<details class="results-details">`
  labelled **"View details (N rows)"**. The prose is now rendered inside
  `ToHTML()` (via the previously-unused `Explanation` field) instead of being
  prepended by `emitQueryResultsDB`. When a chart is present the chart stays the
  primary answer and the summary keeps moving inside the expander
  (`SUMMARIZE_DATA_VIZ_CONFLICT.md`). Every result response collapses the same
  way — a table-only reply (no summary, no prose, no chart) is hidden behind the
  expander too, so all responses read identically — and the prose-only
  *respond* path (`emitRespondDB`) now routes through the same expander so its
  intermediate steps are hidden as well.

- **Fundamental goal impact:** **Serves it.** Answer delivery/comfort only. No
  change to SQL, prompts, or data. The response the user asked for now leads;
  detail sits one click away instead of competing for attention.

- **Risk category(ies):** UX/Comfort, regression.

- **Failure mode(s):**
  1. **Hiding the only content** — a table-only reply now renders as just the
     "View details (N rows)" expander, with no answer text above it. Accepted
     deliberately: the owner wants every response to read the same way and the
     raw table/toolbar to stay out of the way; one click reveals it. Covered by
     `TestToHTMLTableOnlyStillCollapsed`.
  2. **Chart layout regression** — the chart still renders client-side above the
     message HTML; the summary-in-expander path is unchanged. Covered by
     `TestToHTMLChartMovesSummaryInside`.
  3. **Existing conversations** keep their old (expanded) HTML because message
     markup is baked at creation time — only new messages change (accepted;
     presentation-only).

- **Reward:** The bubble leads with the answer; the SQL/CSV buttons, raw rows
  and intermediate steps no longer compete with it yet remain one click away.

- **Mitigations:** Five focused tests in `pkg/engine/rendering_test.go`
  (summary / prose / table-only / chart / respond-path). No schema or
  data-source changes. Presentation-only; the HTML-stripping Markdown exporter
  already understands `<details>`.

- **Decision:** Proceed. Presentation-only; response-first ordering is the
  desired hierarchy, applied uniformly to every response shape.

## 2026-12-12 — LLM streaming: idle watchdog replaces the absolute client timeout; builder retries a stalled round

- **Change:** The four streaming LLM clients (`llm_openai.go`, `llm_anthropic.go`,
  `llm_ollama.go`, `llm_local.go`) sent streaming requests through the same
  `http.Client` used for blocking calls, with `Timeout: 300s` (180s for
  Ollama/Local). `http.Client.Timeout` is an **absolute deadline for the whole
  request, including the streamed body**, so any single builder round that
  streamed for longer than the timeout was killed mid-flight with
  `SSE stream error: context deadline exceeded (Client.Timeout or context
  cancellation while reading body)`. Observed live: a round sat `Waiting for
  model — 300s` and then died. Fix: a new shared helper `sse_idle.go` provides
  (1) `newStreamHTTPClient()` — a per-provider `streamClient` with **no total
  timeout** and a `ResponseHeaderTimeout` (60s) to bound the pre-stream phase —
  and (2) an `idleWatchdog` that aborts a stream only when **no bytes arrive for
  the idle window** (default 180s, `YOURQL_SSE_IDLE_SECONDS` override), reset on
  every read. A stall now surfaces as the sentinel `ErrStreamStalled`, and
  `BuildVizPage` **retries the round** (bounded, and disabling hidden reasoning
  copy-on-write on the first stall) instead of aborting the whole build.

- **Fundamental goal impact:** **Serves it.** Reliability of delivery — a long
  but healthy generation is no longer cut off, and a genuinely stalled one
  recovers in ~one idle window instead of failing hard. No answer-accuracy or
  read-only impact: only request *lifetime* handling changed, never the SQL or
  the prompt.

- **Risk category(ies):** Answer delivery (improved), regression, provider
  compatibility.

- **Failure mode(s):**
  1. **Removing the absolute timeout could let a request hang forever.**
     *Mitigation:* the `idleWatchdog` closes the body on silence (unblocking the
     in-flight read); `ResponseHeaderTimeout` bounds the connection/headers
     phase; the caller's `ctx` still cancels (user "Stop", app shutdown). The
     blocking (non-streaming) calls keep the original `httpClient` with its
     total timeout — only the streaming path uses `streamClient`.
  2. **An idle timeout could fire on a model that pauses to think between
     deltas.** *Mitigation:* the window is generous (180s) and any byte —
     including SSE comment/keepalive frames, which the scanner still sees —
     resets it. A stall that fires is, by construction, complete silence for the
     whole window.
  3. **A retried round could duplicate committed work.** *Mitigation:* a stalled
     round commits no assistant message and no tool calls (they are only
     appended after a *successful* stream), so re-running the same round from the
     same messages is safe. Retries are bounded (`maxStalledRounds = 2`).

- **Reward:** Directly fixes the reported hard failure (a 300s stall that ended
  the build). A long dashboard HTML written across many chunks can now finish;
  every provider benefits (the bug was identical in all four clients).

- **Mitigations:** New `sse_idle_test.go` covers watchdog fire/reset/stop,
  `scanResult`, and an end-to-end stall against an `httptest` server that opens
  the stream and goes silent (asserts `errors.Is(err, ErrStreamStalled)` and
  that `streamClient.Timeout == 0`). `go build`/`go vet`/`go test ./...` green
  across all four providers' packages.

- **Decision:** Proceed. The change is mechanically identical across the four
  streaming clients (one shared helper), only the already-failing path is
  altered, and the blocking path is untouched.

## 2026-12-12 — LLM reasoning budget: per-provider setting + builder starvation guard

- **Change:** A reasoning model (GLM 5.3 Flash via OpenRouter) spent its entire
  `max_tokens` budget on hidden reasoning for 11 straight rounds, returning
  `finish_reason=length` with no content and no tool call, and the builder
  retried the identical request for ~14 minutes. Two fixes: (1) a per-provider
  **Reasoning Effort** setting (`llm_providers.reasoning_effort`) that the
  OpenAI-compatible client maps onto OpenRouter's `reasoning` object or the
  top-level `reasoning_effort` field (never sent when `auto`); the stream parser
  now also reads `delta.reasoning`. (2) a **reasoning-starvation guard** in
  `BuildVizPage`: on the first starved round the client is rebuilt with
  reasoning off; on a second consecutive starved round the build aborts with an
  actionable error.

- **Fundamental goal impact:** **Serves it — no answer-pipeline impact.** The
  setting only changes an outgoing request field; the guard only changes how the
  builder reacts to an already-failed round. No change to read-only enforcement
  or the answer path.

- **Risk category(ies):** Regression, Provider compatibility, UX/Comfort, Data.

- **Failure mode(s):**
  1. **Strict providers reject an unknown `reasoning` field.** *Mitigation:* in
     `auto` (the default) nothing is sent, so non-reasoning models and existing
     providers are byte-for-byte unchanged; the `reasoning` object is only sent
     to OpenRouter and `reasoning_effort` only to non-OpenRouter endpoints.
  2. **New column breaks existing databases.** *Mitigation:* added via
     `ensureColumn` (additive, idempotent); reads use `sql.NullString` so NULL
     is handled.
  3. **Escalation mutates the user's provider.** *Mitigation:* `builderClient`
     copies the provider and forces the override on the copy only; a test
     asserts the stored provider is untouched.
  4. **Guard aborts a legitimate slow build.** *Mitigation:* it only triggers on
     the strict signature (length + no content + no tool calls) on **two
     consecutive** rounds; any other round resets the counter.
  5. **Silent reasoning no longer shows in the UI.** *Mitigation:* the stream
     parser now emits `delta.reasoning` as content, so thinking is visible.

- **Reward:** Reasoning models can be used for dashboard builds without
  burning the output budget, users get a direct knob (Settings → Model
  Configurations → Reasoning Effort), and a pathological model now fails fast in
  ~2 rounds instead of ~14 minutes.

- **Mitigations (summary):** default sends nothing; additive column; copy-on-
  write override; two-consecutive-round trigger; reasoning streamed.

- **Decision:** Proceed. `documentation/GLM_REASONING_TOKEN_FINDINGS.md` holds
  the full root-cause write-up and evidence.

## 2026-12-10 — Viz Pages: serving contract split (data-free shell + data.json)

- **Change:** The publish/serve contract is split so a refresh never rebuilds
  HTML. A published bundle now ships a **data-free shell** as `document.html`
  (`Assemble` with `InlineData:false`: template + inlined libraries + runtime
  bridge, no run data), with the payload only in `data.json`. The host injects
  the payload at serve time as `<script type="application/json"
  id="report-payload">…</script>` (RBS §6.2's sanctioned fallback); the bridge
  gains a `#report-payload` read path. `BuildVizPageBundle` gained a `hostShell`
  flag: `PublishVizPage` passes `true`; the local **Bundle** export, the
  base64 export, and the headless `GET /bundle` keep `false` (baked,
  double-clickable). `ExportVizPageHTML` (single-file) is unchanged. The shell
  carries **no nonce**; when no nonce is baked the bridge trusts only
  `ev.source === window.parent`.

- **Fundamental goal impact:** **Serves it — no answer-pipeline impact.**
  Lives entirely in the Viz Page silo (§1.7). The read-only invariant is
  untouched: the split changes *which file holds the data*, never how it is
  produced.

- **Risk category(ies):** Data integrity, Security, Regression, UX/Comfort.

- **Failure mode(s):**
  1. **Stale rows baked into the served shell** — refresh would replace
     `data.json` but the page would keep showing old data. *Mitigation:* the
     `hostShell` path never bakes; a test asserts `document.html` contains no
     `__yourqlApply({` and is byte-identical with and without a run.
  2. **The shell stops being a pure function of the bundle** (a per-render nonce
     or theme leaking in), so it drifts across publishes and breaks cache /
     idempotency. *Mitigation:* the shell uses no nonce and a fixed theme/height
     from the manifest; a determinism test covers it. `document.html` is not an
     input to `bundle_hash`, so it cannot move the Online idempotency key.
  3. **Regression to the offline bundle export.** *Mitigation:* publish alone
     flips to the shell; the local Save-Bundle, base64 export, and headless
     download keep the baked document, and `ExportVizPageHTML` is unchanged.
  4. **In-frame `fetch('./data.json')`** (the alternative considered and
     rejected) would break the no-network sandbox and, under a sandbox without
     `allow-same-origin`, fail CORS on an opaque origin. *Mitigation:* chose
     element injection (§6.2); the frame stays network-free, no CSP relaxation.
  5. **Weakened postMessage validation** once the hosted shell has no nonce.
     *Mitigation:* absent a baked nonce the bridge requires
     `ev.source === window.parent`; the embedded in-app path still bakes and
     checks its nonce as before.
  6. **Script-context breakout** when a host injects the payload element.
     *Mitigation:* Go's `json.Marshal` escapes `<`, `>` and `&` (`\u003c` …),
     so a marshaled payload cannot contain a literal `</script>`; Online
     double-escapes as well.

- **Reward:** A refresh becomes *data-only*: Online rewrites `data.json` and
  never assembles HTML or imports the assembler. The shell is immutable and
  cacheable for the bundle's lifetime, matching RBS §6.2/§7.3/§8.6, and the
  desktop stays standard-aligned while the double-clickable offline artifact
  survives as a separate export.

- **Mitigations (summary):** publish-only shell; unconditional data-free shell
  (test-enforced) + determinism/independence test; nonce→`event.source`
  fallback; no in-frame network; JSON escaping; local/headless export unchanged.

- **Decision:** Proceed. RBS-neutral (no standard amendment needed), siloed, and
  it removes HTML assembly from the refresh path — the point of the change.

## 2026-12-10 — Viz Pages: RBS/1 conformance, multi-connection routing, multi-file queries

- **Change:** A follow-on to the 2026-12-09 Viz Pages entry. (a) **RBS/1
  adoption** in `pkg/vizpages` — canonical `{{name}}` placeholders, structural
  parameter types, a new `rbs.go` (manifest rendering, connections, the
  `rbs1:` bundle hash), and dual-emit export (`manifest.yaml` + one
  `queries/<name>.sql` per query + `index.html` alongside the legacy members).
  (b) **Multi-connection routing** — `Runner.Connections` resolves each query's
  `connection` to its own executor (`vizpage_connections.go`), so one bundle may
  read from several databases. (c) **Multi-file queries** — the builder's new
  `write_query(name, sql)` tool upserts one file per call; `sql_text` stays the
  canonical store. (d) New Wails bindings: `ListConnections`,
  `ListVizPageQueries`, `SaveVizPageMarkdown/CSV/PNG`, all via native save
  dialogs. (e) **Payload ABI reconciliation** — the payload now carries the RBS
  `name`/`bundle`/`hash` fields alongside the existing
  `page`/`bundle_hash`, and `BundleHashFiles` implements the §3.5 hash exactly.

- **Fundamental goal impact:** **Serves it — no answer-pipeline impact.** All
  changes live in the Viz Page silo (§1.7). The read-only invariant is
  preserved: `write_query` validates through `engine.ValidateReadOnlySQL`, and
  every connection routes to the same `ExecuteSQLWithParams` choke point —
  multi-connection adds *more destinations*, never a write path.

- **Risk category(ies):** Data safety, Data integrity, Regression, UX/Comfort.

- **Failure mode(s):**
  1. **Read-only escape via a new entry point.** `write_query` is a new tool the
     builder can call. *Mitigation:* it applies the identical
     `ValidateReadOnlySQL` check as `write_sql` before storing, and the runner
     re-validates at execution.
  2. **Cross-database joins.** A query might try to join tables on different
     connections. *Mitigation:* connections are per-query only; joins across
     connections are impossible by construction, and the builder prompt + the
     RBS guide state that result sets are combined in JavaScript.
  3. **Connection-name confusion / credential leak via discovery.**
     *Mitigation:* `ListConnections` returns a minimal DTO (`name` + `dialect`)
     — never host/port/db/credentials; a bundle names a logical connection and
     carries no credentials.
  4. **Hash divergence.** If the run-time and export-time `rbs1:` hashes were
     computed differently, a snapshot would look stale. *Mitigation:* one
     shared `BundleHashFiles` + `RBSFileSet` + `QueryFileBody`, and the same
     host-resolved connection/dialect threaded into both via
     `RunOptions.Connection/Dialect`; the legacy `bundle_hash` (the Online
     idempotency key) is untouched.
  5. **Broken export silently.** HTML/Markdown/CSV/PNG exports used a Blob-URL
     `<a download>`, which Wails' WKWebView ignores. *Mitigation:* all exports
     now round-trip through a Go native Save dialog.
  6. **Regression to existing pages.** *Mitigation:* the payload change is
     purely additive; `sql_text`/`yaml_text`/`html_text` columns and all
     existing bindings are unchanged; no schema migration.

- **Reward:** Viz Pages become **portable** (RBS/1 bundles run on any
  conformant host), can read from **several databases** in one report, are
  authored **one query at a time** (more reliable LLM generation), and export
  through dialogs that actually work on macOS. The payload now matches the
  standard every model and host reads, closing the conformance gap.

- **Mitigations (summary):** read-only choke point preserved for the new tool;
  no cross-connection joins by construction; discovery DTO leaks nothing; one
  shared §3.5 hash implementation for run-time and export; all exports via
  native dialogs; additive payload change; no migration.

- **Decision:** Proceed. Additive and siloed; the §0 absolute rule is preserved,
  and the change makes the report format reusable across applications — the
  stated goal of the standard.

## 2026-12-09 — Viz Pages (Reports): LLM-authored HTML/SQL + publishing to YourQL Online

- **Change:** A new feature, **Viz Pages** — user-built, self-contained HTML
  reports over a data source. Includes a pure `pkg/vizpages/` package (manifest
  parse/validate, SQL marker extraction + `:name` binding, HTML assembly,
  server-side JS syntax check, deterministic bundle + `bundle_hash`); a
  `pkg/services` half (LLM-driven builder loop, query runner, single-file HTML /
  bundle export, tags, inline "Edit with AI" chat); a frontend (`VizPageTab`,
  `VizPagesView`, `components/vizpages/`); and an **opt-in publish** path that
  uploads a bundle to YourQL Online (`pkg/services/online_*.go`,
  `vizpage_publish.go`). A large, multi-surface feature that touches
  LLM-authored SQL/HTML and a new outbound network path — hence this entry
  (`AGENT_READ_FIRST.md` §4.2).

- **Fundamental goal impact:** **Serves it — with new failure modes.** Viz
  Pages do not touch the answer pipeline (separate silo, §1.7), so answer
  accuracy is structurally unaffected. The feature is an "enhancer" in the §0
  sense: it turns an answer into a reusable report. The risk is that the
  *builder* (an LLM) authors SQL and HTML that could (a) escape the read-only
  invariant, (b) run unsafe/broken JS in the viewer, or (c) leak data when
  published.

- **Risk category(ies):** Data safety, Data integrity, Answer delivery, User
  trust, Regression, UX/Comfort.

- **Failure mode(s):**
  1. **Read-only escape.** The builder emits non-`SELECT` SQL (or a marker that
     bypasses validation). *Mitigation:* every Viz Page query runs through the
     same choke point as the answer pipeline — `ExecuteSQLWithParams` →
     `engine.ValidateReadOnlySQL` — before any driver. There is no second
     execution path (§0 absolute rule; not subject to trade-off).
  2. **Unsafe/broken HTML/JS in the viewer.** Model-authored HTML could run
     arbitrary script or throw at runtime. *Mitigation:* `write_html` validates
     JavaScript syntax server-side (`pkg/vizpages/htmlcheck.go`) before storage;
     the viewer runs the page in a sandboxed iframe; the bridge uses a nonce +
     `event.source` trust check.
  3. **Data exfiltration on publish.** A snapshot uploads the report's *real
     rows* to YourQL Online. *Mitigation:* publishing is **opt-in** with an
     explicit, plain-language consent step; snapshot-only in v1; no
     credentials/DSNs/tokens ever enter a bundle (`data_source_id` is an opaque
     integer reference, resolved server-side); visibility is access control,
     not a residency guarantee (agreement §3). The bundle format is frozen and
     reviewed by both teams.
  4. **Credential leakage via the forensic logger.** The builder logs its LLM
     rounds to `diagnostic_log` when detailed logging is on. *Mitigation:*
     `redactCredentialsForDiag` scrubs high-confidence secrets before storage
     (§3.5; see the companion entry below).
  5. **Stale/blank report.** A chat edit re-renders without re-running queries,
     showing stale data; or a build "succeeds" while nothing changed.
     *Mitigation:* `GetVizPageDocument` refuses a stale run; the chat reports
     "Updated" only when artifacts actually changed; the frontend re-runs
     queries after an edit; a truncated (`finish_reason=length`) or no-op reply
     is never accepted as a finished build.
  6. **Regression to discussions.** The shared tag vocabulary and settings UI
     touch existing conversation surfaces. *Mitigation:* additive tables
     (`viz_page_*`, `tags`) and additive UI only; no change to existing columns.

- **Reward:** Users can turn a one-off answer into a durable, interactive,
  shareable report — the natural next step after "get the answer." The builder
  + chat let non-SQL users author reports in natural language; export gives an
  offline single-file HTML; opt-in publishing lets teams share snapshots.
  Advances the secondary goals (appeal, comfort) without competing with answer
  quality.

- **Mitigations (summary):** read-only choke point preserved (no second path);
  server-side JS validation + sandboxed viewer + nonce bridge; explicit publish
  consent + snapshot-only + no credentials in bundles; credential redaction in
  the forensic logger; staleness/no-op/truncation gates on builds and exports;
  additive schema only.

- **Decision:** Proceed. Additive and siloed from the answer pipeline; the one
  absolute rule (§0 read-only) is preserved at the same choke point, and the
  outbound path is opt-in, consented, and credential-free.

## 2026-12-09 — Forensic (detailed) diagnostic logging + credential redaction

- **Change:** A new **forensic** logger, distinct from the existing file-based
  logger (2026-08-11). When enabled (Settings → Diagnostic Logging), it writes
  every LLM HTTP request/response (raw bytes, via `diagTransport`), every
  data-source query and its result data (`sql_execution.go`), and every Viz
  Page builder round to the `diagnostic_log` table in the app's SQLite DB.
  Writing is async (buffered channel + single writer goroutine); payloads are
  capped. This entry also covers the **credential redaction** added to it.

- **Fundamental goal impact:** **Preserves it.** Logging is observational and
  off by default; it does not touch the query pipeline. The reward is
  diagnosability ("send me your diagnostic dump").

- **Risk category(ies):** Data safety, Regression, UX/Comfort.

- **Failure mode(s):**
  1. **Credential leak — the real risk.** The logger captures raw HTTP traffic.
     Provider API keys normally ride in the `Authorization` header (not logged),
     but some providers embed keys in the **URL query** (e.g. Google `?key=`),
     and request/response **bodies** can contain keys or tokens. Unredacted,
     this would persist secrets to disk — a §3.5 violation. *Mitigation:*
     `redactCredentialsForDiag` scrubs high-confidence shapes (Bearer, `sk-`,
     `yql_`/`yqr_`, `AIza`, `ghp_`/`github_pat_`, `AKIA`, `xox*`, URL
     `key=`/`token=`/`secret=`/`password=`, credential JSON keys) from every
     field before storage; covered by `TestRedactCredentialsForDiag`,
     `TestRedactPreservesOrdinaryData`, and `TestDiagTransportRedactsSecrets`.
  2. **Over-redaction / data loss.** A too-greedy matcher could scrub ordinary
     data. *Mitigation:* patterns match exact key names and known secret
     *shapes* only — never bare substrings like `key` — so `token_count`,
     `monkey`, etc. survive (`TestRedactPreservesOrdinaryData`).
  3. **Disk growth / DB bloat.** Unbounded logging fills the DB. *Mitigation:*
     off by default; `ClearDiagnosticLog` + Export; per-record cap (4 MiB) and
     summary/error caps; the queue drops (and counts) under pressure.
  4. **Blocking the DB / recursion.** The single `models.DB` connection could
     deadlock if logging wrote synchronously, or loop if a write error logged.
     *Mitigation:* async single-writer; write errors are swallowed, never
     re-logged.
  5. **The logger is explicitly "record everything, including data."** This is
     intended (forensic) but means payloads are sensitive. *Mitigation:*
     default-off, user-controlled, local-only (never phoned home), and now
     credential-redacted.

- **Reward:** A complete, machine-readable (NDJSON) forensic trail — LLM
  request/response, SQL, and result data — for diagnosing the exact failures
  that are otherwise invisible (truncated tool calls, provider quirks, slow
  local models). "Send me your diagnostic log" becomes actionable.

- **Mitigations (summary):** default-off + async + capped; credential redaction
  at the write boundary (§3.5) with tests; local-only storage; Export & Clear.

- **Decision:** Proceed. Data capture is the point of the feature, so the
  credential-redaction boundary is the control that keeps it within §3.5 — and
  it is tested.

## 2026-08-18 — Engine/Agentic Loop Extraction Plan (pkg/engine/ black-boxing)

- **Change:** A three-document plan (`FUNCTIONALITY_SILO_DEFINITIONS.md`,
  `FUNCTIONALITY_SILO_TARGET.md`, `FUNCTIONALITY_SILO_PLAN.md`) proposing to
  extract the discussion engine and agentic tool-calling loop
  (`discussion_engine.go`, `agentic_loop.go`, plus the pure-function halves of
  `sql_execution.go`) into a new `pkg/engine/` package, isolated behind 8
  interfaces (`LLMClient`, `QueryExecutor`, `OutputHandler`,
  `ConversationStore`, `LLMProviderStore`, `DataSourceStore`,
  `SchemaIntrospector`, `ConfigurationProvider`). Implementation is staged
  across 9 phases (types → pure-function moves → adapters → prompts/tools →
  new loop → new orchestrator → cutover → delete old code → tests), with the
  explicit intent of zero behavior change — a mechanical refactor, not a
  feature change. This entry documents the risk/reward analysis required by
  `AGENT_READ_FIRST.md` §4.2 before any phase is executed, because the plan
  touches `discussion_engine.go`, `agentic_loop.go`, and `sql_execution.go`
  directly (all three are named §4.2 pause triggers) and rewrites the tool
  definitions and system-prompt construction.

- **Fundamental goal impact:**
  **No intended change to answer accuracy or delivery.** This is explicitly
  a structural refactor, not a feature or prompt change — every function
  that produces LLM-facing text, SQL, or rendered output is required to move
  character-for-character. The *reward* is indirect: once isolated, the loop
  becomes unit-testable with mocked LLM/DB dependencies, which the project
  currently has almost none of (5 tests total, in `sql_execution_test.go`).
  This directly serves the stated pain point ("timeouts, errors, unexpected
  model behavior") by making the loop's round logic, retry logic, and
  one-shot finality rule testable without a live LLM or database — today
  those can only be observed by running the full GUI or headless pipeline.
  **If executed incorrectly, this carries real risk to answer accuracy and
  delivery** — see failure modes below — which is exactly why this plan is
  staged so heavily and why this analysis exists before Phase 0 starts.

- **Risk category(ies):** Answer accuracy (prompt/tool construction moves),
  Answer delivery (the loop's round/retry/streaming logic moves), Data safety
  (the exploration complexity-mode safety control moves call sites), Data
  integrity (none — no schema/migration changes), Regression (existing
  conversations must replay identically), Reliability (Phase 7 is a single
  cutover point with no gradual rollout).

- **Failure mode(s):**
  1. **Exploration safety mode (§1.4) enforcement gap.** Identified during
     doc review: `validateExplorationQuery` (complexity-mode gate) is called
     by `agentic_loop.go` *before* `executeSQLWithMode`, not from inside it.
     A naive extraction that only wraps `executeSQLWithMode` in a
     `QueryExecutor` would silently drop the complexity-mode check once
     `agentic_loop.go` is deleted in Phase 8 — while leaving the read-only
     invariant (§0) intact, since that check *is* inside `executeSQLWithMode`.
     **Mitigated:** `FUNCTIONALITY_SILO_TARGET.md`'s `QueryExecutor` contract
     and `FUNCTIONALITY_SILO_PLAN.md` Phase 3/6 now require
     `QueryExecutorAdapter` to carry an explicit `SafetyMode` (never
     zero-valued) and call `engine.ValidateExplorationQuery` itself. Phase 9
     adds `TestQueryExecutorAdapter_ExplorationSafetyMode` as a named
     regression gate. This must be verified against the live source at
     implementation time, not assumed from the docs.
  2. **Provider-specific tool-call parsing regression (§1.3).** The agentic
     loop's response parsing has been tuned per-provider (OpenAI, Anthropic,
     Ollama, local). Moving this code into `engine/loop.go` risks subtly
     changing behavior for one provider while looking correct for another.
     **Mitigated:** Phase 7 decision gates now require re-running §5.2's
     Multi-Provider Verification (all 4 providers) and §5.3's Multi-Database
     Verification (SQLite + one other driver + one NativeQuerier driver)
     before the cutover commit, not just a generic smoke test.
  3. **One-shot finality or streaming regression.** The loop's one-shot
     finality rule and the streaming/blocking dual code path are exactly the
     kind of behavior that's easy to subtly break during a large copy-paste.
     **Mitigated:** Phase 9 test list explicitly includes
     `TestOneShotFinality` and `TestStreamingVsBlocking` (identical input,
     with/without `OnStream`, asserting identical `LoopOutput`).
  4. **Credential leakage via new adapter code.** New adapter files in
     `services/adapters/` handle `DataSourceMeta`/`LLMProviderMeta` structs
     that carry `Password`/`APIKey` fields as plain strings. New code is
     exactly where a stray debug `log.Printf("%+v", ...)` could violate §3.5
     ("never log API keys or passwords"). **Mitigated:** Phase 3 must include
     an explicit prohibition on logging Meta structs verbatim; code review
     for Phase 3 must grep new adapter files for `log.` / `slog.` calls that
     take a Meta struct as an argument.
  5. **Cutover has no gradual rollout.** Phase 7 swaps `app.go` and
     `headless_handlers.go` to the new orchestrator in one commit; there is
     no feature flag or side-by-side comparison mode. **Mitigated:** Phases
     1–6 are purely additive (old code path stays live and callable) so
     `git revert` of the single Phase 7 commit fully restores the old
     behavior with no cleanup; Phase 0 captures a baseline conversation for
     manual content-parity comparison.
  6. **Charter documentation goes stale.** `AGENT_READ_FIRST.md` §1.2/§1.3/§7
     name `discussion_engine.go` and `agentic_loop.go` by path; both are
     deleted in Phase 8. **Mitigated:** Phase 8 now includes an explicit task
     to update those references in `AGENT_READ_FIRST.md` in the same change,
     per that document's own closing instruction ("a stale charter is worse
     than no charter").

- **Reward:** Enables fast, mocked, deterministic tests of the tool-calling
  loop's hardest-to-reproduce behaviors (round exhaustion, error retry,
  context overflow, one-shot finality, provider-specific parsing) without a
  live LLM API key or database connection. This is the most direct path
  available to reducing the "timeouts, errors, and unexpected model
  behavior" pain point that motivated the request, because those failure
  modes can be scripted and asserted on instead of only observed live.
  Secondary reward: the loop's configuration (rounds, retries, safety mode,
  tool descriptions, prompts) becomes a single serializable `LoopConfig`
  value, opening the door to per-data-source tuning without code changes.

- **Mitigations:** See failure modes above — each has a specific, named test
  or documentation fix. Additionally: every phase is a single, revertible
  commit; no phase before Phase 7 changes any caller's behavior; Phase 8
  (deletion) only happens after Phase 7's manual + automated verification
  passes; the plan explicitly forbids logic changes during the moves
  ("character-for-character" requirement) to keep the diff review tractable.

- **Decision:** **Proceed with changes.** The plan is sound in structure and
  unusually disciplined about zero-behavior-change extraction, but it must
  not be executed as originally drafted — the exploration-safety-mode gap
  (failure mode 1) is a real regression risk against a named §1.4 safety
  control and has been corrected in `FUNCTIONALITY_SILO_TARGET.md` and
  `FUNCTIONALITY_SILO_PLAN.md` as part of this same review. Do not begin
  Phase 0 until an implementer has re-verified failure mode 1's fix against
  the live source (not just the docs), since "code moves faster than docs"
  per `AGENT_READ_FIRST.md`'s own document-precedence note.

---

## 2026-08-16 — Headless Mode (HTTP API) for the External Testing Harness

- **Change:** Add a `-headless -port -db-path` launch mode and a minimal
  localhost-only HTTP API (`documentation/HEADLESS_YOURQL.md`) that reuses
  the existing agentic-loop pipeline. Two new additive Go functions were
  introduced: `models.ConnectDatabaseAt(path)` (open an arbitrary DB file and
  migrate it, bypassing the pointer-file resolution) and
  `services.GetQueriesByConversation(id)` (read the query log back by
  conversation — previously no code did this). The GUI launch path (`wails
  dev`, `wails build`, release binaries) is unchanged; `-headless` defaults to
  `false`.

- **Fundamental goal impact:**
  **None for GUI users.** The GUI code path is untouched — no change to the
  LLM prompt, SQL execution, schema introspection, or result rendering.
  **Indirectly positive** for the fundamental goal: this is the transport the
  external test harness (`TESTING_EXECUTION.md`) needs to exercise the real
  pipeline across a config matrix and surface answer-quality regressions.

- **Risk category(ies):** Data safety (a new open network listener, even on
  loopback), Regression (new startup branch in `main.go`), Reliability (a
  long-lived HTTP server introduces hung-request / port-conflict / panic
  surfaces).

- **Failure mode(s):**
  1. **Listener bound to `0.0.0.0`.** Mitigated by hardcoding `127.0.0.1` in
     `runHeadless`; there is deliberately no bind-address flag, so it cannot
     be widened without a code edit.
  2. **Pipeline panic inside an HTTP handler crashing the process.**
     Mitigated by `recover()` in the message handler returning
     `500 internal_error` rather than letting the panic unwind the server.
  3. **`-headless` reaching a production/GUI build.** Mitigated by the flag
     defaulting to `false`; it is opt-in and never set by `wails dev`/`wails
     build`/release paths.
  4. **`-db-path` pointing at a real `~/.yourql/yourql.db`.** Not fully
     mitigated here — it is the harness's responsibility to only ever pass
     disposable paths; flagged as a loud warning in the harness's own docs.
  5. **Concurrent messages on one conversation interleaving state.**
     Mitigated by a per-conversation single-flight guard (`409
     processing_already_active`); the harness runs scenarios sequentially
     anyway.

- **Reward:** Deterministic, scriptable, config-matrix testing of the real
  pipeline (vs. UI automation) — the primary blocker identified when deciding
  the harness architecture. Also a small diagnostic surface for local
  debugging.

- **Mitigations:** loopback-only bind (no flag to change it); per-handler
  panic recovery; single-flight guard per conversation; no shutdown/kill
  endpoint; `-headless` off by default everywhere; all pipeline work flows
  through the unchanged `ProcessUserMessageWithContext` path (never
  short-circuited to `executeSQLWithMode`).

- **Decision:** Proceed. Low risk given the loopback-only, opt-in, additive
  design; does not touch any `AGENT_READ_FIRST.md` §4.0 absolute rule.

## 2026-08-16 — Discovery: `window.confirm()` / `window.alert()` Are No-Ops in Wails macOS Webview

- **Change:** None — this is a discovery, not a code change. Verified that
  Wails v2.13.0's macOS `WKWebView` does not implement the `WKUIDelegate`
  methods `runJavaScriptConfirmPanelWithMessage` / `runJavaScriptAlertPanelWithMessage`,
  so `window.confirm()` returns falsy and `window.alert()` does nothing.
  Documented in `documentation/SMALL_ISSUES.md` §5.

- **Fundamental goal impact:**
  **None on answer correctness**, but **directly violates the comfort/trust
  secondary goal** (charter §3.9): users click a destructive button
  (delete provider, delete connection, clear all messages, reset agent loop
  settings) and *nothing happens* — no dialog, no action, no error. The
  action is silently not executed, which reads as a broken button and erodes
  trust.

- **Risk category(ies):** User trust, UX/Comfort.

- **Failure mode(s):**
  - **Silent no-op on destructive actions.** Every `if (!confirm(...)) return`
    guard exits early because `confirm()` returns falsy. Four call sites are
    affected (`SettingsView.svelte:431/720/1128`, `App.svelte:495`). The
    positive side: this is fail-safe — it blocks the action rather than
    executing it without confirmation, so no data is lost.
  - **Future call sites re-introducing the bug.** Mitigated by documenting the
    pattern in `SMALL_ISSUES.md` with the custom-modal replacement (already
    implemented for the DB-switcher feature).

- **Reward:** None directly — this is a framework limitation, not a feature.
  Documenting it prevents future code from relying on `confirm()`/`alert()`
  and gives the four broken call sites a clear, copy-pasteable fix path.

- **Mitigations:** DB-switcher already switched to a custom Svelte modal
  (`{#if dbConfirm}` reusing `skill-editor-overlay` CSS). The four
  pre-existing call sites remain broken until individually migrated to the
  same pattern (tracked in `SMALL_ISSUES.md`).

- **Decision:** Document and defer the four pre-existing call-site fixes (they
  are fail-safe, not data-loss bugs). New code must not use
  `window.confirm()`/`window.alert()`.

## 2026-08-11 — Diagnostic Logging Feature

- **Change:** Add optional file-based logging (`~/.yourql/yourql.log`) with a
  General Settings toggle and an Export & Clear button. Both `log.Printf` and
  `slog` are redirected via `io.MultiWriter(os.Stderr, logFile)` during
  `startup()` when enabled. Changes take effect after app restart.

- **Fundamental goal impact:**
  **Preserves answer quality.** Logging is purely observational — it captures
  diagnostic output that already exists (stderr) and writes a copy to disk.
  Zero effect on the query pipeline, prompt construction, or SQL execution.
  Answer accuracy is unchanged.

- **Risk category(ies):** Data safety, Regression, UX/Comfort

- **Failure mode(s):**
  1. **Disk fill.** If logging is enabled and the app runs for weeks/months
     without clearing, the log file grows unboundedly. On a full disk, Go's
     file writes will fail gracefully (return error from `Write()`), and the
     app continues running — logs are non-critical. The `MultiWriter` to
     stderr still works. Mitigation: Export & Clear button provides manual
     rotation; the log is plain text (tens of KB per session, not MB).
  2. **Credential leak.** If any `log.Printf` call in `pkg/` includes API keys
     or database passwords, they would be written to the log file in plain
     text. This is the same risk as stderr except now it's persisted. A grep
     of all 47 `log.Printf`/`log.Println`/`log.Print` calls shows none log
     credentials (they log query results, model names, DSN components without
     passwords, row counts, error messages from providers). The existing
     `AGENT_READ_FIRST.md` §3.5 rule "Never log API keys or passwords" already
     covers this. Risk is pre-existing, not introduced.
  3. **File handle leak.** If `logFile` is not closed in `shutdown()`, the FD
     leaks. Mitigation: single `logFile` var, closed in `shutdown()` in a
     `defer`-style pattern.
  4. **Race on export.** `ExportAndClearLog` reads then truncates the file
     while the logger may be writing. Mitigation: use `logFile.Seek(0,0)` +
     `io.ReadAll` then `logFile.Truncate(0)` + `logFile.Seek(0,0)`, all under
     a mutex. In-flight log writes between read and truncate may be lost;
     this is acceptable (the user is explicitly choosing to export-and-clear).

- **Reward:** Users can diagnose issues without launching from Terminal.
  Support/development flow improves: "send me your log file" replaces "run
  from Terminal and tell me what you see." The feature is opt-in, default-off,
  and visually marked as a diagnostic tool.

- **Mitigations:**
  - Default-off (no logging without explicit user action)
  - Export & Clear button prevents unbounded growth
  - `io.MultiWriter` to stderr ensures terminal users still see logs
  - Restart-required for toggle changes (avoids runtime complexity)
  - No new dependencies or schema migrations

- **Decision:** Proceed.

<!-- Add new entries above this line -->

## 2026-08-10 — Discovery: Conversation History Context Exhaustion

- **Observation:** After a turn with 9 exploration queries (NPV analysis),
  all subsequent messages in the same conversation produced empty responses.
  The tool result tables (up to 50 formatted rows each, ~3KB per result)
  consumed the model's entire context window, leaving no room for the new
  user question.
- **Impact:** The conversation is bricked — user must start a new thread.
  Current mitigations (`maxContextMessages` cap, 50-row tool result limit)
  are insufficient because they don't control per-message size.
- **Document:** See `DISCUSSION_CONTEXT_ISSUES.md` for full analysis and
  solution options (digest tool results, row cap reduction, context budget,
  auto-retry on empty).
- **Status:** ✅ Implemented 2026-08-10. Both changes in `agentic_loop.go`:
  `formatToolResult` now produces a digest (row count, columns, sample rows,
  numeric stats); `stripReasoningFromArgs` trims replayed reasoning in
  `buildToolMessages`. See `DISCUSSION_CONTEXT_ISSUES.md` for details.

## 2026-08-10 — Prevent `respond_to_user` After Query Errors (Summarization)

- **Change:**
  - Track `lastQueryHadError` in the agentic loop. When summarization is on,
    `respond_to_user` is rejected if the previous `query_database` returned
    an error — the model must retry with corrected SQL before it can respond.
    Feedback is injected and the loop continues.
  - Augment MySQL "Unknown column" errors with schema context: detect the
    error pattern, look up the real column location, and suggest the correct
    JOIN in the error message fed back to the model.
  - New config field `ResponseQueryErrorRequiresRetry`.

- **Fundamental goal impact:**
  **Improves answer correctness.** The model was observed claiming results
  it never retrieved ("Here are the results..." with no query executed).
  Now it's forced to fix and retry or exhaust the error budget.

- **Risk category(ies):** Answer accuracy (positive), User trust (positive).

- **Failure mode(s):**
  - Model could exhaust the error budget without ever fixing the query.
    Mitigation: the existing `ResponseLoopExhausted` fallback fires — user
    sees "I wasn't able to complete this request." That's better than a
    false claim of success.
  - Schema hint augmentation could produce misleading suggestions for
    complex multi-table errors. Mitigation: conservative pattern matching —
    only augments Error 1054 (Unknown column), not arbitrary errors.

- **Reward:** Eliminates the "confident non-answer" failure mode for
  summarization users. Schema hints help small/local models recover from
  trivial JOIN errors they currently can't self-correct.

- **Mitigations:** No schema changes. No data source interaction beyond
  read-only queries. Additive only — new config field, new error augmentation
  function, one new boolean in the loop state.

- **Decision:** Proceed. A model claiming non-existent results is a direct
  violation of the fundamental goal (answer correctness). The guard is
  narrow (summarization + error-state) and non-summarization users are
  unaffected.
- **Resolution:** Implemented and verified 2026-08-10. Three-part fix: (A) `lastQueryHadError` guard blocks `respond_to_user` after query errors when summarization is on, (B) `augmentSQLError()` appends schema hints to MySQL Error 1054 messages, (C) `ResponseQueryErrorRequiresRetry` config message guides the model back to correction. Non-summarization users are unaffected.

## 2026-08-10 — Fix: Collapsible Table Lost After Summarization Fix

- **Change:**
  - Revert the `assistantResp.Summary = nil` approach from the previous fix.
    Instead, when a summary exists, let `AssistantResponse.ToHTML()` own the
    rendering entirely — it renders the summary text AND wraps the results
    table in a `<details>` collapsible block. `textAboveTableHTML` is only
    used for `respondText` when no summary is present.

- **Fundamental goal impact:**
  **Restores correct UX.** The previous fix cleared `Summary` to prevent
  duplicate rendering, but `ToHTML()` uses `Summary != nil` as a switch for
  wrapping the results table in `<details>`. Clearing it caused the table
  to render inline, fully visible, instead of behind "View raw results".

- **Risk category(ies):** UX/Comfort (regression fix).

- **Failure mode(s):**
  - None. This is a return to the pre-existing `ToHTML()` behavior, which
    has been in production since the tool-calling protocol was introduced.
    The duplicate-rendering problem is already solved by the `textAboveTableHTML`
    conditional — when summary exists, textAboveTableHTML stays empty and
    ToHTML() handles everything once.

- **Reward:** Summary text appears once above the table, table is collapsible
  behind "View raw results." Exactly the original design intent.

- **Mitigations:** No new code paths. One-line deletion (`assistantResp.Summary = nil`)
  and one conditional change (summary branch skips textAboveTableHTML).

- **Decision:** Proceed. Direct regression fix.

## 2026-08-10 — Fix: Duplicate Summary Rendering (ToHTML + textAboveTable)

- **Change:**
  - When `summary` is rendered as `textAboveTableHTML` (the summarization
    toggle path), clear `assistantResp.Summary` before calling `ToHTML()`
    so the summary is not rendered a second time inside the results section.

- **Fundamental goal impact:**
  **Fixes a regression from the previous fix.** The prior change moved the
  summary into `textAboveTableHTML` but left `AssistantResponse.Summary`
  populated, causing `ToHTML()` to render the identical text again. Users
  saw the same summary twice in one bubble — text-above-table and inside
  the results block.

- **Risk category(ies):** UX/Comfort (positive — eliminates duplicate text).

- **Failure mode(s):** None. The nil check before `ToHTML()` already handles
  `Summary == nil` gracefully. The only change is when—not whether—the
  summary appears.

- **Reward:** Single, clean summary above the results table. No duplicate.

- **Mitigations:** One-line change. No schema, no data source, no prompt
  modification.

- **Decision:** Proceed. Obvious regression fix.

## 2026-08-10 — Prevent Bare `respond_to_user` When Summarization Is On

- **Change:**
  - When `conversation.Summarize` is enabled and the model has already run
    at least one exploration query, reject a bare `respond_to_user` (i.e.,
    one not paired with `query_database is_exploration: false`) and inject
    feedback telling the model it must deliver a final query. The loop
    continues — the model gets another round to do the right thing.
  - Applies to both the explicit `respond_to_user` tool-call path and the
    plain-text response path (when the model emits text with no tool calls).
  - New configurable feedback message:
    `ResponseSummarizationRequiresFinalQuery`.

- **Fundamental goal impact:**
  **Improves answer correctness.** Previously, when summon was on, the
  model could promise "I'll run the final query" via `respond_to_user` and
  never actually deliver data. The user got a chatty non-answer. Now the
  loop injects corrective feedback and forces resolution.

- **Risk category(ies):** Answer accuracy (positive), User trust (positive).

- **Failure mode(s):**
  - Injected feedback could loop indefinitely if the model truly cannot
    produce a final query. Mitigation: the existing `totalRoundCap` still
    applies — if the model exhausts all rounds, `ResponseLoopExhausted`
    fires as before.
  - Could reject a legitimate clarification (e.g., "That data isn't
    available, would you like me to look at something else?") after
    explorations. Mitigation: the feedback message explicitly says "If you
    cannot answer with data, use respond_to_user to ask a clarifying
    question" — the model can still clarify on the next round.

- **Reward:** Eliminates silent non-answer delivery. Summarization toggle
  users get actual data + summary every time. Non-summarization users are
  unaffected (the guard only fires when `Summarize` is true).

- **Mitigations:** No schema changes. No data source interaction. Additive
  only — one new config field, one new default, one conditional before
  existing `handleRespond` calls. The plain-text path (line ~850) and
  tool-call path (line ~1053) both receive the same guard.

- **Decision:** Proceed. The model was observed delivering a naked promise
  without data for a summarization-enabled user. The charter's priority #1
  is correctness of the answer — a promise without delivery is incorrect.
  The guard is narrow (summarization + explorations-run + no final query)
  and leaves legitimate clarifications intact.

## 2026-08-10 — Fix: Double Answer in Single Chat Bubble (respond_to_user + Summarization)

- **Change:**
  - In `renderToolQueryResults`, when both a `respondText` (from the LLM's
    batched `respond_to_user` tool call) and a `summary` (from
    `summarizeResults`) are present, use the summary as the text-above-table
    instead of concatenating both. When only one is present, use whichever
    is available.
  - The summarization call now includes a system message instructing the LLM
    to produce a standalone answer — not a follow-up or supplement — since
    the summary now replaces `respondText` in the chat bubble.

- **Fundamental goal impact:**
  **Improves answer delivery.** Previously the user saw two competing
  analyses in one bubble (the model's inline `respond_to_user` text and the
  post-query summarization), both of which signed off per the active skill.
  This confused users and degraded the primary goal of serving a clear,
  trustworthy answer. Now the user sees one coherent answer.

- **Risk category(ies):** Answer accuracy (positive), UX/Comfort (positive).

- **Failure mode(s):**
  - If summarization fails, the user sees only the fallback text and loses
    the inline `respond_to_user` commentary that the model produced.
    Mitigation: `respondText` is already preserved as a separate field;
    when summary is nil, `respondText` is still shown as before.
  - If summarization produces a lower-quality answer than the model's
    inline `respond_to_user`, the user sees the worse version. Mitigation:
    the summarization prompt already instructs the LLM to reference specific
    numbers and produce a thorough analysis; quality should be comparable.
    If this becomes a recurring issue, a future enhancement could use
    `respondText` as a fallback when summarization returns empty.

- **Reward:** Eliminates the confusing double-message-in-one-bubble UX.
  Summarization now truly *replaces* the inline commentary with a polished,
  post-query analysis, which is exactly what the toggle is meant to do.

- **Mitigations:** No schema changes. No data source interaction. Change is
  isolated to one conditional in `renderToolQueryResults` and one additional
  system message in `summarizeResults`. The `respondText` field is not
  removed — it remains available for future use (e.g., tech-details toggle).

- **Decision:** Proceed. The current behavior is unambiguously broken — two
  signed messages in one bubble with overlapping content. The summarization
  toggle's purpose is to give the user a single, polished analysis; this
  change makes it do exactly that.

## 2026-08-10 — LLM Finish Reason & Stream Diagnostics

- **Change:**
  - Add `FinishReason` field to `ChatMessage` struct so LLM clients can pass the
    real API-level stop reason ("stop", "length", "tool_calls", "max_tokens",
    "end_turn", "content_filter") through to the agentic loop.
  - Plumb the actual finish/stop reason from each LLM client
    (OpenAI non-streaming + streaming, Anthropic non-streaming + streaming,
    Ollama, Local) into `ChatMessage.FinishReason`.
  - In the agentic loop, populate `TechDetail.Response.FinishReason` from the
    real value instead of hard-coding `"stop"` / `"tool_calls"`.
  - Wrap the streaming callback in `runAgenticLoop` to capture `StreamDone`
    events and populate `TechDetail.Stream` (chunk count, byte count).

- **Fundamental goal impact:**
  **None — purely additive diagnostics.** Does not touch the LLM prompt,
  SQL pipeline, schema introspection, or answer delivery. The only behavioral
  change is a tech-details `finish_reason` field that was previously
  hard-coded to `"stop"` now reflects the real API value.

- **Risk category(ies):** None triggered. This is an additive observability
  change. No existing code path is modified to behave differently.

- **Failure mode(s):**
  - If `FinishReason` is empty in the message (e.g. Ollama fallback path
    doesn't set it), the agentic loop falls back to `"stop"`. Mitigation:
    explicit fallback `if response.FinishReason == ""` → `"stop"`.
  - Streaming callback wrapper could error and prevent UI updates.
    Mitigation: wrapper is a thin pass-through; all original events are
    forwarded unmodified.

- **Reward:** Agents and developers can definitively diagnose why an LLM
  response stopped early (token limit, content filter, normal stop). This
  directly answers "why did it cut off?" without guesswork. Stream stats
  (chunk/byte count) provide additional context for incomplete responses.

- **Mitigations:** No schema changes. No data source interaction. All LLM
  client changes are additive (one new field set). Agentic loop change is a
  one-line replacement plus a thin callback wrapper.

- **Decision:** Proceed. Zero risk to the fundamental goal pipeline. The
  hard-coded `"stop"` has already caused at least one undiagnosable
  mid-thought truncation (see Round 2 of sales-rep classification).
  Immediate diagnostic value with no downside.

## 2026-08-07 — Export Enhancement (Print, HTML, Markdown)

- **Change:**
  - Replace the single print button with a three-option dropdown: Print to PDF, Export as
    HTML, Export as Markdown.
  - HTML export generates a self-contained `.html` file from the conversation messages
    (already stored as rendered HTML in the DB).
  - Markdown export converts assistant message HTML to Markdown using a targeted converter
    for YourQL's known HTML patterns.
  - Existing `ExportConversationPDF()` is preserved unchanged; small `@media print` CSS
    improvements reduce page waste.

- **Fundamental goal impact:**
  **None.** Export is a post-answer, read-only operation on `conversation_messages`. It
  does not touch the LLM pipeline, SQL execution, or schema introspection.

- **Risk category(ies):** User trust (positive — more export options). No negative risk
  categories triggered.

- **Failure mode(s):**
  - HTML export could produce invalid HTML for edge-case message content (e.g., unclosed
    tags from truncated streaming output). Mitigation: use the same `content` column the
    frontend already renders via `{@html}` — if it renders in the app, it exports.
  - Markdown converter could mishandle nested HTML (e.g., a `<table>` inside a
    `<details>`). Mitigation: targeted patterns only; fall back to stripping tags and
    emitting plain text for unrecognized patterns.
  - File save dialog cancellation must not leave partial state. Mitigation: check for
    empty path return before writing.

- **Reward:** Users get a single-page, searchable, portable conversation export. Fills a
  clear gap — the print dialog alone is insufficient for archiving or sharing.

- **Mitigations:** No schema changes. No data source interaction. Additive-only (existing
  print path untouched). Light-mode-only CSS in HTML export (avoids dark-mode print
  issues).

- **Decision:** Proceed. Zero risk to the fundamental goal pipeline. Clear user value.
  Minimal code surface (~280 lines total across 3 files).

## 2026-08-05 — Summarization Digest & Context Truncation

- **Change:**
  - Summarization now receives a compact digest (column stats + 10 representative rows) instead of the full result set.
  - `formatSQLResultsForLLM` (the `[PREVIOUS QUERY RESULTS]` context replay) now uses a similar compact digest instead of dumping up to 200 rows.
  - Summarization failures are surfaced as a visible "⚠️ Summary unavailable" chip instead of being silently swallowed.
  - Tool transcript replay (`formatToolResult`, 50-row cap) is left unchanged.
  - `MaxContextMessages` defaults to 5 (was 0/unlimited) with a hard cap of 15.

- **Fundamental goal impact:**
  - **Improved correctness.** Context-window exhaustion was causing empty/incomplete LLM responses.
    The digest keeps the LLM aware of prior results without blowing tokens. If the LLM genuinely
    needs a specific prior row, it can re-query — which is more reliable than trusting a stale
    cached result.
  - **Improved delivery.** Summarization failures are now visible to the user. The digest makes
    summarization calls more reliable by reducing token load.

- **Risk category(ies):** Answer accuracy, answer delivery, user trust.

- **Failure mode(s):**
  - The LLM could lose fine detail about a prior result and produce a less-informed follow-up answer.
    Mitigation: the tool transcript replay still carries 50 rows; most follow-ups only need schema-level
    awareness.
  - A user asking "what was in row 47?" may not get an answer from context alone. Mitigation: this is
    better answered by re-querying the database than by trusting a stale cache.

- **Reward:** Eliminates the primary cause of empty/incomplete LLM responses (context exhaustion).
  Makes summarization reliable for large result sets. Reduces per-conversation token costs.

- **Mitigations:** Tool transcript replay unchanged. Digest includes column stats for structure
  awareness. Hard cap of 15 context messages prevents even worst-case bloat.

- **Decision:** Proceed. The risk of lost detail is outweighed by the reliability improvement —
  incomplete responses and silent summarization failures are worse outcomes than the LLM needing
  to re-query for a specific row.

## 2026-08-17 — Clarification Failure-Mode Classification (Finding 3)

- **Change:**
  - Added structured `error_category` signals to the clarification path so the
    headless harness (and any automated grader) can distinguish failure modes
    without parsing prose. Three categories: `empty_response`, `context_overflow`
    (heuristic: prompt tokens ≥ 90% of context window + 0 completion), and
    `loop_exhausted`.
  - `handleClarification` now writes `error_category` and `error_message` to the
    `queries` tracking table.
  - User-facing prose now differs per mode (`response.empty_truncated` for
    transient empty responses, `response.context_overflow` for capacity
    exceedance, `response.loop_exhausted` for non-convergence).
  - Added `contextWindow *int` parameter to `runAgenticLoop` for accurate
    context-overflow detection.
  - `LLMResponse` gained `FailureCategory` / `FailureDetail` fields (additive).

- **Fundamental goal impact:**
  - **Improved delivery.** Previously 17% of conversations ended with the same
    opaque "incomplete response" message. Now the user gets a mode-specific
    hint and the harness gets a machine-readable signal.
  - **No impact on answer accuracy.** Only the already-failed path is touched;
    successful answers are untouched.

- **Risk category(ies):** Answer delivery (improved), user trust (improved),
  regression (managed — see below).

- **Failure mode(s):**
  - `context_overflow` classification is a heuristic (prompt tokens ≥ 90% of
    context window). A transient empty response on a high-token prompt could be
    misclassified as context overflow. Mitigation: the message text is a
    suggestion ("try breaking into smaller parts"), not a definitive diagnosis.
    Harness should treat the category as a strong signal, not absolute.
  - The new `LLMResponse` fields could be nil/empty from pre-existing callers.
    Mitigation: `handleClarification` only writes them when non-empty; all
    existing calls remain zero-value-safe.

- **Reward:** The single most common error path (17% of harness conversations)
  now gives the user, the developer, and the harness actionable signal about
  what went wrong. Directly addresses Finding 3 of the 2026-08-16 test harness
  analysis.

- **Mitigations:**
  - All changes are additive (new fields, new config keys, new query-record
    writes). No control flow changed.
  - `go vet` clean across all touched packages.
  - Existing `LLMResponse` callers (renderSQLError, etc.) unaffected — they
    zero-value the new fields.

- **Decision:** Proceed. Small, additive change with clear testing signal value.

# Discussion → Viz Page — Initiating a Viz Page from a Discussion

> **Status:** Design resource / discussion notes. Not a commitment to implement.
> **Date:** 2026-12-10
> **Purpose:** Capture how a **Discussion** can be the front door to the existing
> **Viz Page** builder. In the course of a discussion, the model notices the user
> wants something durable and asks a few questions; on consent it kicks off the
> creation of a Viz Page, which then appears in the Viz Pages list like any other
> page.
>
> **Companion reading:**
> - `documentation/enhancements/VIZ_PAGES.md` — the authoritative Viz Page design
>   (§2 "Why Viz Pages Are Not Discussions" is the boundary this document obeys).
> - `documentation/AGENT_READ_FIRST.md` — goals, priorities, the read-only invariant.
> - `documentation/architecture/FUNCTIONALITY_SILO_DEFINITIONS.md` — the silo map.
>
> This document describes **how to fit the feature into the framework that
> already exists**. It references real files, functions, tools, and tables. It
> proposes no new engine and no new rendering path.

---

## 1. Summary

YourQL already has both halves of this feature, but they do not yet talk to each
other:

- **Discussions** — an LLM agentic loop that answers questions, runs read-only
  SQL, and can attach a Chart.js visualization to an answer
  (`render_chart`). The model is involved every turn.
- **Viz Pages** — saved, named, deterministic bundles of **SQL + HTML + YAML**
  that refresh with **no LLM**. The model authors them through a dedicated
  builder flow; it never runs on refresh.

The idea in this discussion: in the middle of a **Discussion**, the model senses
that the user wants a durable artifact ("I'll want this again", "for the team",
"every month") and offers: *"Want me to turn this into a Viz Page?"* On consent,
the model does the work of the **New Viz Page** flow — it gathers the few
requirements it doesn't already know — and then kicks off creation. A normal Viz
Page lands in the Viz Pages list.

The single most important rule, carried from `VIZ_PAGES.md` §2: **a Viz Page is
not a conversation.** The discussion *initiates*; the builder *authors*; the
page *persists*. The discussion must not become the page's storage, its runtime,
or its refresh path.

---

## 2. The two silos today

### 2.1 Discussions

| | |
|---|---|
| **Entry point** | `ProcessUserMessageWithContext` in `pkg/services/discussion_engine.go` |
| **Loop** | `engine.AgenticLoop` in `pkg/engine/loop.go` |
| **Tools** | Built by `buildTools(cfg, vizEnabled, schema, dbConnection)` in `pkg/services/agentic_loop.go`: `query_database`, `respond_to_user`, `render_chart` (only when `conversation.VizEnabled`), and optionally `list_tables` / `describe_table` |
| **Tool dispatch** | A hard-coded `switch` on tool name in `pkg/engine/loop.go` (`case "query_database"`, `case "render_chart"`, …) |
| **In-chat viz** | `render_chart` produces a Chart.js config using `$column` references; `engine.ResolveChartConfig` substitutes the actual columns/rows, and the result is stored on the assistant message as `metadata.chart_config`. Rendered by `frontend/src/VizChart.svelte` |
| **Per-conversation context** | `conversations` row: `data_source_id`, `llm_provider_id`, `viz_enabled`, `streaming_enabled`, `summarize` |
| **What it stores** | `conversation_messages` (with `metadata`, `sql_results`, `tool_transcript`), plus a `queries` tracking row per turn (`GeneratedSQL`, `Status`, …) |

Key point: the discussion already has **the data source, the provider, the schema,
the SQL it ran, and the chart config the user liked** — all before anyone thinks
about a Viz Page.

### 2.2 Viz Pages

| | |
|---|---|
| **Three artifacts** | `sql_text`, `html_text`, `yaml_text` on a `viz_pages` row |
| **Builder** | `BuildVizPage(cfg VizPageBuilderConfig, onEvent)` in `pkg/services/vizpage_builder.go` |
| **Builder tools** | `pkg/vizpages/builder.go`: `introspect_schema`, `query_database`, `write_sql`, `write_html`, `write_yaml`, `edit_artifact`, `validate_bundle`, `preview_vizpage`, `save_vizpage`, `finish_vizpage` |
| **Create / edit** | `CreateVizPage(VizPageInput)` / `UpdateVizPage(id, VizPageInput)` in `pkg/services/vizpages.go` |
| **Edit chat** | `VizPageChat(ctx, id, providerID, msg, theme, onEvent)` in `pkg/services/vizpage_chat.go` — a chat **scoped to one saved page** that runs the builder in edit mode and saves on a valid result |
| **UI** | `frontend/src/VizPagesView.svelte` (the list + the "New Viz Page" button → `showBuilder = true`) and `frontend/src/components/vizpages/VizPageBuilder.svelte` (the modal: pick data source + provider, type a prompt, **Build**, **Save**) |
| **Runtime global** | `window.YourQLVizPage` (assembled in `pkg/vizpages/assemble.go`) |
| **Tables** | `viz_pages`, `viz_page_runs`, `viz_page_parameters`, `viz_page_assets`, `viz_page_publications` |

The "New Viz Page process" is therefore already a single service call:
`BuildVizPage(...)` → `CreateVizPage(...)`. The modal is just a UI in front of it.

### 2.3 The boundary rule

From `VIZ_PAGES.md` §2.1, the builder must **not**:

- create a `conversation` row,
- append to `conversation_messages`,
- inject the page into the conversation's LLM context,
- use the conversation's `summarize` / `viz_enabled` / `streaming_enabled`,
- call `respond_to_user` / `render_chart` (those are conversation tools).

This document keeps all of that true. The discussion calls the builder; it does
not *become* the builder.

### 2.4 The gap

Grepping the codebase confirms it: `discussion_engine.go` and `agentic_loop.go`
contain **no** reference to `vizpage`/`VizPage`. The two subsystems are fully
disjoint today. Everything below is about adding exactly one bridge and nothing
more.

---

## 3. The key insight: the discussion already produces most of a bundle

A Viz Page bundle is `SQL + HTML + YAML`. A discussion that ended with a chart
has effectively already produced:

| Viz Page artifact | Already present in the discussion? | Where |
|---|---|---|
| **SQL** | ✅ the final query the model ran | `queries.generated_sql`, `conversation_messages.sql_results`, the `render_chart` `tool_transcript` |
| **Chart config** | ✅ the Chart.js config the user reacted to | assistant message `metadata.chart_config` (resolved) and the raw template in the `render_chart` tool transcript |
| **Data source / provider** | ✅ | `conversations.data_source_id`, `conversations.llm_provider_id` |
| **Schema grounding** | ✅ the model already introspected it | in the loop's context (re-derivable via `GetDataSchema`) |
| **Intent** | ✅ what the user actually wants, refined over turns | the conversation itself |
| **HTML** | ⚠️ partial — needs to be re-expressed against `window.YourQLVizPage` | must be authored |
| **YAML** | ⚠️ partial — name, libraries, parameters | must be authored |

So the handoff does not start from a blank page. There are two seeding levels:

- **Level 1 — seed the brief.** Pass only a *name + description + intent* and let
  the builder author all three artifacts from scratch (this is exactly what the
  modal does today, minus the conversation grounding).
- **Level 2 — seed the bundle.** Pass the discussion's SQL and the chart-config
  template as an initial `VizPageInput`/`Current` seed, and let the builder
  *refine* rather than author. This is far more reliable, because it reuses the
  query that already worked.

> **Subtlety.** The stored `metadata.chart_config` has its `$column` references
> **already resolved** to data arrays (see `engine.ResolveChartConfig`). A Viz
> Page must store the **template** (with `$column` refs) because it re-runs SQL
> on refresh. The unresolved template survives in the `render_chart`
> `TranscriptAction` on the message's `tool_transcript`. The handoff should read
> the template from there, not the resolved metadata.

---

## 4. The feature

### 4.1 What the user experiences

1. During a discussion the model renders a chart (existing behaviour).
2. The model notices a durability signal — the user keeps re-asking for the same
   view, says "for the team" / "every month" / "I'll want this again", or starts
   asking parameter questions.
3. The model offers, in one line: *"Want me to turn this into a Viz Page? It'd
   live under Viz Pages and refresh on its own."*
4. On "yes", the model asks only the **residual unknowns** (usually a name; maybe
   which controls should re-query vs filter client-side).
5. The model emits a **confirmation card** summarising what will be created
   (name, data source, parameters, saved-to-Viz-Pages).
6. On confirm, the page is built and appears in the Viz Pages list; the
   discussion posts a card linking to it.

### 4.2 Where generation happens

**Recommendation: the builder stays the only authoring flow.** The discussion
produces a *draft* (requirements + optional seed) and kicks off the **existing**
`BuildVizPage`. We do **not** teach the discussion loop to author `sql`/`html`/
`yaml` itself. Reasons:

- It keeps `VIZ_PAGES.md` §2 true (the discussion does not author bundles).
- The builder already has validation, repair, chunked writes, preview, and the
  `save_vizpage` path — none of which we want to re-implement in the loop.
- The builder is grounded by `GetDataSchema` anyway; feeding it the discussion's
  SQL as a seed is a pure win.

### 4.3 Synchronous or asynchronous kick-off?

The builder is a multi-round, streaming loop (16 authoring rounds + a 4-round
finalization window, `vizPageBuilderMinTokens = 8192`). Running it **inline
inside the discussion turn** would block the chat and nest two agentic loops.
Don't.

**Recommendation: async job.** The tool call returns immediately
("build started"); the builder runs as a background job emitting
`vizpage:builder:progress` events; when it finishes, the discussion gets a
message. This mirrors how `app_vizpages.go` already cancels-and-restarts builds
(`vizPageBuildMu` / `vizPageBuildCancel`).

---

## 5. Fitting it into the framework

### 5.1 The handoff contract: `VizPageDraft`

Introduce one struct that is the *only* thing crossing the silo boundary:

```go
// pkg/services/vizpage_draft.go (proposed)
type VizPageDraft struct {
    Name         string            `json:"name"`
    Description  string            `json:"description"`
    Prompt       string            `json:"prompt"`        // self-contained authoring brief
    DataSourceID int64             `json:"data_source_id"`
    ProviderID   *int64            `json:"provider_id"`
    Parameters   []vizpages.ParameterSpec `json:"parameters,omitempty"` // residual unknowns

    // Provenance
    OriginConversationID uint   `json:"origin_conversation_id"`
    OriginMessageID      uint   `json:"origin_message_id"`

    // Optional Level-2 seed
    SeedSQL   string `json:"seed_sql,omitempty"`
    SeedChart string `json:"seed_chart,omitempty"` // unresolved Chart.js template
}
```

### 5.2 The discussion tool

Add one tool to the discussion tool set, in `buildTools` (`pkg/services/agentic_loop.go`):

- **Name:** `create_viz_page` (proposal semantics — see 5.6).
- **Description:** "Offer to save the current result as a durable Viz Page. Only
  call when the user has asked for a durable page or clearly wants one. Pass a
  name and a short brief. Do not call to merely render a chart."
- **Parameters:** `name` (string, required), `description` (string),
  `brief` (string, required — a self-contained description of the page),
  `parameters` (array of `{name, type, label, default}`, optional).

The dispatch lives in the `pkg/engine/loop.go` switch (where `render_chart` and
`respond_to_user` are handled). **This is the one engine change required** —
the switch is currently the only tool dispatcher, so a new tool means a new
`case`. (If we want to avoid touching `pkg/engine`, the alternative is a small
handler hook on `LoopConfig`; either is a small, local change.)

### 5.3 The kick-off service

Add one service function that owns the bridge:

```go
// pkg/services/vizpage_draft.go (proposed)
func CreateVizPageFromDiscussion(ctx context.Context, d VizPageDraft,
    onEvent func(VizPageBuilderEvent)) (*VizPageBuilderResult, error)
```

It:

1. Resolves `DataSourceID` (from the draft, else the conversation) and
   `ProviderID` (from the draft, else the conversation).
2. Synthesises the builder prompt from `d.Prompt` + the seeded SQL/chart (Level 2).
3. Calls the **existing** `BuildVizPage` with a `VizPageBuilderConfig` whose
   `Prompt`, `DataSourceID`, `ProviderID`, and optional `Current` seed are set.
4. On a valid result, calls the **existing** `CreateVizPage(VizPageInput)` (or
   lets the builder's `save_vizpage` tool persist), then records provenance.

Nothing about `BuildVizPage`, `vizpages.Validate`, the runner, the sandbox, or
the registry changes.

### 5.4 Reusing `BuildVizPage` and `CreateVizPage`

The call looks almost identical to what `VizPageBuilder.svelte` does today:

```go
res, err := BuildVizPage(ctx, VizPageBuilderConfig{
    DataSourceID: draft.DataSourceID,
    ProviderID:   draft.ProviderID,
    Prompt:       draft.Prompt,          // the brief, seeded with discussion SQL/chart
    Description:  draft.Description,
    Current:      seedBundle,            // Level 2 only; nil for Level 1
    Theme:        theme,
}, onEvent)
// then, if res.Validation is empty and res.VizPageID == 0:
page, err := CreateVizPage(VizPageInput{
    YAMLText: res.YAMLText, SQLText: res.SQLText, HTMLText: res.HTMLText,
    LLMProviderID: res.ProviderID,
})
```

> Note: `BuildVizPage`'s own `save_vizpage` tool may already persist the page and
> return `res.VizPageID > 0`. The caller must check `res.VizPageID` before calling
> `CreateVizPage`, exactly as `VizPageBuilder.svelte#save()` does.

### 5.5 Provenance

So the page remembers where it came from, add two **additive** columns to
`viz_pages` (per `VIZ_PAGES.md` §9.7 migration rules):

```sql
ALTER TABLE viz_pages ADD COLUMN origin_conversation_id INTEGER;
ALTER TABLE viz_pages ADD COLUMN origin_message_id INTEGER;
```

Then:

- The discussion posts an assistant card: *"Created Viz Page: <name>"* linking to
  it (the page opens in `VizPageTab.svelte`).
- The page can show "Started in a discussion" and offer to reopen it.
- The reverse direction is already partly built: `VizPageChat` edits a saved page.
  A later discussion could target an existing page by id and propose changes.

### 5.6 Consent

The tool must be **proposal-only**: calling `create_viz_page` does **not** create
anything inline. The loop emits a confirmation card and stops that tool call;
only an explicit user click ("Create page") starts the async build. This keeps a
casual "sure" from silently persisting a page and gives a single place to show:

- the resolved **data source**,
- the **name**,
- the **parameters** (what will re-query),
- the fact that it will be **saved under Viz Pages**.

This is also the security surface: it is where a wrong connection or an unwanted
parameter is caught before anything is stored.

---

## 6. Integration points (file by file)

| File | Change | Size |
|---|---|---|
| `pkg/services/agentic_loop.go` | Add `create_viz_page` to `buildTools` (gated by `vizEnabled`) | small |
| `pkg/engine/loop.go` | Add a `case "create_viz_page"` to the tool switch: parse args, emit a proposal card, stop | small |
| `pkg/services/vizpage_draft.go` (new) | `VizPageDraft`, `CreateVizPageFromDiscussion` | medium |
| `pkg/services/vizpages.go` | `CreateVizPage` gains optional `origin_conversation_id`/`origin_message_id` (or a thin wrapper) | small |
| `pkg/models/database.go` | Additive migration for the two provenance columns | small |
| `app.go` / `app_vizpages.go` | Wails binding: `CreateVizPageFromDiscussion(draft)` | small |
| `frontend/src/ConversationView.svelte` | Render the proposal card + progress + "Created" link | medium |
| `frontend/src/components/vizpages/VizPageBuilder.svelte` | Reuse as-is; optionally accept a prefill (data source/provider/prompt) | small |

Nothing in `pkg/vizpages/*` (validate, runner, assemble, bind, repair) changes.
Nothing in the read-only choke point changes.

---

## 7. Parameters vs filters — the one judgement to get right

The builder already nudges on this (see `builderState.readyToFinish` /
`classificationNudged` in `vizpage_builder.go`): a `filters:` block in YAML is
dropped, and the model is told to either bind a control into SQL as a **query
parameter** or build it **inside the HTML**.

The discussion model is in the best position to get this right, because it heard
the user's intent. The handoff should carry that decision explicitly:

- "What if we filter by region?" where region selects *which rows load* →
  **query parameter** (`:region` in SQL, declared in YAML).
- "Let me hide some series" / "search within these rows" → **client-side filter**
  built inside the HTML over `window.YourQLVizPage.queries[name].rows`.

The draft's `Parameters` field should only list the former.

---

## 8. Failure handling and the repair loop

Because the build runs as a job that streams events, failures are recoverable in
place:

- **Validation errors** (`vizpages.Validate`) → the builder already re-prompts
  itself (up to `maxValidationNudges`). The discussion shows the final error and
  offers "Try again" / "Open the builder."
- **Bad seed** → a Level-2 seed that fails to parse degrades to Level 1 (the
  builder authors from the brief).
- **No provider / no data source** → surfaced in the confirmation card before
  kick-off, not after.
- **User cancels** → reuse the existing cancel path (`CancelVizPageBuild`).

The validate → repair loop stays where it is (inside the builder). The discussion
only surfaces its outcome.

---

## 9. Non-goals and invariants

- **Not** a new rendering path. The page renders through `window.YourQLVizPage`
  and the existing runner/sandbox.
- **Not** a new authoring engine. `BuildVizPage` is the only author.
- **Not** storage in the conversation. The page lives in `viz_pages`; the
  conversation holds at most a link and the provenance ids.
- **Not** a discussion-embedded refresh. Refresh stays LLM-free.
- **No writes, ever.** The builder's `query_database` and the discussion's
  `query_database` both pass through `ValidateReadOnlySQL` / the choke point.
- **No conversation settings leak.** The builder does not read the
  conversation's `summarize` / `streaming_enabled` (per §2.1).
- **No silent creation.** Consent is explicit; the tool is proposal-only.

---

## 10. A phased path

**Phase 1 — minimal handoff (no new tool).**
Add a "Create Viz Page from this discussion" action on an assistant message.
It opens the existing `VizPageBuilder.svelte` modal **prefilled** with the
conversation's data source, provider, and a brief synthesised from the last
user message + the SQL the model ran. Store provenance. This delivers "the
discussion starts it" with almost no engine change and proves the plumbing.

**Phase 2 — the model offers.**
Add the `create_viz_page` tool (proposal-only) + the confirmation card, so the
model can detect durability and ask. Kick-off runs `CreateVizPageFromDiscussion`
as an async job.

**Phase 3 — seed the bundle (Level 2).**
Feed the discussion's SQL and chart template in as the builder's `Current` seed
so the builder refines instead of authoring. Highest reliability.

**Phase 4 — the reverse loop.**
From a discussion, target an existing page (by provenance or by name) and propose
edits; reuse `VizPageChat`.

---

## 11. Open questions

1. **Sync vs async** — async is recommended; is a "blocking, watch it build"
   experience wanted inside the discussion instead?
2. **Level-2 seeding** — do we trust the discussion's SQL as a seed, or always
   re-derive? (Re-derive is safer; seeding is faster and more faithful.)
3. **Idempotency** — if the user says "yes" twice, or re-runs the same discussion,
   do we dedupe by provenance (`origin_conversation_id` + name)?
4. **Where the card lives** — on the assistant message that offered it, or as a
   standalone system card?
5. **Multiple charts** — a discussion with several `render_chart` results: does
   "make it a page" mean one chart, or a dashboard of all of them? (A Viz Page
   supports many queries; the draft could carry a set.)
6. **Tool home** — extend the `pkg/engine/loop.go` switch, or add a handler hook
   to `LoopConfig` so discussion tools can be added without touching the engine?
7. **Naming** — `create_viz_page` (proposal semantics) vs `propose_viz_page`
   (clearer that it does not create immediately).

---

## Appendix A — Reference map

| Concern | Symbol | Location |
|---|---|---|
| Discussion entry | `ProcessUserMessageWithContext` | `pkg/services/discussion_engine.go` |
| Discussion tools | `buildTools` | `pkg/services/agentic_loop.go` |
| Tool dispatch | `switch tc.Function.Name` | `pkg/engine/loop.go` (~L229+) |
| Chart resolution | `ResolveChartConfig` | `pkg/engine/charts.go` |
| Builder | `BuildVizPage`, `VizPageBuilderConfig`, `VizPageBuilderResult` | `pkg/services/vizpage_builder.go` |
| Builder tools + prompts | `BuilderTools`, `BuilderSystemPrompt`, `BuilderUserPrompt` | `pkg/vizpages/builder.go` |
| Page create/edit | `CreateVizPage`, `UpdateVizPage`, `VizPageInput` | `pkg/services/vizpages.go` |
| Page edit chat | `VizPageChat` | `pkg/services/vizpage_chat.go` |
| Wails bindings | `BuildVizPage`, `CreateVizPage`, `VizPageChat`, `ListVizPages` | `app_vizpages.go` |
| New Viz Page modal | `VizPageBuilder.svelte` | `frontend/src/components/vizpages/` |
| Viz Pages list | `VizPagesView.svelte` | `frontend/src/` |
| In-chat chart | `VizChart.svelte` | `frontend/src/` |
| Runtime global | `window.YourQLVizPage` | `pkg/vizpages/assemble.go` |

## Appendix B — Proposed tool schema

```json
{
  "type": "function",
  "function": {
    "name": "create_viz_page",
    "description": "Offer to save the current result as a durable Viz Page. Call ONLY when the user asks for a saved/refreshable page or clearly wants one ('for the team', 'every month', 'I'll want this again'). Do NOT call just to render a chart. This proposes a page; the user confirms before it is built.",
    "parameters": {
      "type": "object",
      "properties": {
        "name":        { "type": "string", "description": "Proposed page name." },
        "description": { "type": "string", "description": "One-line description." },
        "brief":       { "type": "string", "description": "Self-contained description of the page for the builder." },
        "parameters":  {
          "type": "array",
          "description": "Controls that should re-query the source (NOT client-side filters).",
          "items": {
            "type": "object",
            "properties": {
              "name":    { "type": "string" },
              "type":    { "type": "string" },
              "label":   { "type": "string" },
              "default": { "type": "string" }
            },
            "required": ["name", "type"]
          }
        }
      },
      "required": ["name", "brief"]
    }
  }
}
```

## Appendix C — Sequence

```
User ─ Discussion loop ──────────────► render_chart (existing)
  │        │
  │        └─ offer: "make it a Viz Page?"
  │
User ─ "yes" ─► create_viz_page(name, brief, parameters)   [proposal only]
  │        │
  │        └─ loop emits confirmation card (data source, name, params)
  │
User ─ "Create page" ─► CreateVizPageFromDiscussion(draft)   [async job]
  │        │
  │        ├─ BuildVizPage(cfg, onEvent)      (existing builder)
  │        │     introspect → write_sql/html/yaml → validate → preview
  │        ├─ CreateVizPage(VizPageInput)      (existing, or save_vizpage)
  │        └─ record origin_conversation_id / origin_message_id
  │
  └─ Discussion posts card: "Created Viz Page: <name>" ─► opens VizPageTab
```

---

*End of design resource.*

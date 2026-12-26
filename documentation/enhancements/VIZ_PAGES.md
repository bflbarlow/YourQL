# Viz Pages — Model-Built Data Visualization Pages (SQL + HTML + YAML)

> **Status:** Proposed design. Not implemented yet.
> **Date:** 2026-12-07 (revision 2 — three-artifact model)
> **Purpose:** Add a first-class Viz Page subsystem to YourQL. A viz page is
> assembled from exactly three artifacts the model authors:
>
> 1. **SQL** — one or more read-only queries that fetch the data.
> 2. **HTML** — one single, entirely complete HTML+CSS+JS file containing *all*
>    of the viz page's presentation code.
> 3. **YAML** — the viz page's metadata and manifest (name, description, query
>    bindings, declared libraries, parameters, publish settings).
>
> The Viz Page engine combines the three into a single runnable viz page: it
> executes the SQL against the data source, delivers the result to the HTML
> file, and renders the HTML as a single page inside the YourQL app.
>
> **Companion reading:** `documentation/AGENT_READ_FIRST.md` is authoritative
> for goals, priorities, and the read-only invariant. This document is a design
> proposal; it is not a substitute for that charter.
>
> **Supersedes:** The earlier revision of this document described viz pages as a
> JSON `VizPageSpec` rendered through a registry of first-party renderer
> components. That model is replaced by the three-artifact model below. The
> read-only invariant, the "no LLM on refresh" rule, the additive-migration
> rule, and the graceful-degradation rule are carried forward unchanged.

---

## 1. Summary

YourQL currently has two things that look similar but are not the same:

- **Discussions** — conversations with an LLM, history, tool calls, and an
  agentic loop. The answer is produced by the model, and the model is involved
  in every turn.
- **Charts** — a Chart.js configuration attached to a discussion message,
  rendered from the message's `metadata.chart_config` field. A chart is a
  presentation detail of a conversation, not a saved page.

This enhancement adds a third domain:

- **Viz Pages** — saved, named, deterministic artifacts. A viz page is a **bundle
  of three files**: a SQL file, a single self-contained HTML+CSS+JS file, and a
  YAML manifest. Refreshing a viz page executes the stored SQL, hands the result
  to the stored HTML, and renders the HTML. **No LLM is involved in a refresh.**

Beyond a single chart, the same bundle model covers what another product might
call a "dashboard": a viz page may declare several queries and render several
visualizations on one page. The term "Viz Page" is used instead of "report" or
"dashboard" so the concept is not constrained to any one product's idea of what
those should be — a viz page can be report-like, dashboard-like, or something
else entirely.

The model is used to **build** a viz page (author its SQL, HTML, and YAML) and to
**edit** a viz page. It is not used to refresh one. That distinction is the core
of the design: a refresh is a deterministic, read-only, repeatable operation.
The model is a builder, not a runtime dependency.

Because the HTML artifact is a complete HTML+CSS+JS file, a viz page can use
**any freely available JavaScript data-visualization library** — Chart.js,
D3.js, ECharts, Vega-Lite, Plotly, ApexCharts, Chartist, Observable Plot, and
any future library. The engine does not ship a renderer per library; it ships
an **asset registry** that resolves and inlines the libraries the YAML
declares. Adding a library is a registry entry, not a code path.

Viz Pages can be **published to the YourQL online/web service**. Publishing
bundles the three artifacts (plus the declared library assets, any
author-uploaded assets, and optionally the last run's data) into a portable
package that the web app renders with the same engine semantics.

---

## 2. Why Viz Pages Are Not Discussions

This is the most important architectural decision in this document. A viz page
must not be implemented as a conversation with a special title, or as a message
with a "viz page" flag. The two concepts have different lifecycles, failure
modes, and trust properties.

| Dimension | Discussion | Viz Page |
|---|---|---|
| Primary unit | A message | A saved bundle of SQL + HTML + YAML |
| LLM involvement | Every turn | Build/edit only |
| Refresh | Re-run the conversation; model may generate new SQL | Re-run the stored SQL; the bundle never changes |
| History | Conversation transcript | Run history, last N runs |
| Determinism | Model-dependent | Same bundle + same parameters + same source = same result |
| Failure isolation | Per-turn error | Per viz page |
| Sharing | Transcript export | Bundle publish, self-contained HTML export, print, headless API |
| Persistence | `conversation_messages` | `viz_pages`, `viz_page_runs`, `viz_page_assets`, `viz_page_user_assets`, `viz_page_publications` |
| Refresh frequency | User-driven | User-driven, on-open, interval, or API |
| Presentation code | Model-authored chart JSON | Model-authored HTML+CSS+JS file |

The viz page builder is a **separate authoring flow**. It may look like a chat
dialog, but its output is a viz page bundle, not a conversation. The builder does
not persist user messages into the conversation history. It does not
participate in the conversation's context window. It does not use the
conversation's one-shot finality rule. The builder's only durable artifact is
the viz page bundle.

### 2.1 What the viz page builder does not do

- It does not create a `conversation` row.
- It does not append to `conversation_messages`.
- It does not inject the viz page into the conversation's LLM context.
- It does not use the conversation's `summarize`, `viz_enabled`, or
  `streaming_enabled` settings.
- It does not call `render_chart` or `respond_to_user`; those tools are
  conversation-specific.
- It does not use the conversation's one-shot finality rule. A builder may run
  several previews, and each preview is a separate read-only query.

---

## 3. The Three Artifacts

A viz page is defined by three artifacts. Together they are the **viz page bundle**.
The bundle is the unit of storage, refresh, export, and publish.

```
viz page bundle
├── vizpage.yaml     # metadata + manifest (canonical)
├── vizpage.sql      # one or more named read-only queries
└── vizpage.html     # one complete HTML+CSS+JS file
```

### 3.1 The SQL artifact

The SQL artifact is a plain-text file containing one or more **named, read-only
queries**.

- Every query is a single statement beginning with `SELECT` or `WITH`.
- Every query is validated by `pkg/engine/safety.go:ValidateReadOnlySQL`.
- Queries are separated by a comment marker:

  ```sql
  -- yourql:query revenue_by_region
  SELECT region, month, SUM(amount) AS revenue
  FROM orders
  WHERE month >= :start_month
  GROUP BY region, month
  ORDER BY month;

  -- yourql:query orders_by_month
  SELECT month, COUNT(*) AS orders
  FROM orders
  GROUP BY month
  ORDER BY month;
  ```

- A single-query viz page may omit markers. The engine names the sole query
  `main`.
- Named parameters use `:name` placeholders. Values are **bound** by the driver
  (see §6.4); they are never interpolated into the SQL text.

**Reduce queries; let one query drive many charts.** The builder prompt tells
the model, in the strongest terms, to prefer a **single query** that returns a
superset of the columns needed and to shape the data in JavaScript for multiple
charts. Multiple queries are supported for the cases where a single query would
be wasteful or impossible (for example, combining a detail table with an
aggregate over a different grain), but the default is one query. See §6.2.

The SQL artifact is stored verbatim and executed verbatim, exactly as saved.

### 3.2 The HTML artifact

The HTML artifact is **one single, entirely complete HTML+CSS+JS file**. It
contains:

- the document structure,
- all CSS (in a `<style>` block, not a separate file),
- all JavaScript (in `<script>` blocks, not a separate file), and
- all of the viz page's own rendering logic.

It is the viz page's entire presentation. The engine does not parse the HTML into
a component tree, does not extract elements, and does not impose a template
language. The file is rendered as-is inside a sandboxed frame.

The file does **not** contain the data. The engine injects the query results at
render time through the data contract in §6. The HTML reads the data from
`window.YourQLVizPage` (or by listening for the `yourql:ready` event).

The HTML file may declare external library dependencies, but it must do so
through the YAML manifest (§3.3), not by hardcoding `<script src>` tags. This
lets the engine enforce the library allowlist, resolve offline copies, and
inline the libraries for export and publish. The engine inserts the resolved
library `<script>`/`<link>` tags into the document before the viz page's own
scripts run.

A minimal, complete HTML artifact looks like:

```html
<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width, initial-scale=1" />
<title>Monthly revenue by region</title>
<style>
  :root { color-scheme: light dark; }
  body { margin: 0; font-family: system-ui, sans-serif; background: transparent; }
  #chart { width: 100%; height: 420px; }
  .error { color: #b00020; font-size: 14px; padding: 16px; }
</style>
</head>
<body>
  <div id="chart" role="img" aria-label="Monthly revenue by region"></div>
  <p class="error" id="error" hidden></p>

  <script>
    // Runs on both desktop and the published web app.
    // chart.js was declared in vizpage.yaml and is already loaded.
    function draw(data) {
      const q = data.queries["revenue_by_region"];
      const regions = [...new Set(q.rows.map(r => r[q.index.region]))];
      const months  = [...new Set(q.rows.map(r => r[q.index.month]))];
      const datasets = regions.map(region => ({
        label: region,
        data: months.map(m => {
          const row = q.rows.find(r => r[q.index.region] === region && r[q.index.month] === m);
          return row ? Number(row[q.index.revenue]) : 0;
        })
      }));
      new Chart(document.getElementById("chart"), {
        type: "bar",
        data: { labels: months, datasets },
        options: {
          responsive: true,
          maintainAspectRatio: false,
          plugins: { legend: { position: "bottom" } },
          scales: { x: { stacked: true }, y: { stacked: true } }
        }
      });
    }

    window.YourQLVizPage.ready.then(draw).catch(err => {
      const el = document.getElementById("error");
      el.hidden = false;
      el.textContent = "Chart failed to render: " + err;
    });
  </script>
</body>
</html>
```

### 3.3 The YAML artifact

The YAML artifact is the viz page's metadata and manifest. It is the **canonical
metadata** for the viz page. It declares:

- identity: `name`, `description`, `version`, `tags`;
- the data binding: `data_source_id`;
- the queries: names, the parameters each accepts, and their order;
- the viz page-level parameters surfaced in the UI;
- the external libraries the HTML needs (`libraries`);
- render/view preferences (height, theme, entry point);
- refresh policy; and
- publish settings (slug, visibility, mode).

Complete example:

```yaml
version: 1
name: Monthly revenue by region
description: Revenue by region for the last 12 months.
tags: [finance, revenue]
data_source_id: 1

# Named queries. Names MUST match the -- yourql:query markers in vizpage.sql.
queries:
  - name: revenue_by_region
    parameters:
      - name: start_month
        type: string
        label: Start month
        default: "2025-01"
        required: true
        options: ["2025-01", "2025-02", "2025-03"]

# Viz Page-level parameters shown in the Viz Page tab. A viz page parameter is bound
# to every query that declares a parameter of the same name. Query parameters
# limit the data fetched at the source.
parameters:
  - name: start_month
    type: string
    label: Start month
    default: "2025-01"
    required: true
    control: select
    options: ["2025-01", "2025-02", "2025-03"]

# There is NO filters block. The top parameter bar shows query parameters only.
# If the report needs client-side filtering (a search box, a show/hide toggle,
# a client-side sort/group selector), build that control INSIDE the HTML and
# filter the rows the page already received (window.YourQLVizPage.queries).

# External JS/CSS libraries. The engine resolves these from the local asset
# registry (offline) or downloads + caches them once, then inlines them into
# the rendered document and the published bundle.
libraries:
  - id: chart.js
    version: "4.5.1"
    global: Chart
    # url + integrity are recorded so the asset can be independently verified
    # and re-fetched. The engine prefers a vendored copy when one exists.
    url: https://cdn.jsdelivr.net/npm/chart.js@4.5.1/dist/chart.umd.min.js
    integrity: sha384-<hash>

render:
  height: 480
  theme: auto          # auto | light | dark
  entry: chart         # chart | viz page — which Viz Page-tab component opens first

refresh:
  mode: manual         # manual | on_open | interval
  interval_seconds: 0

publish:
  slug: monthly-revenue-by-region
  visibility: private  # private | unlisted | public
  mode: snapshot       # snapshot | live
```

Field rules:

- `version` is required and must be `1`.
- `name` is required, 1–200 characters.
- `data_source_id` is required. A viz page is bound to exactly one source.
- `queries[].name` is required, unique, and matches exactly one
  `-- yourql:query` marker in the SQL artifact.
- Query parameter names are identifiers (`^[A-Za-z_][A-Za-z0-9_]*$`) and must
  appear as `:name` placeholders in that query's SQL.
- `parameters` is optional; it is the union surfaced in the Viz Page tab. A
  viz page parameter may feed zero or more queries.
- `libraries[].id` must be in the asset registry allowlist (§7.2). Unknown
  libraries are a validation error — the model may not invent a library.
- `render.height` is 120–2000 px; the default is 400.
- `refresh.interval_seconds` is 0 for manual/on-open, otherwise 60–86400.
- `publish.mode` is `snapshot` (bundle includes the last run's data) or `live`
  (the web service runs the SQL against a server-side data source).

The YAML is parsed and validated at build time, save time, and refresh time.
The parsed form is stored as `manifest_json` for indexing and fast validation;
the YAML text is stored as `yaml_text` and remains canonical.

### 3.4 The bundle

The three artifacts are sealed together as a **bundle**. The bundle is the unit
of storage, refresh, export, and publish.

On disk (and in a publish/export package) a bundle is:

```
<slug>/
├── vizpage.yaml
├── vizpage.sql
├── vizpage.html
├── manifest.json        # engine-generated: hashes, resolved library manifest
├── lib/                 # engine-generated: inlined library files (for publish)
└── assets/              # author-uploaded assets (images, fonts, GeoJSON, JSON, CSS)
```

In the app's own database the bundle is stored as the three text columns
`yaml_text`, `sql_text`, and `html_text` on the `viz_pages` row, plus the derived
`manifest_json` (§9.7).

A **bundle hash** (SHA-256 over the three artifacts in canonical order) is
computed at save, refresh, and publish. The hash is recorded on every run and
every publication so a user can prove which exact bundle produced a result.

### 3.5 Author assets

A dashboard may also carry **author-uploaded assets** — images, fonts, GeoJSON,
JSON, CSV, CSS — stored per page in `viz_page_user_assets` and written to the
bundle under `assets/<name>`. The model (or a user, in the Details view) adds
them; the engine treats them as first-class bundle files:

- The entry references one by its relative path exactly as uploaded
  (`<img src="assets/logo.svg">`, `<link rel="stylesheet" href="assets/theme.css">`,
  `url(assets/bg.png)`). The engine inlines it — for images/fonts/CSS as a
  `data:` URL — so the network-less sandbox renders it.
- Data assets (GeoJSON/JSON/CSV/text) are also exposed to the page's JavaScript
  as `window.DataVizBundle.asset(name)` (parsed JSON), `.assetText(name)`, and
  `.assetDataURL(name)`; `.assets()` lists the available names. The page never
  `fetch()`es — there is no network.
- Every asset is an input to the bundle hash (§3.5), so a run and an export of
  the same bundle agree.
- Limits: ≤10 MiB per file, ≤25 MiB and ≤100 files per dashboard; names are a
  safe relative path (letters, digits, `.`, `_`, `-`, `/`; no `..` or absolute).

### 3.6 Connection descriptors

An exported or published bundle names its connection (never an integer id) and,
for the bound data source, carries a **sanitized datasource descriptor** in
`manifest.yaml` (`datasources`, standard §4.7): driver, dialect, the non-secret
connection shape (host, port, database, sslmode), and the credentials a viewer
must collect — `username` (string) and `password` (secret). It never copies the
stored password or auth config. On **publish** the descriptor is **redacted**
(driver/dialect + prompts only) so host/database do not leave the machine. The
descriptor lets a viewer with no configured catalog read the bundle and prompt
for the connection. A descriptor the author declared in the page's YAML takes
precedence over the auto-generated one.

---

## 4. Non-Negotiable Invariants

### 4.1 The Data Source Read-Only Invariant

Every viz page query — builder preview, manual refresh, interval refresh,
headless refresh, and web-service live refresh — is executed against a user
data source. The absolute rule from `AGENT_READ_FIRST.md` §0
applies unchanged: **YourQL must never modify a configured data source.**

This is enforced by the existing choke point, not by a new one:

- `pkg/engine/safety.go:ValidateReadOnlySQL` is called for every SQL statement,
  both the original templated SQL and the parameter-bound SQL.
- `pkg/services/sql_execution.go:executeSQLWithMode` remains the only SQL
  execution path used by the viz page runner. Parameterized execution is added by
  extending that function (§6.4), never by opening a second path.
- The viz page runner never calls `sql.Open`, `db.Query`, or a driver's
  `NativeQuerier` directly.

### 4.2 No LLM on Refresh

The refresh path is a pure data path:

```
VizPageBundle → parse YAML → validate → bind parameters → ValidateReadOnlySQL
→ executeSQLWithMode → QueryResult(s) → assemble document → sandboxed render
```

No model is invoked, no prompt is built, no tool is called, and no conversation
is loaded. The stored SQL is executed exactly as saved. This is what makes
"repeatedly refreshed on demand" meaningful and publishable.

The LLM is used only in the **builder** (§12), which is a separate flow.

### 4.3 Sandboxed HTML

The HTML artifact is model-authored, and model-authored code is untrusted code.
It is rendered only inside a **sandboxed iframe**:

- `sandbox="allow-scripts"` and **never** `allow-same-origin`.
- No access to the parent document, the app's DOM, the Wails runtime, or the
  app's database.
- Data is delivered by `postMessage` from the parent; the frame never fetches.
- The frame is given no network capability: libraries are inlined into the
  document by the engine, so no `<script src>` leaves the origin. Author assets
  are inlined too: an `assets/<name>` reference is rewritten to a `data:` URL and
  data assets are delivered as parsed JS values — the frame still never fetches.
- The parent validates `event.source === iframe.contentWindow` and a per-render
  nonce before trusting any message.
- Navigation, top-level window access, and form submission are disabled.

The HTML is never injected into the app's own DOM and never evaluated with
`eval` or `new Function` by the app.

### 4.4 Offline and the Library Allowlist

The desktop app must render a viz page without network access. Library
dependencies are resolved through the **asset registry** (§7.2):

- Libraries are declared in YAML by `id` + `version`, never hardcoded as raw
  `<script src>` URLs in the HTML.
- The engine resolves each library from the local vendored cache first. Only if
  a library is not cached may it be fetched once and cached.
- At render time, resolved library code is **inlined** into the sandboxed
  document. The frame itself never reaches the network.
- A library not in the allowlist is a validation error.

### 4.5 No Schema Changes to Existing Tables

The viz page tables are additive. No existing column is renamed, dropped, or
retyped. New tables are created with `CREATE TABLE IF NOT EXISTS` and recorded
in `schema_migrations` where appropriate. No migration is destructive.

### 4.6 No New Engine Dependencies

`pkg/engine` remains a pure black box. The viz page domain is implemented in a
new pure package (`pkg/vizpages`) and the SQLite-backed services in
`pkg/services`. The engine imports neither the viz page package nor the models
package. The viz page package imports engine value types and the read-only
validator, but not the engine's loop.

### 4.7 Graceful Degradation

A chart failure must never hide the viz page's data. One visualisation on a
multi-visualisation page must not hide the others. The Viz Page tab always
offers a **Page view** (§8) that renders the data as a table even when the HTML
artifact fails or is missing. This is the `AGENT_READ_FIRST.md` §0 "Graceful
Degradation Principle" applied to viz pages.

---

## 5. Architecture at a Glance

```
┌───────────────────────────────┐
│  Viz Page Builder UI          │
│  (prompt, preview, save)      │
└───────────────────────────────┘
                │  SQL + HTML + YAML
                ▼
┌───────────────────────────────┐
│  Viz Page Builder Service     │
│  (pkg/services)               │
│  - LLM tool calls             │
│  - artifact validation        │
│  - preview assembly/run       │
└───────────────────────────────┘
                │
                ▼
┌───────────────────────────────┐
│  VizPageStore (pkg/services)  │
│  SQLite CRUD + migrations     │
└───────────────────────────────┘
                │  bundle text
                ▼
┌───────────────────────────────┐
│  Viz Page Tab (frontend)      │
│  - Chart component            │
│  - Page view component        │
└───────────────────────────────┘
                │  refresh / render
                ▼
┌───────────────────────────────┐
│  VizPageService (pkg/services)│
│  RefreshVizPage               │
│  - parse + validate bundle    │
│  - bind parameters            │
│  - validate + execute SQL     │
│  - build data payload         │
│  - resolve + inline assets    │
│  - assemble document          │
│  - store run                  │
└───────────────────────────────┘
                │
                ▼
┌───────────────────────────────┐
│  VizPageRunner (pkg/vizpages) │
│  - pure orchestration         │
│  - engine.ValidateReadOnlySQL │
│  - ExecuteSQLWithParams via   │
│    VizPageExecutor interface  │
└───────────────────────────────┘
                │
                ▼
┌───────────────────────────────┐
│  Sandboxed render (frontend)  │
│  - iframe srcdoc              │
│  - inlined libraries          │
│  - window.YourQLVizPage       │
└───────────────────────────────┘
```

### 5.1 The combine pipeline

`VizPageService.RefreshVizPage` is the single "combine" entry point. It takes the
stored bundle and produces (a) a run record and (b) an assembled document the
frontend can render.

```
1. Load viz page row (yaml_text, sql_text, html_text) and validate the bundle.
2. Parse vizpage.yaml → manifest. Parse vizpage.sql → named queries.
3. Load viz page-level parameter values; validate required/type/options.
4. For each named query:
     a. Bind :name placeholders to driver placeholders + argument values.
     b. Validate the bound SQL with engine.ValidateReadOnlySQL.
     c. Execute through the VizPageExecutor → executeSQLWithMode.
     d. Record columns, rows, row count, duration.
     e. If any query fails, mark the run failed; keep prior results visible.
5. Build the data payload (§6.1): queries keyed by name, parameters, metadata.
6. Resolve declared libraries from the asset registry → inlined assets.
7. Assemble the document:
     libraries + vizpage.html + data bootstrap (postMessage + global).
8. Persist the run (results, payload, bundle hash, timings).
9. Return { run, document, data } to the frontend.
```

Steps 1–8 are backend and contain no LLM call. Step 7 produces a string that is
handed to a sandboxed iframe; the frontend never builds a viz page document from
the app's own templates for untrusted content.

### 5.2 Package layout

| Package / file | Responsibility |
|---|---|
| `pkg/models/vizpage.go` | SQLite row models: `viz_pages`, `viz_page_runs`, `viz_page_assets`, `viz_page_publications`, `viz_page_parameters`. JSON tags only. |
| `pkg/vizpages/bundle.go` | Pure `Bundle` type (YAML/SQL/HTML text + parsed manifest), `Manifest`, `Query`, `Parameter`, `LibraryRef`, `RenderSpec`, `RefreshSpec`, `PublishSpec`. |
| `pkg/vizpages/sqlparse.go` | Pure parser for `vizpage.sql`: split on `-- yourql:query <name>` markers; default `main`. |
| `pkg/vizpages/validate.go` | Pure validation of the bundle: manifest shape, query names, placeholder↔parameter match, library allowlist, limits. |
| `pkg/vizpages/bind.go` | Pure parameter binding: `:name` → driver placeholders + ordered args; type validation. |
| `pkg/vizpages/payload.go` | Pure data-payload construction: named query results, column index maps, metadata. |
| `pkg/vizpages/assemble.go` | Pure document assembly: inline library assets, inject data bootstrap, set theme/height. |
| `pkg/vizpages/runner.go` | Pure `Runner` interface: `Run(ctx, Bundle, values, RunOptions) (*Result, error)` over `Executor`/`Store` interfaces. |
| `pkg/vizpages/builder.go` | Pure builder prompt construction and tool-schema definitions. No LLM client, no DB. |
| `pkg/services/vizpages.go` | `VizPageService`: CRUD, refresh, run persistence. |
| `pkg/services/vizpage_builder.go` | LLM-backed builder: `BuildVizPage`, `PreviewVizPage`, `EditVizPage`, `RepairBundle`, iterate on any artifact. |
| `pkg/services/vizpage_assets.go` | Asset registry: vendored library cache, resolve/inline, SRI verification. |
| `pkg/services/vizpage_publish.go` | Bundle packaging and publish to the YourQL online service. |
| `pkg/services/vizpage_export.go` | Self-contained HTML, Markdown, CSV, PNG export. |
| `app.go` | Wails bindings for viz pages, builder, assets, publish. |
| `frontend/src/VizPagesView.svelte` | Viz Pages list. |
| `frontend/src/VizPageTab.svelte` | The Viz Page tab: Chart component + Page view component. |
| `frontend/src/components/vizpages/VizPageChart.svelte` | Sandboxed iframe host for the assembled document. |
| `frontend/src/components/vizpages/VizPageDocument.svelte` | Page view: tables, metadata, SQL, run history. |
| `frontend/src/components/vizpages/VizPageBuilder.svelte` | Builder dialog. |
| `frontend/src/components/vizpages/VizPageSandbox.svelte` | The sandboxed iframe + postMessage bridge. |
| `frontend/src/lib/vizpageBridge.js` | Parent-side postMessage protocol for viz page frames. |

### 5.3 Dependency direction

```
pkg/engine  (pure)
    ↑
pkg/vizpages (pure)
    ↑
pkg/services (SQLite + LLM + Wails + assets + publish)
    ↑
app.go
```

The engine does not import `pkg/vizpages`, `pkg/services`, or `pkg/models`.
`pkg/vizpages` imports `pkg/engine` for value types and the read-only validator.
`pkg/services` imports both. The frontend imports only Wails bindings and the
viz page bridge.

---

## 6. The Data Contract

The data contract is the interface between the SQL artifact and the HTML
artifact. It is stable, versioned, and documented for the model.

### 6.1 The data payload

The engine builds a JSON payload and delivers it to the sandboxed frame. The
frame exposes it as `window.YourQLVizPage`:

```js
window.YourQLVizPage = {
  version: 1,
  page: { id: 42, name: "Monthly revenue by region", description: "..." },
  bundle_hash: "sha256:…",
  params: { start_month: "2025-01" },
  theme: "dark",                       // resolved light/dark
  run: { id: 901, started_at: "…", duration_ms: 42, row_count: 128 },
  queries: {
    revenue_by_region: {
      columns: ["region", "month", "revenue"],
      rows: [["North", "2025-01", 12345.67], …],
      index: { region: 0, month: 1, revenue: 2 },  // column name → position
      row_count: 128,
      truncated: false
    }
  },
  // Convenience helpers:
  table:  (name) => window.YourQLVizPage.queries[name],
  column: (name, col) => { const q = window.YourQLVizPage.queries[name]; const i = q.index[col]; return q.rows.map(r => r[i]); },
  rows:   (name) => window.YourQLVizPage.queries[name].rows,
  // Resolves when data is present. HTML should await this.
  ready: Promise<void>
};
window.dispatchEvent(new CustomEvent("yourql:ready", { detail: window.YourQLVizPage }));
```

Delivery is by `postMessage` from the parent to the frame. The frame-side bridge
(injected by the engine) constructs `window.YourQLVizPage` and resolves `.ready`.
A synchronous global is also injected as a fallback for very simple viz pages, but
the `ready` promise is the documented contract so viz pages work regardless of
load order.

Rules:

- The payload is JSON only. No functions, no HTML, no code cross the boundary.
- Column values are JSON scalars (string, number, boolean, null). Dates are
  ISO-8601 strings. Byte blobs are base64 strings with a type marker.
- The frame must not assume column order; it must use `queries[name].index`.
- The viz page must handle empty result sets and must not throw when a query
  returns zero rows.

### 6.2 One query or many

The engine supports named multiple queries, but the builder enforces a strong
preference for **one query**:

- **Default:** one query named `main`, or a single named query. Columns needed
  by several charts are all returned by that one query; the HTML shapes the
  data for each chart.
- **Allowed when justified:** multiple queries only when a single query would
  be semantically wrong or wasteful — for example, a large detail table plus a
  small aggregate over a different grain, or a query against a different
  schema that cannot be joined without exploding row counts.
- **Never:** multiple near-duplicate queries that differ only in a `WHERE`
  value. That is what parameters and client-side filtering are for.
- **Never:** a query whose only purpose is to feed a second query. There is no
  inter-query dependency; all queries are independent and receive the same
  parameter values.

The builder prompt states this explicitly and the validator records the query
count in the run metadata so the UI can show "This viz page uses N queries."

### 6.3 Column reference helpers

The old `$column` resolver (`engine.ResolveChartConfig`) is **not** used for
viz page HTML. HTML is code, not JSON, and the model reads columns directly from
the payload. The helpers `column(name, col)` and `rows(name)` exist to make the
common cases short and to keep the model from hardcoding column indices.

### 6.4 Parameters vs. Filters

A viz page has one kind of app-rendered input — **query parameters** — plus
**client-side filters** that the page HTML builds for itself.

#### Query parameters (`parameters:`)

Query parameters are the **only** controls the app renders, in the top
parameter bar. They are **never** string-concatenated into SQL; they limit the
data fetched at the source.

- The engine binds `:name` placeholders to the driver's placeholder syntax and
  passes the values as query arguments.
- Type validation happens before binding: `number` must parse as a number,
  `date` must match the expected format, `enum` must be one of the configured
  options, `boolean` must be `true`/`false`. Empty values are rejected for
  required parameters.
- A parameter declared at the top level (`parameters:`) is available to every
  query; a query's own `queries[].parameters` overrides it by name.
- Unknown placeholders and declared-but-unused parameters are validation
  errors.
- The original and the bound SQL are both passed through
  `ValidateReadOnlySQL`.

#### Filters (client-side, in the HTML)

There is **no `filters:` block in the manifest.** The top parameter bar is for
query parameters only. If a report needs to narrow an already-loaded result set
without re-querying — a search box, a show/hide toggle, a client-side
sort/group selector — the model builds that control **inside the page HTML**
and filters the rows the page already received
(`window.YourQLVizPage.queries[name].rows`). No SQL re-run happens.

- A `filters:` block written into the YAML is **dropped** by the builder's
  repair pass, with a note, and the model is nudged once to move the control
  into the HTML or promote it to a query parameter.
- The page owns its filter state; the app does not push filter values.

#### Which one to use

Use a **query parameter** whenever the value limits *how much* data is
returned: anything that selects *which* entity to load (a customer, account,
product, region, salesperson), a date range, or any high-cardinality /
unbounded value. Build a **client-side filter in the HTML** only for
low-cardinality toggles over a result set that is already small and fully
loaded (show/hide a category, a search box over an already-fetched list). Never
load an entire table just to filter it in the browser. When in doubt, prefer a
query parameter.

#### Controls

Query parameters may declare a `control`
(`select|radio|text|number|date|checkbox|daterange`). When `control` is omitted
it is inferred from `type`. `enum` requires `options`; `select` and `radio` also
require `options`.

The engine adds a parameterized sibling to the existing choke point:

```go
// pkg/services/sql_execution.go
// executeSQLWithParams is the parameterized form of executeSQLWithMode. It
// shares the same validation and driver dispatch; it does not create a second
// execution path. When args is nil it is byte-for-byte the existing behavior.
func executeSQLWithParams(conn *models.DataSource, sqlQuery string, args []any, isExploration bool) (*QueryResult, error)

// ExecuteSQLWithParams is the exported wrapper used by the viz page executor.
func ExecuteSQLWithParams(conn *models.DataSource, sqlQuery string, args []any, isExploration bool) (*QueryResult, error)
```

`executeSQLWithMode` is reimplemented as `executeSQLWithParams(conn, sql, nil,
isExploration)` so there is exactly one driver dispatch and one
`ValidateReadOnlySQL` call site. This preserves the single choke point while
adding parameters.

---

## 7. Rendering the Viz Page

### 7.1 The sandbox

The assembled document is rendered in an iframe:

```svelte
<!-- VizPageSandbox.svelte (sketch) -->
<iframe
  sandbox="allow-scripts"
  srcdoc={document}
  title={page.name}
  onload={onFrameLoad}
></iframe>
```

- `allow-scripts`, never `allow-same-origin`.
- No `allow-forms`, `allow-popups`, `allow-top-navigation`, or
  `allow-modals`.
- `srcdoc` only. The document is never served from the app origin and never
  written into the app DOM.
- Height is set from `render.height`; the frame is `width: 100%`.
- The parent sends the payload via `postMessage` to `frame.contentWindow` with
  a per-render nonce; the injected frame bridge validates the nonce.
- The parent listens for `{ type: "yourql:iframe:error", message }` and
  `{ type: "yourql:iframe:rendererError", message }` to surface failures.
- The iframe is destroyed and recreated on each refresh so no state leaks
  between runs.

### 7.2 Library registry and asset resolution

`pkg/services/vizpage_assets.go` owns an **asset registry**. A registry entry is:

| Field | Meaning |
|---|---|
| `id` | Stable name used in YAML (`chart.js`, `d3`, `echarts`, `vega`, `vega-lite`, `plotly`, `apexcharts`, `chartist`, `observable-plot`, …). |
| `version` | Pinned version. |
| `global` | The JS global the library exports (`Chart`, `d3`, `echarts`, `vega`, …). |
| `js_url` / `css_url` | Upstream URL(s) for fetch + verification. |
| `integrity` | SRI hash for verification. |
| `license` | SPDX identifier, surfaced in the Page view and exports. |
| `vendored_path` | Optional path to a copy shipped with the app or cached locally. |
| `mime` | `application/javascript` or `text/css`. |

Resolution:

1. If the app has a vendored copy (shipped or previously cached), use it.
2. Else, if the library is in the curated allowlist and network is permitted,
   download `js_url`/`css_url`, verify the SRI hash, and cache under
   `~/.yourql/vizpage-assets/<id>/<version>/`.
3. Else, validation fails with `asset_unavailable`.

There is **no arbitrary URL loading**: the HTML may not name a URL, and the
engine resolves only registry `id`s. This is what makes "any free library"
compatible with an offline, sandboxed app: a library is supported once it is
added to the curated registry (vendored or fetchable with a pinned hash).

The initial curated registry ships: Chart.js, D3, ECharts, Vega, Vega-Lite,
Plotly, ApexCharts, Chartist, Observable Plot. The list is data, not code —
adding a library is a registry entry plus a vendored/cached copy.

### 7.3 Assembling the document

`pkg/vizpages/assemble.go` is a pure function:

```go
func Assemble(bundle *Bundle, payload *Payload, assets []ResolvedAsset, opts AssembleOptions) (string, error)
```

It:

1. Verifies that every declared library resolved to an asset.
2. Inlines each resolved CSS asset into `<style>` in `<head>` (or a `<link>`
   with a data URL, whichever the CSP prefers) and each JS asset into
   `<script>` **before** the viz page's own scripts. Inlining is required so the
   sandboxed frame needs no network and no same-origin access.
3. Injects the frame-side bridge (nonce, `postMessage` listener,
   `window.YourQLVizPage` construction, `yourql:ready` dispatch).
4. Applies the resolved theme as `data-theme` on `<html>` and as a
   `prefers-color-scheme` hint where the library supports it.
5. Returns a single self-contained HTML string.

The viz page's own `<script>` blocks run after the library scripts and after the
bridge is installed, so `window.YourQLVizPage` is always defined (as a pending
object with a `ready` promise at minimum).

The `payload` is also returned separately to the frontend so the
**Page view** can render the data table without waiting on the iframe.

### 7.4 Theme

The engine resolves `render.theme` (`auto` → the app's current theme) and passes
it to the document as `data-theme="light|dark"` and in the payload. The app's
`onThemeChange` re-renders the sandbox with the new theme (a cheap re-assemble
of the document string). The HTML is responsible for honoring the theme; the
engine does not rewrite the viz page's CSS.

---

## 8. The Viz Page Tab (Chart + Page View)

The Viz Page tab has **two primary components**:

1. **Chart** — the sandboxed render of the assembled document. This is the
   viz page's model-authored visualization, rendered as a single page.
2. **Page view** — a structured, engine-rendered document containing the
   viz page's metadata, parameter values, data tables (one per named query), the
   SQL, the run history, and status.

Both are always present. The YAML `render.entry` chooses which one is active
when the tab opens. A segmented control switches between them. The Page view
is the **guaranteed fallback**: it renders even if the HTML artifact throws,
fails to assemble, or references a missing library.

### 8.1 Chart component

`VizPageChart.svelte`:

- Hosts `VizPageSandbox.svelte` with the assembled document.
- Shows the viz page title, last-run time, status badge, and refresh controls in a
  thin header.
- Shows a "Stale" badge when the last run is older than the refresh policy.
- Surfaces frame errors (`yourql:iframe:error`) as a non-blocking banner while
  keeping the last successful document visible.
- Emits `onRefresh` and `onOpen`.

### 8.2 Page view component

`VizPageDocument.svelte`:

- Title, description, tags, data source name, bundle hash (short).
- Parameter values used for the displayed run.
- One data table per named query, with column headers, row counts, and a
  truncation badge when a query hit `max_rows`.
- Collapsible "Show SQL" block with each named query.
- "Libraries" block listing the declared libraries and licenses.
- Run history: last N runs with status, duration, row count, trigger, and
  bundle hash.
- Export actions (HTML, Markdown, CSV, PNG, Print).

The Page view is generated from data, not from the viz page's HTML, so it is
always safe to render even for an untrusted bundle.

### 8.3 What the Viz Page tab is not

- It is not a conversation. It does not use `ConversationView.svelte`,
  `MessageView`, `ConversationSettingsDialog`, or `VizChart`.
- It is not a live editor. The SQL/HTML/YAML are visible (read-only) but are
  edited only through the builder (§12). The builder is a separate flow.
- It does not inject the viz page's HTML into the app DOM.

---

## 9. Persistence and Domain Model

### 9.1 Viz Page

A viz page is a saved bundle plus last-run metadata.

| Field | Type | Meaning |
|---|---|---|
| `id` | INTEGER PK | Stable viz page ID. |
| `name` | TEXT | From YAML `name`. |
| `description` | TEXT | From YAML `description`. |
| `data_source_id` | INTEGER | From YAML `data_source_id`. |
| `yaml_text` | TEXT | Canonical YAML artifact. |
| `sql_text` | TEXT | Canonical SQL artifact. |
| `html_text` | TEXT | Canonical HTML artifact. |
| `manifest_json` | TEXT | Parsed YAML, for indexing/validation. |
| `bundle_hash` | TEXT | SHA-256 of the three artifacts. |
| `query_count` | INTEGER | Derived from the manifest/SQL. |
| `library_ids` | TEXT | Derived, comma-joined library ids for search. |
| `llm_provider_id` | INTEGER NULL | Optional provider used for the build trace. |
| `refresh_mode` | TEXT | `manual`, `interval`, `on_open`. |
| `refresh_interval_seconds` | INTEGER | 0 means none. |
| `last_run_id` | INTEGER NULL | Most recent run. |
| `last_run_at` | DATETIME NULL | Most recent run time. |
| `last_run_status` | TEXT | `never`, `success`, `error`, `cancelled`, `running`. |
| `last_run_error` | TEXT | Last error message. |
| `last_run_duration_ms` | INTEGER | Last run duration. |
| `last_row_count` | INTEGER | Last primary-query row count. |
| `pinned` | INTEGER | Boolean. |
| `status` | TEXT | `active`, `archived`, `deleted`. |
| `version` | INTEGER | Optimistic concurrency counter. |
| `created_at` / `updated_at` / `deleted_at` | DATETIME | Timestamps. |

`yaml_text`, `sql_text`, and `html_text` are the canonical artifacts. The
derived columns (`name`, `description`, `manifest_json`, `bundle_hash`, …) are
written in the same transaction and rebuilt from the artifacts on every save.
If they drift, the viz page is flagged invalid and the next save rewrites them.

### 9.2 Viz Page run

| Field | Type | Meaning |
|---|---|---|
| `id` | INTEGER PK | Run ID. |
| `viz_page_id` | INTEGER | Viz Page ID. |
| `trigger` | TEXT | `manual`, `on_open`, `interval`, `api`, `builder`. |
| `status` | TEXT | `pending`, `running`, `success`, `error`, `cancelled`. |
| `bundle_hash` | TEXT | The exact bundle executed. |
| `sql_text` | TEXT | The exact SQL text executed. |
| `parameter_values_json` | TEXT | Bound parameter values. |
| `result_json` | TEXT | Payload: all named query results. |
| `result_meta_json` | TEXT | Per-query timings, truncation, column metadata. |
| `row_count` | INTEGER | Primary-query rows (or total). |
| `duration_ms` | INTEGER | Execution duration. |
| `error_message` | TEXT | Sanitized error message. |
| `started_at` / `finished_at` / `created_at` | DATETIME | Timestamps. |

### 9.3 Viz Page asset

| Field | Type | Meaning |
|---|---|---|
| `id` | INTEGER PK | Asset ID. |
| `library_id` | TEXT | Registry id. |
| `version` | TEXT | Pinned version. |
| `kind` | TEXT | `js` or `css`. |
| `sha256` | TEXT | Content hash. |
| `integrity` | TEXT | SRI string. |
| `license` | TEXT | SPDX id. |
| `source_url` | TEXT | Where it was fetched from (audit). |
| `content` | BLOB | Cached file bytes. |
| `fetched_at` | DATETIME | Fetch time. |

`UNIQUE(library_id, version, kind)`.

### 9.4 Viz Page publication

| Field | Type | Meaning |
|---|---|---|
| `id` | INTEGER PK | Publication ID. |
| `viz_page_id` | INTEGER | Viz Page ID. |
| `remote_url` | TEXT | URL on the web service. |
| `remote_id` | TEXT | Id on the web service. |
| `bundle_hash` | TEXT | Hash of the published bundle. |
| `mode` | TEXT | `snapshot` or `live`. |
| `visibility` | TEXT | `private`, `unlisted`, `public`. |
| `status` | TEXT | `pending`, `published`, `failed`, `unpublished`. |
| `error_message` | TEXT | Last publish error. |
| `published_at` | DATETIME NULL | Publish time. |
| `updated_at` | DATETIME | Last attempt. |

`UNIQUE(viz_page_id, remote_id)`.

### 9.5 Parameters and filters

- `viz_page_parameters` is a derived index of `manifest.parameters` for the
  parameter bar (name, type, label, default, required, options, sort_order).
- Query parameters belong to the viz page. A viz page may declare several
  queries and several visualizations; a parameter is bound to every query that
  declares a placeholder of the same name.
- There is **no `manifest.filters`**. The top parameter bar shows query
  parameters only; client-side filters are built into the page HTML and own
  their own state. A legacy `filters:` block is dropped by the builder's repair
  pass and never written to a saved page.

### 9.6 SQLite schema

The following tables are added to `migrate()` in `pkg/models/database.go`. They
are additive and idempotent. Existing tables are untouched.

```sql
CREATE TABLE IF NOT EXISTS viz_pages (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    data_source_id INTEGER NOT NULL,
    yaml_text TEXT NOT NULL,
    sql_text TEXT NOT NULL,
    html_text TEXT NOT NULL,
    manifest_json TEXT NOT NULL DEFAULT '{}',
    bundle_hash TEXT NOT NULL DEFAULT '',
    query_count INTEGER NOT NULL DEFAULT 0,
    library_ids TEXT NOT NULL DEFAULT '',
    llm_provider_id INTEGER,
    refresh_mode TEXT NOT NULL DEFAULT 'manual',
    refresh_interval_seconds INTEGER NOT NULL DEFAULT 0,
    last_run_id INTEGER,
    last_run_at DATETIME,
    last_run_status TEXT NOT NULL DEFAULT 'never',
    last_run_error TEXT,
    last_run_duration_ms INTEGER NOT NULL DEFAULT 0,
    last_row_count INTEGER NOT NULL DEFAULT 0,
    pinned INTEGER NOT NULL DEFAULT 0,
    status TEXT NOT NULL DEFAULT 'active',
    version INTEGER NOT NULL DEFAULT 1,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at DATETIME,
    FOREIGN KEY (data_source_id) REFERENCES data_sources(id) ON DELETE RESTRICT,
    FOREIGN KEY (llm_provider_id) REFERENCES llm_providers(id) ON DELETE SET NULL,
    FOREIGN KEY (last_run_id) REFERENCES viz_page_runs(id) ON DELETE SET NULL
);

CREATE TABLE IF NOT EXISTS viz_page_runs (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    viz_page_id INTEGER NOT NULL,
    trigger TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending',
    bundle_hash TEXT NOT NULL DEFAULT '',
    sql_text TEXT NOT NULL DEFAULT '',
    parameter_values_json TEXT NOT NULL DEFAULT '{}',
    result_json TEXT,
    result_meta_json TEXT,
    row_count INTEGER NOT NULL DEFAULT 0,
    duration_ms INTEGER NOT NULL DEFAULT 0,
    error_message TEXT,
    started_at DATETIME NOT NULL,
    finished_at DATETIME,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (viz_page_id) REFERENCES viz_pages(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS viz_page_assets (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    library_id TEXT NOT NULL,
    version TEXT NOT NULL,
    kind TEXT NOT NULL,
    sha256 TEXT NOT NULL,
    integrity TEXT NOT NULL DEFAULT '',
    license TEXT NOT NULL DEFAULT '',
    source_url TEXT NOT NULL DEFAULT '',
    content BLOB NOT NULL,
    fetched_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (library_id, version, kind)
);

CREATE TABLE IF NOT EXISTS viz_page_publications (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    viz_page_id INTEGER NOT NULL,
    remote_url TEXT NOT NULL DEFAULT '',
    remote_id TEXT NOT NULL DEFAULT '',
    bundle_hash TEXT NOT NULL DEFAULT '',
    mode TEXT NOT NULL DEFAULT 'snapshot',
    visibility TEXT NOT NULL DEFAULT 'private',
    status TEXT NOT NULL DEFAULT 'pending',
    error_message TEXT,
    published_at DATETIME,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (viz_page_id, remote_id),
    FOREIGN KEY (viz_page_id) REFERENCES viz_pages(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS viz_page_parameters (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    viz_page_id INTEGER NOT NULL,
    name TEXT NOT NULL,
    type TEXT NOT NULL,
    label TEXT NOT NULL DEFAULT '',
    default_value TEXT,
    required INTEGER NOT NULL DEFAULT 0,
    options_json TEXT,
    sort_order INTEGER NOT NULL DEFAULT 0,
    UNIQUE (viz_page_id, name),
    FOREIGN KEY (viz_page_id) REFERENCES viz_pages(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_viz_pages_data_source ON viz_pages(data_source_id);
CREATE INDEX IF NOT EXISTS idx_viz_pages_status ON viz_pages(status);
CREATE INDEX IF NOT EXISTS idx_viz_pages_pinned ON viz_pages(pinned);
CREATE INDEX IF NOT EXISTS idx_viz_page_runs_viz_page_id ON viz_page_runs(viz_page_id, created_at);
CREATE INDEX IF NOT EXISTS idx_viz_page_runs_status ON viz_page_runs(status);
CREATE INDEX IF NOT EXISTS idx_viz_page_assets_lib ON viz_page_assets(library_id, version);
CREATE INDEX IF NOT EXISTS idx_viz_page_publications_viz_page_id ON viz_page_publications(viz_page_id);
CREATE INDEX IF NOT EXISTS idx_viz_page_parameters_viz_page_id ON viz_page_parameters(viz_page_id, sort_order);
```

### 9.7 Migration strategy

1. Add the tables to the `tables` slice in `migrate()` so they are created on
   every launch with `CREATE TABLE IF NOT EXISTS`.
2. Add a named `runMigration("create_viz_pages", …)` for the indexes and future
   additive changes. The migration records itself in `schema_migrations`.
3. Do not add columns to `conversations`, `conversation_messages`,
   `data_sources`, or `llm_providers`.
4. `viz_pages.data_source_id` is `ON DELETE RESTRICT`. Deleting a data source used
   by a viz page is blocked at the service layer (or the viz page is archived
   first).
5. `viz_page_runs` and `viz_page_publications` remain until the viz page is
   hard-deleted; soft delete preserves history for audit.

---

## 10. Refresh Execution

### 10.1 Trigger types

| Trigger | Source | Behavior |
|---|---|---|
| `manual` | Viz Page tab "Refresh" | Run once, update the viz page. |
| `on_open` | Viz Page tab | Run if no successful run exists or `refresh_mode = "on_open"`. |
| `interval` | UI timer | Run while the app is open, respecting the minimum interval. |
| `api` | Headless endpoint | Run on demand; return the result. |
| `builder` | Builder preview | Run without saving a viz page row. |

### 10.2 Concurrency and cancellation

- Viz Page runs are serialized per viz page (one in-flight run per viz page ID). A
  second refresh returns the current run or a "busy" response.
- Several viz pages can be refreshed concurrently from the Viz Pages list,
  bounded by a worker pool (`maxConcurrency` default 4). The queries *within*
  one viz page run sequentially so a page's run has a single, deterministic
  ordering.
- `VizPageService` uses a `context.Context` from the Wails binding. The binding
  registers a cancellation token by viz page ID, mirroring the existing
  `CancelProcessing` pattern in `app.go`.
- Cancellation marks the run `cancelled` and stops dispatching new queries;
  in-flight queries are cancelled if the driver supports context cancellation.

### 10.3 Last-run and cache semantics

The `viz_pages` row stores `last_run_id` and last-run status/timing. The full
payload lives in `viz_page_runs.result_json`. The Viz Page tab loads the viz page and
its last run; if the last run is older than the policy it shows a "Stale" badge.
The viz page does not refresh on open unless configured. A failed run keeps the
last successful run visible.

### 10.4 Events

| Event | Payload | Meaning |
|---|---|---|
| `vizpage:run:started` | `{viz_page_id, run_id, trigger}` | A run started. |
| `vizpage:run:progress` | `{viz_page_id, run_id, query, phase}` | Per-query progress. |
| `vizpage:run:completed` | `{viz_page_id, run_id, status, row_count, duration_ms}` | A run completed. |
| `vizpage:run:error` | `{viz_page_id, run_id, category, message}` | A run failed. |
| `vizpage:run:cancelled` | `{viz_page_id, run_id}` | A run was cancelled. |
| `vizpage:builder:progress` | `{phase, message}` | Builder progress. |
| `vizpage:builder:artifact` | `{artifact: "sql"\|"html"\|"yaml"}` | An artifact was (re)written. |
| `vizpage:publish:progress` | `{viz_page_id, phase}` | Publish progress. |

### 10.5 Error taxonomy

| Category | Meaning | UI treatment |
|---|---|---|
| `invalid_bundle` | YAML/SQL/HTML fails validation. | Block refresh; show validation error + Page view. |
| `missing_parameter` | A required parameter is absent. | Show a parameter prompt. |
| `invalid_parameter` | A parameter fails type/option validation. | Show the field error. |
| `read_only_violation` | SQL was rejected as not read-only. | Block refresh; show a security error. |
| `query_error` | The database returned an error. | Show the error + last successful run. |
| `timeout` | The query exceeded the timeout. | Show timeout and retry. |
| `asset_unavailable` | A declared library could not be resolved. | Render Page view; show asset error. |
| `html_error` | The sandboxed frame threw. | Keep Page view; show error banner. |
| `source_unavailable` | The data source cannot be reached. | Show a connection error. |

Errors are sanitized by the existing `engine.ClassifyErrorCategory`,
`engine.SanitizeSQLError`, and `engine.FormatUserError` patterns. Raw errors go
to `viz_page_runs.error_message`; the user-facing message is the sanitized one and
is never rendered as unescaped HTML.

---

## 11. Publishing to the YourQL Online Service

The YourQL online/web service renders published viz pages with the same
three-artifact semantics. Publishing is a first-class feature, not an export.

### 11.1 Bundle format

`BuildVizPageBundle` produces a deterministic zip:

```
<slug>/
├── vizpage.yaml          # normalized YAML
├── vizpage.sql           # SQL artifact
├── vizpage.html          # HTML artifact
├── manifest.json        # bundle hash, query names, library manifest w/ hashes,
│                        # parameter schema, engine version, created_at
├── assets/              # resolved library files (js/css), named by hash
│   ├── <sha256>.js
│   └── <sha256>.css
└── data.json            # OPTIONAL: last run payload for snapshot mode
```

`manifest.json` is machine-readable and lets the receiver verify integrity and
render offline. The `assets/` directory makes the published bundle
self-contained: the web app needs no CDN.

### 11.2 Publish modes

| Mode | Data source used | When to use |
|---|---|---|
| `snapshot` | The `data.json` baked at publish time. | The web service has no connection to the viz page's database. Default. |
| `live` | A server-side data source configured on the web service. | The web service can reach the same database (for example, a shared warehouse). The web service runs the SQL itself. |

Key properties:

- **Snapshot mode never sends credentials and never lets the web service run
  SQL.** It sends data, not queries, and the viz page is static until republished.
- **Live mode sends the SQL, not the data.** The web service must have a
  matching read-only data source configured and mapped by the publisher. The
  web service applies the same read-only validation. If no matching source
  exists, publishing or refreshing fails closed.
- In both modes the data source read-only invariant holds: the web service's
  live path is also `SELECT`-only, and YourQL sends no write capability.
- Publishing is user-initiated and explicit. Nothing is auto-published.

### 11.3 Web service API contract

The desktop app calls the web service over HTTPS. The contract (versioned under
`/api/v1`) is:

| Method + path | Purpose |
|---|---|
| `POST /api/v1/vizpages` | Create/update a viz page from a bundle (multipart zip). Returns `remote_id`, `url`. |
| `GET /api/v1/vizpages/{remote_id}` | Viz Page metadata + current bundle hash + status. |
| `POST /api/v1/vizpages/{remote_id}/refresh` | Live-mode refresh (server runs SQL). |
| `DELETE /api/v1/vizpages/{remote_id}` | Unpublish. |
| `GET /api/v1/vizpages/{remote_id}/result` | Latest rendered/result payload. |
| `GET /api/v1/health` | Service health + API version. |

The web service stores the bundle, maintains its own run history, and renders
with the same sandboxed-frame model. The desktop app treats the web service as
the source of truth for `remote_id`, `remote_url`, and `status`.

### 11.4 Authentication

- The desktop app authenticates with a **user-issued YourQL API token**
  (`yql_...`) stored in `app_settings` (`yourql_web_api_token`; never logged,
  never exported, never included in a bundle). The token is **created in the web
  Account UI and pasted into Settings**; the desktop never mints tokens and never
  sees a password. See [`ONLINE_INTEGRATION.md`](../ONLINE_INTEGRATION.md).
- The token is attached as `Authorization: Bearer <token>`. A `401` means
  revoked/bad → clear the token and prompt to paste a new one (no refresh).
- TLS is required; the service URL is configurable (`yourql_web_url`) and
  defaults to the hosted endpoint.

> The v1 wire contract for publishing is the Online receive spec
> (`/Users/bflbarlow/Laravel/YourQL/documentation/YOURQL_ONLINE_RECEIVE_SPEC.md`).
> It supersedes any OAuth-based minting described in earlier drafts of this
> section.

### 11.5 Publish lifecycle

```
BuildVizPageBundle(vizPageID, mode)
  → normalize YAML, hash artifacts, resolve + inline assets
  → (snapshot) include last successful run's payload; require a run exists
  → zip, compute bundle hash
PublishVizPage(vizPageID, bundle, opts)
  → obtain token
  → POST /api/v1/vizpages (multipart) with idempotency key = bundle hash
  → record viz_page_publications row (status pending → published/failed)
  → emit vizpage:publish:progress
```

- Republishing the same `bundle_hash` is idempotent.
- A viz page with no successful run cannot be published in `snapshot` mode; the
  UI offers "Refresh and publish".
- Unpublish marks the publication `unpublished` and calls the service
  `DELETE`. The local viz page and run history are untouched.
- Publish status is shown in the Page view with a link to `remote_url`.

---

## 12. Model-Driven Viz Page Builder

The builder is the only place the model is involved. It is a separate flow, not
a discussion. It authors and iterates on the three artifacts.

### 12.1 Builder flow

```
User opens Viz Page Builder
  → selects a data source and enters a prompt
  → Builder calls the LLM with:
      - the data source schema
      - the user's prompt
      - the current bundle (when editing)
      - the builder tool schema and the rules prompt
  → LLM explores with query_database (read-only)
  → LLM writes each artifact with dedicated tools:
        write_sql     → the SQL artifact
        write_html    → the HTML artifact
        write_yaml    → the YAML artifact
  → Builder validates the bundle
  → Builder runs the preview (VizPageRunner) through the read-only path
  → If the preview fails, Builder returns the error to the LLM and asks for a
      targeted correction (up to N repair attempts)
  → Builder shows the preview (Chart + Page view) and the artifacts
  → User saves; the viz page is stored as a first-class viz page row
  → User may publish
```

### 12.2 Builder tools

The builder uses dedicated tools so the model cannot write a conversation
message and cannot execute a write statement.

| Tool | Purpose | Required arguments |
|---|---|---|
| `introspect_schema` | List tables/columns (read-only). | `filter` (optional), `reasoning` |
| `query_database` | Read-only exploration/validation query. | `sql`, `reasoning` |
| `write_sql` | Set/replace the SQL artifact. | `sql` |
| `write_html` | Set/replace the HTML artifact. | `html` |
| `write_yaml` | Set/replace the YAML artifact. | `yaml` |
| `validate_bundle` | Validate the three artifacts together. | — |
| `preview_vizpage` | Assemble and run a preview (no save). | `parameters` (optional) |
| `save_vizpage` | Persist the viz page. | `name` (optional override) |
| `publish_vizpage` | Publish the saved viz page. | `mode`, `visibility` |
| `finish_vizpage` | Return the final bundle + a short summary. | `summary` |

Rules:

- `write_sql` is rejected if the SQL fails `ValidateReadOnlySQL`, is not a
  single statement per query, uses an unknown placeholder, or does not match a
  declared query name.
- `write_html` is accepted as-is but is stored, not executed, until preview. It
  must be a complete document containing `<html>` and at least one `<script>`
  block; the validator checks structure, size limits, and that it does not
  reference library URLs directly (only via YAML `libraries`).
- `write_yaml` is rejected if it fails schema validation, names an unknown
  library, or binds parameters that do not match the SQL.
- The model never gets a tool that executes the HTML. Only `preview_vizpage`
  renders it, inside the sandbox.
- `publish_vizpage` requires a saved viz page and is the only network-facing tool;
  it requires explicit user confirmation in the UI.

### 12.3 Builder prompt structure

Two zones, mirroring the discussion prompt:

- **Zone A — user intent:** the request, optional description, chosen data
  source, optional current bundle (edit mode).
- **Zone B — operational rules (never overridden by a custom prompt):**
  - "You are building a saved viz page, not a chat answer."
  - "Do not include a conversation transcript. Do not call `respond_to_user`."
  - "Return the three artifacts with `write_sql`, `write_html`, `write_yaml`."
  - "The SQL is read-only `SELECT`/`WITH` only. One named query per
    `-- yourql:query <name>` marker. Prefer ONE query that serves all charts."
  - "The HTML is a single, complete HTML+CSS+JS file. Include everything:
    markup, styles, and script. No external `<script src>` or `<link href>` —
    declare libraries in YAML instead."
  - "Read data from `window.YourQLVizPage.queries[name]`, using the `index` map,
    after awaiting `window.YourQLVizPage.ready`."
  - "The YAML must declare every library the HTML uses, by registry id and
    version. Available ids: `<registry list>`."
  - "Declare parameters in YAML and use `:name` placeholders in SQL."
  - "If the user asks for a table rather than a chart, render the table in the
    HTML. If the user asks for a parameter, declare it in YAML."
  - "After writing the artifacts, call `preview_vizpage` and fix errors."

### 12.4 Validation and repair

`pkg/vizpages/validate.go` checks:

1. YAML parses and matches the schema (Appendix B).
2. `version == 1`; `name` non-empty; `data_source_id` exists and is active.
3. `vizpage.sql` parses into named queries; every marker is declared; every
   declared query has a statement.
4. Every query is a single statement starting with `SELECT`/`WITH` and passes
   `ValidateReadOnlySQL`.
5. Placeholders and declared parameters match exactly; types valid.
6. Every `libraries[].id` is in the registry; versions are pinned.
7. The HTML is a complete document, within size limits, and does not hardcode
   external script/link URLs.
8. `render.height` and `refresh` are within bounds.

On failure the builder returns a structured error to the LLM (with the failing
artifact and field) and allows a repair attempt. Default maximum: 3 attempts
per failure. After that the user sees the error and can edit the artifact
manually.

### 12.5 Preview

The preview runs the same `VizPageRunner` as a saved viz page: same validation,
same parameter binding, same single choke point, same sandbox. It is not saved
until the user saves. It is recorded as a `trigger = "builder"` run (with
`viz_page_id = 0` or a temporary row) and is cancellable. The preview returns the
assembled document plus the payload so the Builder can show both components.

### 12.6 Editing

Editing starts from the current bundle. The user can ask to change any artifact
("add a month filter", "switch to a line chart", "rename the viz page"). The
builder rewrites the affected artifacts and re-validates. Saving bumps
`viz_pages.version`, rewrites the derived columns, and recomputes `bundle_hash`.
The previous spec is preserved via the run history and `version`.

---

## 13. Security

### 13.1 Read-only

- Every viz page query is validated by `engine.ValidateReadOnlySQL` before and
  after parameter binding.
- The viz page runner uses `executeSQLWithParams` (the existing choke point) with
  `isExploration = false`.
- The runner never calls `db.Query`, `sql.Open`, or a driver's `NativeQuerier`
  directly.
- The builder's `query_database` uses the same read-only path.
- Stacked statements are rejected.

### 13.2 Untrusted HTML

- The HTML artifact is rendered only in an iframe with `sandbox="allow-scripts"`
  and never `allow-same-origin`.
- No app DOM access, no Wails runtime access, no database access.
- Communication is `postMessage` only, validated by source window and a
  per-render nonce.
- No network: libraries are inlined; no `<script src>`/`<link href>` leaves the
  origin; the frame's CSP blocks `connect-src`.
- The app never `eval`s the HTML and never injects it into the app DOM.
- The Page view (data tables, SQL, metadata) is engine-rendered and always
  available even if the HTML is hostile or broken.

### 13.3 Parameter injection

- Parameters are bound, never interpolated.
- Types are validated; unknown placeholders and unused declarations are
  rejected.
- A parameter value is a value, not a SQL fragment.

### 13.4 Asset integrity and allowlist

- Only registry libraries are resolvable; the HTML cannot name arbitrary URLs.
- Fetched assets are verified against their SRI hash and cached.
- The registry is curated and reviewed; a library is added by a code change,
  not by a viz page.

### 13.5 Credentials

- Viz Pages store only `data_source_id`, never host/user/password.
- The bundle contains no credentials; snapshot data contains viz page data only.
- The web token lives in `app_settings` and is never logged, exported, or
  bundled.
- Error messages use the existing sanitizers and never include credentials or
  raw stack traces.

### 13.6 No write to the data source

- Viz Page refresh is a read of the data source and a write to the app's own
  database (`viz_pages`, `viz_page_runs`, `viz_page_publications`).
- Deletion is a soft delete of the app's own viz page row, never a delete or
  change to the data source.
- Live publish sends SQL only to the web service; it never grants write access.

---

## 14. Export, Print, and Headless

### 14.1 Export formats

| Format | Scope | Notes |
|---|---|---|
| Self-contained HTML | Viz Page | Libraries + data inlined. Opens offline in any browser. |
| Bundle (zip) | Viz Page | `vizpage.yaml` + `vizpage.sql` + `vizpage.html` + assets + optional data. |
| Markdown | Viz Page | Metadata + data tables + SQL + library list. |
| CSV | Viz Page | One CSV per named query, zipped for multi-query. |
| PNG | Viz Page | Sandboxed frame `toDataURL` (via bounded `postMessage`), or table PNG fallback. |
| Print | Viz Page | Print-optimized Page view; charts rendered before print. |

### 14.2 Self-contained HTML export

The exporter reuses the assembler with `AssembleOptions{InlineAssets: true,
InlineData: true}` and the last successful payload, producing one HTML file that
renders the viz page offline. It includes the SQL in a collapsible block and a
"Generated by YourQL" footer. It contains no credentials and no token.

### 14.3 Print

`ExportVizPagePDF` uses `runtime.WindowPrint` (the same mechanism as the existing
conversation PDF export). Printing uses the Page view plus the Chart (if
ready). The sandbox's `onReady`/`yourql:ready` is awaited or times out before
the print dialog opens. Print hides refresh controls and parameter inputs,
forces a light theme, and avoids page breaks inside panels.

### 14.4 Headless mode

The headless server (`runHeadless`) gains Viz Page endpoints, all read-only
and LLM-free:

| Method + path | Purpose |
|---|---|
| `GET /api/vizpages` | List viz pages. |
| `GET /api/vizpages/{id}` | Viz Page metadata + artifacts (read-only). |
| `POST /api/vizpages/{id}/refresh` | Run the viz page with parameters. |
| `GET /api/vizpages/{id}/result` | Last run payload. |
| `GET /api/vizpages/{id}/document` | Assembled HTML document. |
| `GET /api/vizpages/{id}/bundle` | Download the bundle zip. |
| `GET /api/assets` | List the resolved asset registry. |

All endpoints use the same `VizPageService`, `VizPageRunner`, and asset registry.
They do not call an LLM. They are read-only against data sources. The headless
API binds to localhost only and is not a public internet service.

### 14.5 Scheduling

The app does not install a background daemon. "Interval" refresh is active only
while the app is open. The Viz Page tab starts a timer when open and stops it
when closed. For scheduled refresh, use the headless API or the web
service's live mode with an external scheduler.

---

## 15. Risk Assessment

### 15.1 Change

Add a Viz Page subsystem whose viz page unit is a three-artifact bundle (SQL +
HTML + YAML), an engine that combines them and renders the HTML in a sandboxed
frame, a Viz Page tab with a Chart and a Page view, a builder that authors all
three artifacts, an asset registry for libraries, and a publish path to the
YourQL online service.

### 15.2 Fundamental goal impact

- **Answer accuracy.** A refresh executes the exact stored SQL and renders the
exact stored HTML. The result is deterministic and repeatable. The model's
influence is confined to the build step. This is stronger than the discussion
path, where the model can produce different SQL on every refresh. The Viz Page
view guarantees the data is always visible even when the HTML is wrong.
- **Answer delivery.** Refresh is a single combine pipeline with a clear failure
boundary. The Viz Page tab is isolated from the conversation path. A failed
viz page does not block a conversation, and a failed chart does not block the
data.
- **Safety.** The read-only invariant is preserved at the existing choke point.
Parameters are bound, not interpolated. The HTML is untrusted code and is run
in a no-same-origin, no-network sandbox. Libraries are allowlisted and verified
by hash. No credentials enter a bundle.
- **Data integrity.** No data source writes. App-database writes are confined to
viz page rows, runs, assets, and publications. Migrations are additive and
idempotent.
- **User trust.** The SQL, the libraries, the data, and the run history are all
visible. Publishing is explicit and shows its status and URL. Refresh never
calls an LLM.
- **Regression risk.** New tables and views only. The conversation chart path,
the engine interfaces, and existing migrations are unchanged.

### 15.3 The one genuinely new risk

The previous design forbade arbitrary JavaScript by construction. This design
runs model-authored JavaScript. That is a deliberate trade: flexibility and
"any free visualization library" require running the viz page's code. It is
mitigated by the sandbox, not eliminated:

| Failure mode | Mitigation |
|---|---|
| HTML exfiltrates data to the network. | No network in the frame; libraries inlined; CSP blocks `connect-src`/`img-src` off-origin. |
| HTML reads the app DOM or Wails runtime. | `allow-scripts` without `allow-same-origin`; opaque origin; no parent access. |
| HTML navigates or pops up. | No `allow-top-navigation`, `allow-popups`, or `allow-modals`. |
| HTML hangs or loops forever. | Frame is killed/recreated on refresh and on tab close; render is bounded by a watchdog that tears down the iframe. |
| HTML renders misleading content. | The engine-rendered Page view (data + SQL) is always shown beside the Chart. |
| Bundled library is compromised. | Allowlist + pinned version + SRI verification + local cache; no arbitrary URLs. |
| Publish leaks credentials. | Bundle contains artifacts/data only; token stays in app settings; snapshot mode never sends SQL. |
| Live publish runs SQL server-side. | The web service applies the same read-only validation; live mode requires an explicitly mapped server-side source and fails closed. |

### 15.4 Decision

**Proceed with the design.** The three-artifact model is the only design that
satisfies the stated requirements: one complete HTML+CSS+JS file per viz page,
arbitrary visualization libraries, a chart and a viz page view, and a portable
bundle for the online service. The added risk — running model-authored code —
is contained by an opaque-origin, no-network sandbox and by an always-present
engine-rendered Page view. The read-only invariant is unchanged and enforced
at the existing choke point. The main engineering risk is the assembler and the
sandbox bridge; the mitigation is to test them directly and to keep the Viz Page
view independent of the HTML.

---

## 16. Testing

### 16.1 Unit tests

- `pkg/vizpages/sqlparse_test.go`: marker splitting; default `main`; duplicate
  names; empty queries; comments preserved.
- `pkg/vizpages/validate_test.go`: schema; unknown library; query/parameter
  mismatch; non-read-only SQL; oversized HTML; external `<script src>` in HTML.
- `pkg/vizpages/bind_test.go`: `:name` → placeholders; ordering; type
  validation; unknown/missing params; injection strings remain values.
- `pkg/vizpages/payload_test.go`: named results; `index` maps; empty results;
  truncation flag; scalar coercion.
- `pkg/vizpages/assemble_test.go`: libraries inlined before viz page scripts;
  bridge present; theme attribute; data injection; no external URLs.
- `pkg/vizpages/runner_test.go`: fake executor success/error; store create/update;
  cancellation; single-execution guarantees.
- `pkg/services/vizpages_test.go`: CRUD; refresh with real SQLite; parameters;
  read-only violation; query error; a multi-query page where one query fails.
- `pkg/services/vizpage_assets_test.go`: registry lookup; SRI verify; cache hit;
  unknown id; offline behavior with a pre-populated cache.
- `pkg/services/vizpage_publish_test.go`: bundle build determinism; snapshot
  requires a run; idempotent republish; auth header; failure recording.
- `pkg/services/vizpage_builder_test.go`: artifact tools; validation errors;
  repair; preview; no save from preview.

### 16.2 Integration tests

- Create a viz page, refresh it, verify the run row, payload, and assembled
  document.
- Refresh with a parameter that is an injection string; the injection must not
  execute.
- Refresh with a read-only violation; the query must not reach the driver.
- Refresh with a missing library; the Page view renders and the chart shows an
  asset error.
- Refresh a multi-query viz page where the second query fails; the first
  query's data still renders.
- Publish in snapshot mode and verify the zip contents and hash; publish with no
  run fails closed.

### 16.3 Frontend tests

- `VizPageSandbox`: renders in `allow-scripts`; rejects messages from the wrong
  source or nonce; tears down on unmount.
- `VizPageChart`: shows an error banner on frame error; keeps the last document.
- `VizPageDocument`: renders tables for every query; shows SQL and libraries;
  renders when the HTML is invalid.
- `VizPageTab`: switches Chart/Viz Page; honors `render.entry`; parameter changes
  mark dirty.
- `Builder`: artifact tools update the preview; invalid bundle shows the error.

### 16.4 Security tests

- No viz page can write to a data source.
- A malicious HTML that tries `fetch`, `XMLHttpRequest`, `window.parent`, or
  `top.location` is blocked by the sandbox/CSP.
- No parameter value is interpolated into SQL.
- No bundle or export contains a credential or token.
- Library assets are SRI-verified; a tampered asset is rejected.
- Errors are sanitized.

### 16.5 Multi-database tests

SQLite, PostgreSQL (pgx), MySQL (go-sql-driver), SQL Server (parameter syntax),
and one native driver (BigQuery or Google Sheets) for the parameterized path.

---

## 17. Implementation Plan

### 17.1 Phase 1 — Bundle model and persistence

- `pkg/models/vizpage.go`; viz page tables in `pkg/models/database.go`.
- `pkg/vizpages/bundle.go`, `sqlparse.go`, `validate.go`, `bind.go`,
  `payload.go`.
- `pkg/vizpages/runner.go` over `Executor`/`Store` interfaces.
- `pkg/services/vizpages.go`: CRUD, `RefreshVizPage`, `executeSQLWithParams`.
- Tests: `sqlparse`, `validate`, `bind`, `payload`, `runner`, `vizpages`.

### 17.2 Phase 2 — Assemble and render

- `pkg/vizpages/assemble.go`.
- `pkg/services/vizpage_assets.go` + curated registry + cache.
- `frontend/src/components/vizpages/VizPageSandbox.svelte`,
  `VizPageChart.svelte`, `VizPageDocument.svelte`.
- `frontend/src/VizPageTab.svelte`; `app.go` bindings; run events; `vizpageBridge.js`.

### 17.3 Phase 3 — Builder

- `pkg/vizpages/builder.go`; `pkg/services/vizpage_builder.go`.
- `frontend/src/components/vizpages/VizPageBuilder.svelte`.
- Builder bindings and artifact events; validation and repair tests.

### 17.4 Phase 4 — Publish

- `pkg/services/vizpage_publish.go`; `BuildVizPageBundle`, `PublishVizPage`,
  `UnpublishVizPage`.
- Settings for `yourql_web_url` and `yourql_web_api_token`.
- Publish bindings and events; publish UI in the Page view.
- Tests: bundle determinism, idempotency, failure paths.

### 17.5 Phase 5 — Export, print, headless

- `pkg/services/vizpage_export.go` (self-contained HTML, Markdown, CSV, PNG).
- `ExportVizPagePDF`; print-optimized Page view.
- Headless Viz Page endpoints.
- Multi-visualization support: several queries and several charts rendered from
  one viz page artifact.

### 17.6 Phase 6 — Polish

- `on_open`/`interval` refresh; pinning, archiving, search, empty states.
- Run history, bundle hash display, library/license display.
- Accessibility: Page view tables, frame `title`, `aria-live` errors.
- Dark/light theme checks; renderer error watchdog tuning.

### 17.7 Estimated effort

| Area | New code | Modified code |
|---|---|---|
| Go models | ~350 lines | ~40 lines |
| Go pure viz page package | ~900 lines | 0 |
| Go services (incl. assets, publish) | ~900 lines | ~120 lines |
| Go tests | ~700 lines | 0 |
| Frontend Viz Page tab + sandbox | ~600 lines | ~80 lines |
| Frontend builder + list | ~700 lines | ~80 lines |
| Frontend tests | ~300 lines | 0 |
| Total | ~4,450 lines | ~320 lines |

Implement in phases with a review after each. Phase 1 is pure backend plus the
bundle parser; Phase 2 proves the sandbox and the combine pipeline; Phase 3 adds
the builder; Phase 4 adds publish.

---

## 18. Backward Compatibility

- No existing table, column, conversation, or message changes.
- The conversation chart path (`VizChart.svelte`, `metadata.chart_config`) is
  unchanged.
- The `AGENT_READ_FIRST.md` read-only invariant is unchanged; the parameterized
  execution path shares the same choke point.
- `pkg/engine` interfaces are unchanged; `pkg/vizpages` is additive.
- `app.go` bindings are extended, not replaced.
- `App.svelte` gains a "Viz Pages" sidebar item; existing views remain.
- Migrations are additive; an existing database upgrades with no data loss.
- A user who never opens Viz Pages never pays for the feature beyond the inert
  table creation.
- The earlier JSON-`VizPageSpec` design was never shipped, so there is no stored
  data to migrate.

---

## 19. Open Questions

1. **Vendored vs. fetched libraries.** Ship vendored copies of the initial
   nine libraries (larger binary, fully offline) or fetch-and-cache on first
   use (smaller binary, needs one network call)? Recommendation: a small
   vendored default set (Chart.js, D3) and fetch-and-cache for the rest, with
   an explicit "fully offline" mode that downloads all allowlisted libraries.
2. **Sandbox message transport.** `postMessage` only, or also allow the
   synchronous `window.YourQLVizPage` global injected inline? Recommendation:
   inject the global for `ready`/helpers but deliver data via `postMessage` so
   the nonce can be validated; document `ready` as the only contract.
3. **HTML size limit.** What is the maximum HTML artifact size? Recommendation:
   512 KB stored, with a warning above 256 KB.
4. **Asset fetch policy.** May the app fetch a library without asking? The
   recommendation is to fetch only with user consent the first time, and offer
   a "Manage viz page assets" settings page.
5. **Live publish mapping.** How does a publisher map a local `data_source_id`
   to a server-side source? Options: explicit mapping UI, or a server-side
   credential the user configures in the web app. Recommendation: explicit
   mapping, defaulting to snapshot.
6. **Composition of pages.** Should one Viz Page be able to embed another Viz
   Page (a page-of-pages), or is that out of scope? Recommendation: out of
   scope for v1. A single viz page can already contain many visualizations, and
   embedding adds permission and refresh-ordering complexity.
7. **Page view richness.** Should the Page view render the viz page's own
   tables when the HTML includes them, or always use the engine table?
   Recommendation: always engine-render the data table for trust; the HTML may
   render its own additional presentation.
8. **Package name.** `pkg/vizpages` imports `pkg/engine`; confirm no import cycle
   with `pkg/services` (services imports both). Confirmed by the dependency
   direction in §5.3.

---

## Appendix A — Complete Example Viz Page

### A.1 vizpage.yaml

```yaml
version: 1
name: Monthly revenue by region
description: Stacked revenue by region for the last 12 months.
tags: [finance, revenue]
data_source_id: 1

queries:
  - name: revenue_by_region
    parameters:
      - { name: start_month, type: string, label: Start month, default: "2025-01", required: true }

parameters:
  - { name: start_month, type: string, label: Start month, default: "2025-01", required: true }

libraries:
  - id: chart.js
    version: "4.5.1"
    global: Chart
    url: https://cdn.jsdelivr.net/npm/chart.js@4.5.1/dist/chart.umd.min.js
    integrity: sha384-<hash>

render:
  height: 480
  theme: auto
  entry: chart

refresh:
  mode: manual
  interval_seconds: 0

publish:
  slug: monthly-revenue-by-region
  visibility: private
  mode: snapshot
```

### A.2 vizpage.sql

```sql
-- yourql:query revenue_by_region
SELECT region, month, SUM(amount) AS revenue
FROM orders
WHERE month >= :start_month
GROUP BY region, month
ORDER BY month;
```

### A.3 vizpage.html

```html
<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width, initial-scale=1" />
<title>Monthly revenue by region</title>
<style>
  :root { color-scheme: light dark; }
  html[data-theme="dark"] { color-scheme: dark; }
  body { margin: 0; font-family: system-ui, sans-serif; background: transparent; color: inherit; }
  #chart { width: 100%; height: 420px; }
  .error { color: #b00020; font-size: 14px; padding: 16px; }
</style>
</head>
<body>
  <div id="chart" role="img" aria-label="Monthly revenue by region"></div>
  <p class="error" id="error" hidden></p>

  <script>
    window.YourQLVizPage.ready.then(function (payload) {
      var q = payload.queries["revenue_by_region"];
      var i = q.index;
      var regions = [], months = [];
      q.rows.forEach(function (r) {
        if (regions.indexOf(r[i.region]) < 0) regions.push(r[i.region]);
        if (months.indexOf(r[i.month]) < 0) months.push(r[i.month]);
      });
      months.sort();
      var datasets = regions.map(function (region, idx) {
        return {
          label: region,
          data: months.map(function (m) {
            var row = q.rows.find(function (r) { return r[i.region] === region && r[i.month] === m; });
            return row ? Number(row[i.revenue]) : 0;
          })
        };
      });
      new Chart(document.getElementById("chart"), {
        type: "bar",
        data: { labels: months, datasets: datasets },
        options: {
          responsive: true,
          maintainAspectRatio: false,
          plugins: { legend: { position: "bottom" } },
          scales: { x: { stacked: true }, y: { stacked: true } }
        }
      });
    }).catch(function (err) {
      var el = document.getElementById("error");
      el.hidden = false;
      el.textContent = "Chart failed to render: " + err;
    });
  </script>
</body>
</html>
```

### A.4 Using a second library (D3)

A viz page may declare several libraries and use each for a different figure:

```yaml
libraries:
  - { id: d3, version: "7.9.0", global: d3, url: https://cdn.jsdelivr.net/npm/d3@7.9.0/dist/d3.min.js, integrity: sha384-<hash> }
  - { id: chart.js, version: "4.5.1", global: Chart, url: https://cdn.jsdelivr.net/npm/chart.js@4.5.1/dist/chart.umd.min.js, integrity: sha384-<hash> }
```

The HTML uses `d3.select(...)` for one figure and `new Chart(...)` for another.
Both scripts are inlined by the assembler before the viz page script runs.

---

## Appendix B — YAML Manifest Schema

```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "$id": "https://yourql.app/schemas/vizpage-manifest-v1.json",
  "title": "YourQL Viz Page Manifest (vizpage.yaml)",
  "type": "object",
  "additionalProperties": false,
  "required": ["version", "name", "data_source_id", "queries", "libraries", "render"],
  "properties": {
    "version": { "type": "integer", "const": 1 },
    "name": { "type": "string", "minLength": 1, "maxLength": 200 },
    "description": { "type": "string", "maxLength": 2000 },
    "tags": { "type": "array", "items": { "type": "string", "maxLength": 40 }, "maxItems": 20 },
    "data_source_id": { "type": "integer", "minimum": 1 },
    "queries": {
      "type": "array", "minItems": 1,
      "items": {
        "type": "object", "additionalProperties": false, "required": ["name"],
        "properties": {
          "name": { "type": "string", "pattern": "^[A-Za-z_][A-Za-z0-9_]*$" },
          "description": { "type": "string", "maxLength": 2000 },
          "parameters": { "$ref": "#/$defs/parameters" },
          "max_rows": { "type": "integer", "minimum": 1, "maximum": 10000, "default": 1000 },
          "timeout_seconds": { "type": "integer", "minimum": 1, "maximum": 300, "default": 30 }
        }
      }
    },
    "parameters": { "$ref": "#/$defs/parameters" },
    "libraries": {
      "type": "array",
      "items": {
        "type": "object", "additionalProperties": false, "required": ["id", "version"],
        "properties": {
          "id": { "type": "string", "minLength": 1 },
          "version": { "type": "string", "minLength": 1 },
          "global": { "type": "string" },
          "url": { "type": "string" },
          "integrity": { "type": "string" }
        }
      }
    },
    "render": {
      "type": "object", "additionalProperties": false,
      "properties": {
        "height": { "type": "integer", "minimum": 120, "maximum": 2000, "default": 400 },
        "theme": { "type": "string", "enum": ["auto", "light", "dark"], "default": "auto" },
        "entry": { "type": "string", "enum": ["chart", "viz page"], "default": "chart" }
      }
    },
    "refresh": {
      "type": "object", "additionalProperties": false,
      "properties": {
        "mode": { "type": "string", "enum": ["manual", "on_open", "interval"], "default": "manual" },
        "interval_seconds": { "type": "integer", "minimum": 0, "maximum": 86400, "default": 0 }
      }
    },
    "publish": {
      "type": "object", "additionalProperties": false,
      "properties": {
        "slug": { "type": "string", "pattern": "^[a-z0-9-]+$" },
        "visibility": { "type": "string", "enum": ["private", "unlisted", "public"], "default": "private" },
        "mode": { "type": "string", "enum": ["snapshot", "live"], "default": "snapshot" },
        "enabled": { "type": "boolean" }
      }
    }
  },
  "$defs": {
    "parameters": {
      "type": "array",
      "items": {
        "type": "object", "additionalProperties": false, "required": ["name", "type"],
        "properties": {
          "name": { "type": "string", "pattern": "^[A-Za-z_][A-Za-z0-9_]*$" },
          "type": { "type": "string", "enum": ["string", "number", "boolean", "date", "date_range", "enum"] },
          "label": { "type": "string", "maxLength": 100 },
          "default": { "type": "string" },
          "required": { "type": "boolean" },
          "options": { "type": "array", "items": { "type": "string" } },
          "description": { "type": "string", "maxLength": 2000 }
        }
      }
    }
  }
}
```

> Note: `queries[].max_rows` and `queries[].timeout_seconds` default per query.
> The engine applies the lower of `max_rows` and the data source's configured
> default limit, and truncates (never errors) when a query exceeds it.

---

## Appendix C — Builder Tool Schemas

```json
{
  "type": "function",
  "function": {
    "name": "query_database",
    "description": "Run a read-only SELECT query against the selected data source for exploration and validation. Never use INSERT, UPDATE, DELETE, DROP, ALTER, TRUNCATE, CREATE, MERGE, REPLACE, or any write statement.",
    "parameters": {
      "type": "object",
      "properties": {
        "sql": { "type": "string", "description": "A single read-only SELECT or WITH statement." },
        "reasoning": { "type": "string", "description": "Short reason for this query." }
      },
      "required": ["sql"]
    }
  }
}
```

```json
{
  "type": "function",
  "function": {
    "name": "write_sql",
    "description": "Set the viz page's SQL artifact. One or more read-only queries separated by '-- yourql:query <name>' markers. Prefer a single query that serves all charts. Use :name placeholders for parameters.",
    "parameters": {
      "type": "object",
      "properties": { "sql": { "type": "string" } },
      "required": ["sql"]
    }
  }
}
```

```json
{
  "type": "function",
  "function": {
    "name": "write_html",
    "description": "Set the viz page's HTML artifact. Must be one complete HTML document containing all markup, CSS (<style>), and JavaScript (<script>). Read data from window.YourQLVizPage after awaiting ready. Do not include external <script src> or <link href>; declare libraries in the YAML instead.",
    "parameters": {
      "type": "object",
      "properties": { "html": { "type": "string" } },
      "required": ["html"]
    }
  }
}
```

```json
{
  "type": "function",
  "function": {
    "name": "write_yaml",
    "description": "Set the viz page's YAML manifest: name, description, data_source_id, queries, parameters, libraries, render, refresh, publish. Every library used by the HTML must be declared here by registry id and version.",
    "parameters": {
      "type": "object",
      "properties": { "yaml": { "type": "string" } },
      "required": ["yaml"]
    }
  }
}
```

```json
{
  "type": "function",
  "function": {
    "name": "preview_vizpage",
    "description": "Validate and run a preview of the current three artifacts. Returns validation errors, per-query counts, and any HTML/runtime errors. Does not save.",
    "parameters": {
      "type": "object",
      "properties": {
        "parameters": { "type": "object", "additionalProperties": { "type": "string" } }
      }
    }
  }
}
```

```json
{
  "type": "function",
  "function": {
    "name": "save_vizpage",
    "description": "Persist the current three artifacts as a viz page. Requires a successful validation.",
    "parameters": {
      "type": "object",
      "properties": { "name": { "type": "string" } }
    }
  }
}
```

The builder's prompt must include the full registry id list and the allowed
parameter types. The builder must not invent a library id or a renderer name.

---

## Appendix D — Initial Library Registry

| id | global | license | notes |
|---|---|---|---|
| `chart.js` | `Chart` | MIT | Existing dependency; simplest JSON config. |
| `d3` | `d3` | ISC | Imperative; full SVG control. |
| `echarts` | `echarts` | Apache-2.0 | Rich, large; cache. |
| `vega` | `vega` | BSD-3 | Runtime for Vega specs. |
| `vega-lite` | `vegaLite` | BSD-3 | Declarative JSON. |
| `plotly` | `Plotly` | MIT | 3D/statistical; large. |
| `apexcharts` | `ApexCharts` | MIT | Good for multi-chart pages. |
| `chartist` | `Chartist` | MIT | Lightweight SVG. |
| `observable-plot` | `Plot` | ISC | Declarative. |

The list is data. Adding a library is a registry entry plus a vendored/cached
copy and an SRI hash. The viz page never names a URL directly.

---

## Appendix E — File Change Map

| File | Change |
|---|---|
| `pkg/models/vizpage.go` | New: Viz Page, VizPageRun, VizPageAsset, VizPagePublication, VizPageParameter types. |
| `pkg/models/database.go` | Add viz page tables + indexes; `runMigration("create_viz_pages", …)`. |
| `pkg/vizpages/bundle.go` | New: Bundle, Manifest, Query, Parameter, LibraryRef, RenderSpec, RefreshSpec, PublishSpec. |
| `pkg/vizpages/sqlparse.go` | New: named-query parser. |
| `pkg/vizpages/validate.go` | New: bundle validation. |
| `pkg/vizpages/bind.go` | New: parameter binding. |
| `pkg/vizpages/payload.go` | New: data payload builder. |
| `pkg/vizpages/assemble.go` | New: document assembler (inline assets + bridge + data). |
| `pkg/vizpages/runner.go` | New: pure runner over Executor/Store. |
| `pkg/vizpages/builder.go` | New: builder prompt + tool schemas. |
| `pkg/services/vizpages.go` | New: VizPageService CRUD + refresh. |
| `pkg/services/vizpage_builder.go` | New: LLM-backed builder over the three artifacts. |
| `pkg/services/vizpage_assets.go` | New: asset registry, cache, SRI verification, inlining. |
| `pkg/services/vizpage_publish.go` | New: bundle build + publish to the web service. |
| `pkg/services/vizpage_export.go` | New: self-contained HTML, Markdown, CSV, PNG export. |
| `pkg/services/sql_execution.go` | Modify: add `executeSQLWithParams`/`ExecuteSQLWithParams`; reimplement `executeSQLWithMode` on top of it. |
| `app.go` | Add viz page, builder, asset, publish bindings. |
| `frontend/src/App.svelte` | Add "Viz Pages" sidebar item and views. |
| `frontend/src/VizPagesView.svelte` | New: Viz Pages list. |
| `frontend/src/VizPageTab.svelte` | New: Chart + Page view. |
| `frontend/src/components/vizpages/VizPageSandbox.svelte` | New: sandboxed iframe + bridge. |
| `frontend/src/components/vizpages/VizPageChart.svelte` | New: chart component host. |
| `frontend/src/components/vizpages/VizPageDocument.svelte` | New: viz page view (tables, SQL, metadata). |
| `frontend/src/components/vizpages/VizPageBuilder.svelte` | New: builder dialog. |
| `frontend/src/lib/vizpageBridge.js` | New: parent-side postMessage protocol. |
| `frontend/package.json` | No new library dependency required (libraries are runtime assets, not build deps). |

---

## Appendix F — Summary of Decisions

| Decision | Choice | Reason |
|---|---|---|
| Viz Page unit | SQL + HTML + YAML bundle | Matches the requirement; portable and publishable. |
| Metadata | YAML, canonical | Human-readable manifest; parsed form indexed for speed. |
| Presentation | One complete HTML+CSS+JS file | "All code for the viz page" in one file; any library. |
| Libraries | Declared in YAML, resolved by registry, inlined | Offline, allowlisted, verifiable; no arbitrary URLs. |
| Rendering | Sandboxed iframe (`allow-scripts`, no same-origin) | Untrusted model-authored code without app access. |
| Data delivery | `postMessage` + `window.YourQLVizPage` with `ready` | Safe, async, library-agnostic. |
| Queries | Multiple supported, single preferred | One query can drive many charts; fewer round-trips. |
| SQL execution | `executeSQLWithParams` on the existing choke point | Preserves the read-only invariant; adds parameters. |
| Refresh | SQL + HTML only, no LLM | Deterministic and repeatable. |
| Viz Page tab | Chart + Page view, both primary | Chart is the visualization; Page view is the guarantee. |
| Builder | LLM authors all three artifacts with dedicated tools | Model can build/repair each artifact independently. |
| Publish | Bundle zip; snapshot default, live optional | Portable; safe by default; no credentials in bundles. |
| Fallback | Engine-rendered Page view | Graceful degradation even for hostile/broken HTML. |

---

*End of VIZ_PAGES.md.*
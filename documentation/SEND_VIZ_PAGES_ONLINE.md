# Sending Viz Pages to YourQL Online — Payload Specification

**Audience:** the YourQL Online team (`/Users/bflbarlow/Laravel/YourQL`).
**Status:** proposal / interface spec. The *"what"* (the bytes we send) is fixed and
described below. The *"how you receive it"* is now the Online receive spec
(`YOURQL_ONLINE_RECEIVE_SPEC.md`), which is the contract of record for the wire;
§9 below is aligned to it.

**Object & namespace:** the object is a **Viz Page** and the wire namespace is
**`/api/v1/vizpages`**; YourQL Online treats this as authoritative (receive spec R1).
**Source of truth:** the desktop app (`/Users/bflbarlow/Wails/YourQL`), package
`pkg/vizpages` + `pkg/services/vizpage_export.go`.

---

## 1. Goal

A **Viz Page** is three artifacts — a YAML manifest, one or more named SQL queries,
and a self-contained HTML document — plus a **data payload** (the result rows). The
desktop app can already render this offline. This document specifies exactly what
needs to cross the wire so the **same page runs online**, with no desktop app
present, and so that we can keep both renderers in lock-step.

There are **two delivery units**, but Online ingests **only one**: the bundle zip,
which carries the pre-assembled `document.html` alongside the three source
artifacts. Online stores that document **verbatim** and serves it; it does **not**
re-assemble Unit A for snapshot (receive spec R3).

| Unit | Produced by | Size (page 3 example) | Contains data? | How Online uses it |
|---|---|---|---|---|
| **A. Single-file HTML** | `ExportVizPageHTML(id)` | 408,487 bytes | **Yes, baked in** | Carried **inside** the bundle as `document.html`; stored verbatim and served. Never uploaded separately. |
| **B. Bundle zip** | `BuildVizPageBundle(id, includeData)` | ~120 KB | Optional (`data.json`) + `document.html` | The **canonical upload** to `POST /api/v1/vizpages`. Source artifacts + integrity + the assembled document. |

Everything below is byte-accurate. The examples are from the real
**"Customer Profile Report"** (viz page id 3, `bundle_hash =
sha256:f1776640b897eb746a3d7272fc0e9e9151dd996e63e4c244146c68f7e8100882`).

---

## 2. TL;DR — what is needed to make the file runnable online

If you only read one section, read this.

1. **Serve the single-file HTML as-is.** It is fully self-contained: the bridge
   runtime, the charting library (inlined), the styles, the page logic, and the
   data are all inside the one `.html` file. No network, no CDN, no external
   files. `Content-Type: text/html; charset=utf-8`.
2. **Do not strip inline `<script>` / `<style>`.** The document *is* inline
   scripts. If you add a `Content-Security-Policy`, it must permit them
   (e.g. `'unsafe-inline'`, or hash every inline block — see §7.3).
3. **If you embed it in an iframe, use `sandbox="allow-scripts"` and nothing
   else** — in particular **not** `allow-same-origin`. That matches the desktop
   sandbox and is what makes untrusted model-authored HTML safe.
4. **The data contract is `window.YourQLVizPage`** (§5). The page reads
   `window.YourQLVizPage.queries[name].rows`. If you re-render, produce the same
   object shape and either bake it in or push it with `window.__yourqlApply(payload)`.
5. **Snapshot mode sends data, not credentials.** A bundle carries only an
   integer `data_source_id`. It never carries a DSN, host, user, password, or
   token. Live mode (server re-runs SQL) is opt-in and requires *you* to hold a
   matching read-only data source.

---

## 3. Unit A — the single-file HTML document

`GET /api/vizpages/{id}/document` (headless) / `ExportVizPageHTML(id)` (Go) returns
one complete HTML document. It is what the **"Single-file HTML"** export button in
the Details view saves.

### 3.1 Annotated structure

```html
<!DOCTYPE html>
<html lang="en" data-theme="light">          <!-- data-theme = resolved light|dark -->
<head>
<script data-yourql-bridge="1">               <!-- INJECTED #1: the runtime bridge -->
  (function () {
    var NONCE = "";                           // export doc: empty (see §5.4)
    var api = { version, ready, table(), rows(), column(), onFilters(), ... };
    window.YourQLVizPage = api;
    window.__yourqlApply = apply;             // define the data sink
    ...                                       // error + postMessage listeners
    __yourqlApply({ ...payload... });         // INJECTED #2: the data, baked in
  })();
</script>
<script data-yourql-lib="chart.js">           <!-- INJECTED #3: library, inlined verbatim -->
  /*! Chart.js v4.5.1 ... */
</script>
<!-- The page's ORIGINAL head follows, untouched: -->
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width, initial-scale=1" />
<title>Customer Profile Report</title>
<style> ... the page's own CSS ... </style>
</head>
<body>
  <div class="wrap"> ... the page's markup ... </div>
  <script>                                     <!-- the page's own logic -->
    (function () {
      var P = window.YourQLVizPage;
      if (!P) { document.getElementById('meta').textContent = 'Viz runtime unavailable.'; return; }
      P.ready.then(function () {
        var Q = P.queries || {};
        var cq = Q['customers'];               // rows + index, exactly as in §5
        ...
      });
    })();
  </script>
</body>
<!-- INJECTED #4 (export only): SQL disclosure + attribution -->
<details><summary>Show SQL</summary><pre><code> ...escaped SQL... </code></pre></details>
<footer>Generated by YourQL</footer>
</html>
```

### 3.2 Injection points (important for re-assembly)

- The bridge + libraries are injected **immediately after `<head>`** (or after
  `<html>`, or prepended if there is no `<head>`). The bridge comes **first** so
  its `window.onerror` handler also catches errors thrown by the library and the
  page.
- `data-theme` is set on the `<html>` element.
- The SQL `<details>` block and the footer are injected **just before `</body>`**.
- Everything the page author wrote is preserved verbatim.

### 3.3 Guarantees

- **Zero external references.** No `http(s)://`, no `//cdn`, no `@import`. You can
  serve it from `file://`, a CDN, or an S3 bucket with no outbound network.
- **Deterministic.** For identical artifacts + data the document is byte-stable.
- **One file.** Charts, styles, logic, and data are all inline. (Page 3: one
  408 KB file that renders the full report with no fetches.)

### 3.4 What "runnable online" means for Unit A

You need essentially **nothing** but static serving. The document renders itself.
If you want it to live-update or re-filter server-side, see §5.4 and §6.

---

## 4. Unit B — the bundle zip

`GET /api/vizpages/{id}/bundle?data=1` (headless) / `BuildVizPageBundle(id, true)`
(Go) returns a **deterministic** zip.

```
<slug>/
├── vizpage.yaml     # normalized manifest (canonical, engine-injected fields)
├── vizpage.sql      # named SQL queries
├── vizpage.html     # the page's HTML (WITHOUT bridge/libraries — the source artifact)
├── manifest.json    # machine-readable: hash, query names, library manifest, params
├── assets/          # resolved library files, named by sha256
│   └── <sha256>.js
├── document.html    # the pre-assembled single-file doc (snapshot; carries data)
└── data.json        # OPTIONAL: the last run's payload (includeData=true)
```

Real listing for page 3 (`data=1`):

```
     1700  1969-12-31 18:00  customer-profile-report/vizpage.yaml
     4150  1969-12-31 18:00  customer-profile-report/vizpage.sql
    33973  1969-12-31 18:00  customer-profile-report/vizpage.html
     2062  1969-12-31 18:00  customer-profile-report/manifest.json
   208522  1969-12-31 18:00  customer-profile-report/assets/48444a82....js
   408487  1969-12-31 18:00  customer-profile-report/document.html
   156219  1969-12-31 18:00  customer-profile-report/data.json
```

- All entries use a fixed mod time — **Unix epoch 0 in UTC** (a `unzip` listing
  may render it in local time, e.g. `1969-12-31 18:00` in a `-06:00` zone) — and
  sha256-named assets, so the zip is **byte-identical for identical artifacts**.
  One caveat: `manifest.json.created_at` is derived from the page's `updated_at`
  and is **outside** the hashed bytes, so a rebuild after a page edit yields a new
  zip (and a new `bundle_hash`) by design. Republishing the *same* `bundle_hash`
  is idempotent.
- The slug is `publish.slug`, or a slugified page name if unset.
- `data.json` is the **exact** payload from §5.1 (the same object baked into the
  single-file export). It is present only when `includeData` is true **and a
  *current* successful run exists**.
- `document.html` is the pre-assembled single-file document, **byte-identical to
  `ExportVizPageHTML`**. It is emitted under the **same gate** as `data.json`: a
  `data.json` present ⟺ a `document.html` present. A "source-only" bundle
  (`includeData=false`) carries **neither** — otherwise it would leak the baked
  rows.
- **Staleness.** A run whose `bundle_hash` no longer matches the page's current
  artifacts (the report was edited after the last run) is treated as *no current
  data*: both members are omitted. A snapshot publish of such a page therefore
  produces a data-less bundle, which Online rejects (`422 bundle_incomplete`,
  receive spec §5 step 8) rather than serving stale rows — the user is told to
  re-run first.

### 4.1 `manifest.json` schema

```json
{
  "schema": "yourql.vizpage.bundle/1",
  "bundle_hash": "sha256:f1776640b897eb746a3d7272fc0e9e9151dd996e63e4c244146c68f7e8100882",
  "name": "Customer Profile Report",
  "description": "…",
  "data_source_id": 1,
  "query_names": ["customers", "orders", "productlines", "products", "payments"],
  "libraries": [
    {
      "id": "chart.js",
      "version": "4.5.1",
      "kind": "js",
      "global": "Chart",
      "integrity": "sha384-jb8JQMbMoBUzgWatfe6COACi2ljcDdZQ2OxczGA3bGNeWe+6DChMTBJemed7ZnvJ",
      "license": "MIT",
      "sha256": "48444a82d4edcb5bec0f1965faacdde18d9c17db3063d042abada2f705c9f54a",
      "file": "assets/48444a82d4edcb5bec0f1965faacdde18d9c17db3063d042abada2f705c9f54a.js"
    }
  ],
  "parameters": null,
  "render":   { "height": 400, "theme": "auto", "entry": "page" },
  "refresh":  { "mode": "manual", "interval_seconds": 0 },
  "engine": "YourQL",
  "created_at": "2026-12-09T02:21:52Z"
}
```

| Field | Meaning |
|---|---|
| `schema` | Bundle schema id. Currently the only value: `yourql.vizpage.bundle/1`. |
| `bundle_hash` | `sha256:` + SHA-256 over the three artifacts in fixed order **yaml ‖ 0x00 ‖ sql ‖ 0x00 ‖ html**, prefixed with the literal `yourql-vizpage-v1\x00`. Use it as your idempotency key. |
| `data_source_id` | **Integer only.** No connection details, ever. |
| `query_names` | Names parsed from the SQL markers; the keys you will find in the payload. |
| `libraries[]` | One entry per declared library: `id`, pinned `version`, `kind` (`js`/`css`), `global` (the `window` name it defines), SRI `integrity`, `license`, `sha256` of the file, and `file` (its path inside the zip). |
| `parameters` | Page-level parameter schema (may be `null`). See §4.2. |
| `render` | `height` (px, a **minimum**, not a fixed size), `theme` (`auto`/`light`/`dark`), `entry` (`chart`/`page`; the desktop **ignores** this and always opens the Viz Page view). |
| `refresh` | `mode` (`manual`/`on_open`/`interval`), `interval_seconds`. |
| `engine` | Literal `"YourQL"`. |
| `created_at` | RFC-3339 **UTC**, derived from the page's `updated_at`. It is **outside** the hashed bytes — do not use it for ordering or as an idempotency input; use `bundle_hash`. |

### 4.2 `vizpage.yaml` schema

Real example (page 3, normalized by the engine):

```yaml
version: 1
name: Customer Profile Report
description: '…'
data_source_id: 1
queries:
    - name: customers
      max_rows: 500
      timeout_seconds: 30
    - name: orders
      max_rows: 2000
      timeout_seconds: 30
    # …
libraries:
    - id: chart.js
      version: 4.5.1
render:
    height: 400
    theme: auto
    entry: page
refresh:
    mode: manual
publish:
    visibility: private
    mode: snapshot
```

Top-level keys: `version` (1), `name`, `description`, `tags`, `data_source_id`,
`queries`, `parameters`, `libraries`, `render`, `refresh`, `publish`.

- **`queries[]`** — `{ name, description?, parameters?, max_rows?, timeout_seconds? }`.
  `name` MUST match a `-- yourql:query <name>` marker in the SQL.
- **`parameters[]`** — page-level query parameters, usable by **every** query.
  A query-level parameter of the same name overrides the page-level one.
  `{ name, type, control?, label?, default?, required?, options?, description? }`.
  - `type` ∈ `string | number | boolean | date | date_range | enum`
  - `control` ∈ `select | radio | text | number | date | checkbox | daterange`
    (inferred from `type` when omitted)
  - `enum` (and `select`/`radio`) MUST declare `options`.
- **`libraries[]`** — `{ id, version, global?, url?, integrity? }`. Resolved by
  registry `id` (see §8). `url`/`integrity` are informational; the engine inlines
  the pinned registry asset.
- **`render`**, **`refresh`** as in §4.1.
- **`publish`** — `{ slug?, visibility? (private|unlisted|public), mode? (snapshot|live), enabled? }`.

> **There is no `filters:` block.** Client-side filters live inside the page HTML.
> The top parameter bar is for **query parameters only**. (A legacy `filters:`
> block is tolerated on input but never produced.)

### 4.3 `vizpage.sql` schema

Plain SQL with marker comments and named placeholders:

```sql
-- yourql:query customers
SELECT
  c.customerNumber AS customerNumber,
  c.customerName   AS customerName,
  ...
FROM customers c
WHERE c.customerNumber = :customerNumber;   -- optional bound parameter

-- yourql:query orders
SELECT ... FROM orders;
```

- Each query begins with a line matching `^\s*--\s*yourql:query\s+([A-Za-z_][A-Za-z0-9_]*)\s*$`.
- Content before the first marker may be whitespace/comments only. With no
  markers at all, the whole file is a single query named `main`.
- **Placeholders are `:name`** and refer to a declared parameter (page-level or
  query-level). `:name` is rewritten to the driver's syntax at execution time
  (§6.2). `::` (PostgreSQL cast) and `:=` are not treated as placeholders.
- Trailing `;` is allowed and stripped.

### 4.4 `assets/`

One file per declared library, named `<sha256-of-contents>.<js|css>`. These are
the **exact bytes that get inlined** into the single-file document, so a bundle is
self-contained with no CDN. `manifest.json.libraries[].sha256` / `.file` let you
verify them.

---

## 5. The data contract — `window.YourQLVizPage`

This is the single interface between the renderer and the page. It is **JSON
only** — no functions, no HTML, no code cross the boundary.

### 5.1 The payload object

```jsonc
{
  "version": 1,
  "page":  { "id": 3, "name": "Customer Profile Report", "description": "…" },
  "bundle_hash": "sha256:f17766…",
  "params":  {},                       // query-parameter values actually used (string-keyed)
  "filters": {},                       // client-side filter values (string-keyed)
  "theme":   "light",                  // resolved light | dark
  "run": { "id": 0, "started_at": "2026-12-09T02:21:52Z", "duration_ms": 291, "row_count": 1734 },
  "queries": {
    "customers": {
      "columns":   ["customerNumber", "customerName", "…"],
      "rows":      [[103, "Atelier graphique", …], …],   // row-major arrays
      "index":     { "customerNumber": 0, "customerName": 1, "…": 2 },
      "row_count": 122,
      "truncated": false
    },
    "orders": { "columns": [...], "rows": [...], "index": {...}, "row_count": 326, "truncated": false }
  }
}
```

Rules that matter for re-rendering:

- `rows` is **row-major**: `rows[r][index[col]]`. `index` maps a column name to
  its position so the page never depends on column order.
- Values are JSON scalars. **Dates → ISO-8601 strings**, **byte blobs → base64
  strings**, SQL `NULL` → JSON `null`, everything else passes through.
- `truncated` is `true` when the query hit its `max_rows` cap. The page should
  surface this (the builder prompt requires a *visible* notice).
- A query that failed is present with empty `columns`/`rows` and `row_count: 0`
  (graceful degradation — the run is `error`, but the payload still renders the
  queries that succeeded).

### 5.2 The runtime object (`window.YourQLVizPage`)

The bridge defines this global. A page uses **only** this:

| Member | Type | Description |
|---|---|---|
| `version` | number | Contract version (1). |
| `ready` | `Promise<api>` | Resolves when data is available. Pages typically do `P.ready.then(...)`. |
| `queries` | object | The `queries` map from §5.1. |
| `params` | object | Query-parameter values. |
| `filters` | object | Current client-side filter values. |
| `page` / `bundle_hash` / `theme` / `run` | — | Passthroughs from §5.1. |
| `table(name)` | → result | The named query result object (or `undefined`). |
| `rows(name)` | → array | `queries[name].rows` (or `[]`). |
| `column(name, col)` | → array | The column's values across rows (or `[]`). |
| `onFilters(fn)` | void | Register a client-side filter handler; called immediately if data is present. |

Also emitted: a DOM `yourql:ready` event (with the api as `detail`) and, on each
filter change, a `yourql:filters` event (with the filter object as `detail`).

### 5.3 How data gets in

Two equivalent paths — pick per your hosting model:

1. **Baked in (snapshot).** The single-file export appends
   `__yourqlApply(<payload>);` inside the bridge. Nothing else is needed.
2. **Pushed (live/refresh).** The host calls, in the same document:

   ```js
   window.__yourqlApply(payload);
   ```

   …or, if the page is in an iframe, posts the message below to it.

### 5.4 The `postMessage` protocol (only needed if you frame it)

The desktop app hosts each page in a sandboxed iframe and pushes data after load.
If you do the same, match this protocol exactly.

**Host → frame:**

```js
frame.contentWindow.postMessage({ nonce, type: "yourql:data",    payload }, "*");
frame.contentWindow.postMessage({ nonce, type: "yourql:filters", filters }, "*"); // re-filter, no SQL
frame.contentWindow.postMessage({ nonce, type: "yourql:png-request", id }, "*");  // ask for a PNG
```

**Frame → host:**

```js
{ nonce, type: "yourql:iframe:error", message }         // script/runtime error
{ nonce, type: "yourql:png-response", id, dataUrl }     // or { id, error }
```

- **`nonce`** is a per-render token embedded in the document at assembly time.
  The frame ignores any message whose `nonce` does not match. The **single-file
  export (and the `document.html` inside a snapshot bundle) uses an empty nonce
  (`""`)**, so if you serve that file and want to push data, either post
  `nonce: ""` or call `__yourqlApply` directly.
- **Forward note (live push).** The empty nonce is safe because the snapshot
  document is self-contained and never receives host→frame data. If the desktop
  ever needs to *push* fresh data into an online-served document rather than
  having Online store baked data, assembly must embed a real nonce — the one
  change a future live-push mode needs without a full re-export.
- The target origin is `"*"` because the sandboxed frame has an **opaque origin**.
  Trust comes from `event.source === frame.contentWindow` **and** the nonce, not
  from the origin — the host must apply the same check (see `isValidVizPageMessage`
  in `frontend/src/lib/vizpageBridge.js`).

### 5.5 PNG capture (optional)

`yourql:png-request` asks the frame to rasterize its largest `<canvas>` (or
serialize its `<svg>`) and reply with a data URL. Best-effort; purely additive.

---

## 6. Live mode — re-running the SQL server-side

Only relevant if you choose `publish.mode: live`. In snapshot mode you never run
SQL and never need a database.

### 6.1 What you receive

The same bundle, but you act on `vizpage.sql` + `vizpage.yaml` instead of
`data.json`. You need a **read-only** connection to a data source the publisher
has mapped to `data_source_id`.

The receiver must maintain a **server-side mapping from the integer
`data_source_id` to one of its own read-only data sources**; the desktop cannot
supply this mapping (it never holds a DSN). The publisher selects the server-side
source in the receiver's UI.

### 6.2 Binding parameters (exact algorithm)

1. **Collect declared parameters** for a query: the page-level `parameters[]`
   **plus** that query's own `parameters[]`; a query-level entry of the same name
   wins. (`EffectiveQueryParams`.)
2. **Resolve values**: take the caller's value; if empty, use `default`; if still
   empty and `required`, fail with a missing-parameter error; otherwise bind
   `NULL`.
3. **Coerce** by declared `type`: `number` → float, `boolean` → bool,
   `date`/`date_range`/`enum`/`string` → string (enum must be one of `options`).
4. **Rewrite `:name` → the driver placeholder**, in first-appearance order, and
   append the coerced value to the argument list. Placeholders never become part
   of the SQL text.

| Driver | Placeholder style |
|---|---|
| MySQL, MariaDB, SQLite, Snowflake | `?` |
| PostgreSQL, Redshift | `$1`, `$2`, … |
| SQL Server, BigQuery | `@p1`, `@p2`, … |

### 6.3 Hard requirements for live mode

- **Read-only, enforced.** Every statement must be a single `SELECT`/`WITH`.
  Reject anything else before it reaches the driver. (Desktop reference:
  `engine.ValidateReadOnlySQL`.)
- **Per-query `max_rows` / `timeout_seconds`** from the manifest must be honored;
  set `truncated: true` when the cap is hit.
- **Run queries independently.** One failing query must not abort the others —
  produce the payload with empty results for the failures and a `run`-level error.
- **No LLM.** Refresh is deterministic; the model is only involved when *building*
  a page, never when running it.

### 6.4 Live response shape

Return the §5.1 payload. That is the entire refresh contract.

---

## 7. Security & what must never be sent

### 7.1 Never in a bundle or a payload

- Database **DSNs, hosts, ports, usernames, passwords, SSH keys, TLS material.**
- **API keys, bearer tokens, OAuth secrets** (`yourql_web_api_token`, provider keys).
- Local filesystem paths, or anything identifying the desktop machine.

A bundle identifies its data source by **integer `data_source_id` only**. The
publisher maps that integer to a server-side source out-of-band, in your UI.
The desktop app has no code path that serializes credentials into a bundle.

### 7.2 HTML is untrusted

The page HTML is **model-authored** and must be treated as untrusted:

- Render it in an iframe with `sandbox="allow-scripts"` and **no**
  `allow-same-origin` (opaque origin → no access to your cookies, `localStorage`,
  or the parent DOM).
- Do not concatenate the payload into the HTML as unescaped strings server-side;
  deliver it as the JSON object in §5.1 (`__yourqlApply` / `postMessage`).
- Sanitize `error.message` before displaying it (the desktop strips `user:pass@`
  credentials from error text before storage/display).

### 7.3 CSP note

The document is intentionally made of **inline** `<script>` and `<style>`. A strict
CSP will break it. Options:

- **Recommended: serve the document from a dedicated origin** (`viz.<host>`) and
  scope the policy to it — untrusted model-authored HTML must not share an origin
  with the application (receive spec R6). Then allow `script-src 'unsafe-inline'`
  and `style-src 'unsafe-inline'` *on that origin* (it holds no cookies/session).
- Fallbacks: allow `'unsafe-inline'` on the app origin (not recommended), or
  compute a hash for each inline block and allow it.

`frame-ancestors` should allow only the origins that legitimately embed pages.

### 7.4 Library integrity

Libraries are pinned by registry `id` + exact `version` and verified by
`sha256` (and the upstream SRI `integrity`) at bundle time. Because they are
inlined, the running page needs no network fetch. If you ever serve assets
separately, verify the `sha256` from `manifest.json` before use.

---

## 8. Library registry (what `libraries[].id` may be)

The engine only resolves **known, pinned** ids. Unknown ids fail validation with a
precise error, so a bundle you accept is guaranteed to reference a known library.
Current registry (id @ version, global):

| id | version | global | license |
|---|---|---|---|
| `chart.js` | 4.5.1 | `Chart` | MIT |
| `d3` | 7.9.0 | `d3` | ISC |
| `echarts` | 5.5.1 | `echarts` | Apache-2.0 |
| `vega` | 5.30.0 | `vega` | BSD-3-Clause |
| `vega-lite` | 5.21.0 | `vegaLite` | BSD-3-Clause |
| `plotly` | 2.35.2 | `Plotly` | MIT |
| `apexcharts` | 4.0.0 | `ApexCharts` | MIT |
| `chartist` | 1.3.0 | `Chartist` | MIT |
| `observable-plot` | 0.6.16 | `Plot` | ISC |

If the online side wants to render from source (Unit B) rather than the baked
single file, it must ship/inline these same pinned versions.

---

## 9. Receiving flow — now the contract

These endpoint shapes match the Online receive spec
(`YOURQL_ONLINE_RECEIVE_SPEC.md`); treat them as the contract, not a suggestion.
The desktop's publish client targets them directly.

- **Accept:** `POST /api/v1/vizpages` with the bundle zip as multipart (field
  `bundle`). Use `manifest.json.bundle_hash` as the idempotency key —
  re-uploading the same hash is a no-op update. Idempotency is scoped **per
  tenant**: `(organization, bundle_hash)` (receive spec R5).
- **Store:** keep the three source artifacts, the resolved assets, and (snapshot)
  `data.json`. Serving the single-file HTML is then a pure static read; you can
  also re-assemble on the fly if you prefer.
- **Serve:** `GET /api/v1/vizpages/{remote_id}` → the page; static-host the
  single-file HTML at an unguessable or slugged URL for `unlisted` visibility.
- **Live refresh:** `POST /api/v1/vizpages/{remote_id}/refresh` runs §6 against
  your mapped read-only source and returns a fresh §5.1 payload; cache it and
  serve it to the page via §5.4.
- **Report back:** `remote_id`, `remote_url`, `status` (`pending`/`published`/
  `failed`/`unpublished`), and the current `bundle_hash`, so the desktop app can
  show publish state.
- **Versioning:** reject a bundle whose `manifest.json.schema` is not
  `yourql.vizpage.bundle/1`, or handle it explicitly. Within v1, new optional
  manifest keys are additive and forward-compatible (unknown **keys** are not
  rejected by a v1 reader that ignores them, but the desktop parser is strict on
  *its* side).

---

## 10. Acceptance checklist — "it runs online"

A Viz Page is considered runnable online when:

- [ ] The single-file HTML renders in a browser with **no network requests**.
- [ ] Charts draw and the page's own controls (filters, selectors) work.
- [ ] `window.YourQLVizPage.queries` exposes every name in
      `manifest.json.query_names`, each with `columns`/`rows`/`index`/`row_count`.
- [ ] Missing/empty query data renders a **visible** message in the page body
      (never a blank page).
- [ ] (Live mode) each query runs read-only, honors `max_rows`/`timeout_seconds`,
      and one failing query does not blank the others.
- [ ] No credentials, tokens, or DSNs appear anywhere in the stored bundle or
      payload.
- [ ] If framed: `sandbox="allow-scripts"` only, nonce-checked `postMessage`,
      and no `allow-same-origin`.
- [ ] Republishing an identical bundle is a no-op (idempotent `bundle_hash`).
- [ ] The bundle contains no secret patterns (Online scans independently — receive spec §5.3).
- [ ] The bundle carries `document.html`, and Online serves it verbatim without re-assembly.

---

## Appendix A — Desktop/headless endpoints (reference only — not the Online API)

These are the **desktop's own** local/headless endpoints, listed so you can see
where the bytes originate. They are distinct from the Online `/api/v1/vizpages`
endpoints in §9 — do not read the two lists as one API. The headless server
(`YourQL --headless --port …`) exposes these; the desktop app has equivalent Go
bindings.

| Method + path | Returns |
|---|---|
| `GET /api/vizpages` | List of pages (`?archived=1` to include archived). |
| `GET /api/vizpages/{id}` | Page metadata + the three artifacts + `bundle_hash`. |
| `POST /api/vizpages/{id}/refresh` | Runs the queries, returns a run result. |
| `GET /api/vizpages/{id}/result` | The last run's §5.1 payload. |
| `GET /api/vizpages/{id}/document` | **Unit A** — the single-file HTML. |
| `GET /api/vizpages/{id}/bundle?data=1` | **Unit B** — the bundle zip. |
| `GET /api/assets` | The library registry (§8). |

## Appendix B — Where the bytes come from

| Concern | Code |
|---|---|
| Manifest / bundle model, hashing | `pkg/vizpages/bundle.go` |
| SQL parsing (`-- yourql:query`) | `pkg/vizpages/sqlparse.go` |
| Parameter binding / placeholders | `pkg/vizpages/bind.go` |
| Payload construction | `pkg/vizpages/payload.go` |
| Document assembly (bridge + libraries + data) | `pkg/vizpages/assemble.go` |
| Run orchestration | `pkg/vizpages/runner.go` |
| Export (HTML / Markdown / CSV / zip) | `pkg/services/vizpage_export.go` |
| Headless endpoints | `headless_vizpages.go` |
| Host-side postMessage protocol | `frontend/src/lib/vizpageBridge.js` |

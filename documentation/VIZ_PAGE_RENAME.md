# Viz Page → Dashboard rename

Process document for rebranding **“Viz Pages”** to **“Dashboard”**. Split into
three layers so the cheap, safe part (the label people see) ships now and the
expensive, risky part (internal system names) is a deliberate, separately-gated
project.

| Layer | Scope | Status |
| --- | --- | --- |
| **A** | User-facing labels (Svelte UI) | ✅ **Done** (this change) |
| **B** | Agent-facing prose + native dialog titles (Go) | ✅ **Done** (this change) |
| **C** | Internal system names (identifiers, tables, package, bindings, routes) | ⏳ **Planned — this document** |

> **Nothing in Layer A/B changes behaviour, the database, the bundle format, or
> the Online wire.** They are string-only edits. Layer C is the real project.

---

## 1. Naming convention (decided)

| Context | Word |
| --- | --- |
| Nav item, list/section heading — a *list of items*, like “Discussions” | **Dashboards** |
| Single object (tab label, button, dialog title, default page title) | **Dashboard** |
| Prose, singular object | **dashboard** |
| Prose, plural | **dashboards** |

The nav item and list heading are **plural** (**“Dashboards”**), mirroring the
**“Discussions”** nav item; a single saved page is **“Dashboard”**. Buttons read
“New Dashboard”, dialogs “Delete Dashboard”. Record any change to this decision
here before Layer C.

**Concept caveat.** A Viz Page is exactly **one saved HDVB bundle** (one
SQL/HTML/YAML artifact set → one page). “Dashboard” in most tools implies *a grid
of several widgets*. If the intent is a multi-widget surface, this is a
**re-scope**, not a rename; confirm the meaning before starting Layer C.

---

## 2. Rename mapping (Layer C target)

| Current | Proposed |
| --- | --- |
| `VizPage` (type, method prefix) | `Dashboard` |
| `vizPage` / `vizpage` (locals, files, pkg) | `dashboard` |
| `viz_page` (table/column prefix) | `dashboard` / `dashboard_id` |
| `viz_pages` | `dashboards` |
| `viz_page_runs` | `dashboard_runs` |
| `viz_page_assets` | `dashboard_assets` |
| `viz_page_publications` | `dashboard_publications` |
| `viz_page_parameters` | `dashboard_parameters` |
| `viz_page_tags` | `dashboard_tags` |
| `pkg/vizpages` | `pkg/dashboards` |
| `frontend/src/components/vizpages/` | `deprecated below — see §7` |
| `activeView = 'vizpages' \| 'vizpage'` | `'dashboards' \| 'dashboard'` |
| `wailsjs/go/main/*VizPage*` | regenerate as `*Dashboard*` |

---

## 3. Scope inventory (measured)

| Area | Occurrences | Files |
| --- | --- | --- |
| Go identifiers `VizPage`/`vizpage` | ~1,049 | `pkg/vizpages/*`, `pkg/services/vizpage_*.go`, `app*.go`, `headless*.go`, tests |
| `viz_page` in SQL / models | ~113 | `pkg/models/database.go`, `pkg/models/vizpage.go` |
| Frontend references | ~114 | `frontend/src/**` |
| DB tables | 6 | `viz_pages`, `viz_page_runs`, `viz_page_assets`, `viz_page_publications`, `viz_page_parameters`, `viz_page_tags` |
| Foreign-key columns | 3 (`viz_page_id`) | runs, assets, publications |
| Indexes | 5 | `idx_viz_pages_*`, `idx_viz_page_runs_*` |
| Wails-exported methods | 36 | `app_vizpages.go` |
| Headless routes | 6 | `headless.go` |
| Service files | 10 | `pkg/services/vizpage_*.go`, `vizpages.go` |
| Tests | 12 files | `*_test.go` |
| Docs | 10 files / ~347 lines | `documentation/**` |

---

## 4. The frozen-wire constraint (read before touching anything)

Two contracts are **shared with YourQL Online** and pinned by the agreement
`documentation/YOURQL_ONLINE_LOCAL_AGREEMENT.md`. They **must not move**, or
every previously published snapshot breaks:

1. **The Online ingest/serve routes** — `POST /api/v1/vizpages` and its
   subroutes (`/refresh`, `/result`, `/data`, …). Names are part of the wire.
2. **The bundle-hash seed** — `"yourql-vizpage-v1"` in `pkg/vizpages/bundle.go`
   (`BundleHash`). It is baked into `bundle_hash`, which is the Online
   **idempotency key** and is verified against a **cross-repo pinned test
   vector**:
   - `pkg/vizpages/vizpages_test.go:TestBundleHashVector`
   - `documentation/bundle_hash_test_vector.json`
   - `documentation/BUNDLE_HASH_TEST_VECTOR.md`

   Changing the seed changes every hash → every re-publish mints a new version.

3. **Legacy bundle member names** — `vizpage.yaml`, `vizpage.sql`,
   `vizpage.html` (+ `manifest.json`) inside the exported zip, written by
   `pkg/services/vizpage_export.go`. Online reads/validates these.

**Consequence:** a full Layer-C rename can never reach the wire; it must stop at
a **translation boundary**. Either (a) keep the wire names forever (local code
says “dashboard”, the protocol says “vizpage”), or (b) rebrand the wire *with
Online, in lockstep*, with backward-compatible aliases for one release.

> The local **headless** routes (`GET /api/vizpages/...` on `headless.go`) are
> *ours*, not Online’s — those can be renamed freely **if** an alias is kept.

---

## 5. Phased plan

Do these in order; each phase ends green (`go build`, `go vet`, `go test ./...`,
`svelte-check`) and **must not change the wire**.

### Phase 0 — Freeze the wire
- Snapshot the current wire: capture `TestBundleHashVector` and a sample
  `BuildVizPageBundle` zip; assert byte-stability in CI for the frozen members.
- Add a guard test that fails if `"yourql-vizpage-v1"`, `vizpage.yaml`,
  `vizpage.sql`, `vizpage.html` ever change.

### Phase 1 — Database (highest risk; do first, isolated)
- New migration in `pkg/models/database.go` via `runMigration("rename_viz_pages_to_dashboards", …)`.
- Rename the 6 tables, the `viz_page_id` FK columns, and recreate indexes.
  - SQLite: `ALTER TABLE x RENAME TO y` auto-updates FK references; **indexes
    keep their old names** — drop/recreate to get clean names.
  - Prefer create-new + `INSERT … SELECT` + drop when column names change too
    (the codebase forbids `CREATE TABLE … AS SELECT`; use explicit columns).
- Update the `CREATE TABLE IF NOT EXISTS` DDL to the new names (fresh installs).
- Keep `schema_migrations` entries intact; migration is **additive + idempotent**.
- Back up the user DB before running (SQLite file copy) and support rollback.

### Phase 2 — Go package + symbols
- `git mv pkg/vizpages pkg/dashboards`; update package clause + all imports.
- `VizPage*` types → `Dashboard*`; locals/comments.
- Purely mechanical; compiler-driven. Keep the legacy export member strings.

### Phase 3 — Models + services
- `pkg/models/vizpage.go` → `dashboard.go`; structs + comments.
- `pkg/services/vizpage_*.go` → `dashboard_*.go`; `vizpages.go` → `dashboards.go`.
- Error strings (`"failed to create viz page"`) are user-visible in some paths —
  update them here (they are **not** wire).

### Phase 4 — Wails bindings + frontend
- Rename the 36 `App.*VizPage*` methods → `*Dashboard*`.
- Regenerate `frontend/wailsjs/go/main/{App.d.ts,App.js,models.ts}` (`wails` /
  the binding generator), then update every call site.
- Frontend: `activeView` literals (`'vizpages'`/`'vizpage'`), the
  `components/vizpages/` directory, `VizPagesView.svelte`, `VizPageTab.svelte`,
  `lib/vizpageBridge.js`, and all imports.

### Phase 5 — Headless routes
- Add `/api/dashboards/...` handlers; keep `/api/vizpages/...` as a deprecated
  alias for one release, then remove. (Not Online-owned.)

### Phase 6 — Docs
- Update `documentation/**` (10 files). **Do not rename the frozen wire
  identifiers or the standard’s vocabulary** — HDVB talks about *bundles/pages*,
  not “Viz Page”, and must stay stable.

### Phase 7 — Cleanup
- Remove aliases, dead comments, and any leftover `viz_page` strings.

---

## 6. Risks

| # | Risk | Mitigation |
| --- | --- | --- |
| 1 | **Wire break** (hash seed / members / routes) | Phase 0 guard tests; never touch the frozen constants |
| 2 | **User-data loss** in table rename | Isolated migration, explicit-column copy, backup + rollback |
| 3 | Partial rename leaves code half-“dashboard”, half-“vizpage” | Phase gates; compiler + grep sweep per phase |
| 4 | Wails binding drift after regen | Regenerate, then `svelte-check` + call-site sweep |
| 5 | Online snapshot invalidation | Keep `sha256:` idempotency path untouched; only local names move |
| 6 | Doc/test churn obscures logic changes | String-only commits, separate from any behaviour change |
| 7 | Semantic mismatch (“Dashboard” ≠ one bundle) | Confirm concept (§1) before Phase 1 |

---

## 7. Checklist

- [ ] Product owner confirms **“Dashboard”** is the final name and the concept (one page vs a grid).
- [ ] Phase 0 wire-freeze guard tests.
- [ ] Phase 1 migration (6 tables, 3 FK cols, 5 indexes) + rollback.
- [ ] Phase 2 `pkg/vizpages` → `pkg/dashboards`.
- [ ] Phase 3 models + services.
- [ ] Phase 4 Wails methods (36) + `wailsjs` regen + frontend.
- [ ] Phase 5 headless aliases.
- [ ] Phase 6 docs (wire vocab untouched).
- [ ] Phase 7 alias removal.
- [ ] Green: `go build ./...`, `go vet ./...`, `go test ./...`, `svelte-check`.

---

## 8. Recommended decision

**Ship A/B now (done). Defer C.** Layer C buys only internal tidiness while
risking the one thing that is shared and pinned — the Online wire. If the wire
is ever rebranded, do it **with Online, in lockstep, behind aliases**, and
re-pin the hash test vector in the same change.

---

## Appendix — what Layer A/B changed (this pass)

**Layer A (Svelte labels):** `App.svelte` (nav), `VizPagesView.svelte`,
`VizPageTab.svelte`, `VizPageBuilder.svelte`, `VizPageDocument.svelte`,
`VizPageChart.svelte`, `VizPageSandbox.svelte`, `VizPageSettingsDialog.svelte`,
`GeneralTab.svelte`.

**Layer B (Go prose + native dialogs):** `pkg/vizpages/hdvb.go` (system-prompt
guide), `pkg/vizpages/builder.go` (tool descriptions + system/user prompts),
`pkg/services/vizpage_builder.go` (`saved: … id` progress string),
`app_vizpages.go` (six export dialog titles).

**Deliberately untouched** (Layer C / functional): all identifiers, DB tables,
the package name, Wails method names, headless routes, the hash seed, bundle
member names, and the `renderEntries` manifest keyword `"viz page"` in
`pkg/vizpages/validate.go`.

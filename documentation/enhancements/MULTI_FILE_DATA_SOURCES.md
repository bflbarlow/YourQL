# Multi-File Data Sources (incl. GeoJSON)

> **Status:** design proposal · **Type:** enhancement (no code written) · **Scope:** data sources, query execution, dashboards, HDVB
> **Related:** `documentation/enhancements/FILES_ENHANCEMENT.md` (earlier single-file/DuckDB plan), `HDVB_TECHNICAL_SPEC_STANDARD.md` (§5.8, §6, §8.9), `AGENT_READ_FIRST.md`

---

## 0. TL;DR

Today a file data source is **one file** (`csv_file`, `excel_file`). This proposes a
data source type **`files`**: a *set* of local files that behaves as **one connection**
with **one table per file**, materialised into an in-memory SQLite database for every
query — exactly the mechanism the CSV and Excel drivers already use.

That single decision delivers the whole feature:

- **CSV + Excel + JSON + GeoJSON in one source**, queryable together.
- **SQL joins across files are allowed** — they are *within* one connection, so they do
  not trip HDVB §8.9.3's "never join across connections" rule. Joining a CSV of sales to a
  GeoJSON of regions is an ordinary `JOIN`.
- **Spatial queries need no new dependency and no extension download.** The SQLite that
  ships inside `modernc.org/sqlite` v1.53.0 (SQLite 3.53.2) is compiled with
  `RTREE`, `GEOPOLY`, and `JSON1` enabled. Point-in-polygon, polygon overlap, bounding
  boxes, R-tree indexes and JSON extraction are all already available, offline, in pure Go.
- **Maps render offline** with the `d3` library that is *already* in the dashboard asset
  registry (`d3.geoPath`, `d3.geoMercator`) — no new library, no tiles, no network.
- **HDVB/1 does not change.** One source is one `connection`; the bundle already handles
  that. The only new thing a bundle ever sees is a `dialect: sqlite` connection whose
  tables happen to come from files.

Two honest consequences, stated up front:

1. **"Live" publish to YourQL Online cannot work for a file set** — Online has no access
   to your disk. Snapshot publish (data baked into the bundle) works and is portable.
2. **File sets are machine-local.** A dashboard built on them re-runs only where the same
   files (or an equivalently-shaped connection) exist; a snapshot export is portable.

---

## 1. Motivation

The concrete ask: *a data source with multiple files, including a GeoJSON.*

The realistic scenarios behind it:

| # | Scenario | Needs |
|---|---|---|
| S1 | Sales CSV per region + a GeoJSON of the same regions → a choropleth map | CSV ⨝ GeoJSON, geometry rendering |
| S2 | A budget workbook (3 sheets) + a headcount CSV → a finance dashboard | multi-sheet + CSV join |
| S3 | Export of "all my reference data": `customers.csv`, `products.csv`, `orders.jsonl`, `warehouses.geojson` | many files, one source |
| S4 | A polygon file + a point file → "which points fall inside which area?" | spatial predicate |
| S5 | A world/state outline file used only as map context behind the data | basemap as a *file* |

Every one of these is "several files that belong together". Forcing them into one file per
source pushes the user into cross-source workarounds that HDVB deliberately forbids.

---

## 2. Where we are today

Facts about the current implementation (`pkg/services/data_file.go`, `db_driver.go`):

- Two file types exist: `csv_file` and `excel_file`, each with **one** `file_path`.
- Both implement `NativeQuerier`: they **do not use a persistent database**. On every
  query they create a fresh in-memory SQLite (`file::memory:?cache=shared`), load the file
  into a table, run the SQL, and throw the database away.
  - CSV → one table named `data`.
  - Excel → one table **per sheet**, named after the sheet.
- `GoogleSheetsDriver` does the same thing with a remote API: *sheet → table*. **A file set
  is this same idea for local files**, which is why the concepts already fit the codebase.
- The read-only invariant is enforced **before** any driver runs, in
  `executeSQLWithParams` (`engine.ValidateReadOnlySQL`), so file drivers inherit it.
- `introspect_schema` gives the builder model the table/column list; `QueryRowsNative`
  executes; `applyDefaultLimit` may append a `LIMIT`.
- Files are referenced by absolute path in a plain text field; there is **no file picker**
  today, and `DragAndDrop.EnableFileDrop` is **not enabled** in `main.go`.

`FILES_ENHANCEMENT.md` proposed DuckDB for this. That was not adopted — and shouldn't be:
`go-duckdb` needs **CGO**, breaking the clean cross-compile that produces the macOS
universal DMG, the Windows NSIS installer, the MSIX and the Linux AppImage inside Docker.
DuckDB's spatial support also loads an **extension at runtime**, i.e. a network fetch,
which conflicts with reproducibility. The pure-Go SQLite path we already use is strictly
better here — see §9.2 for what it gives us for free.

---

## 3. The proposal in one page

```
One Data Source of type `files`
    │
    ├── extra.files[] ──► sales_2024.csv     → table `sales`
    │                     regions.geojson    → table `regions`
    │                     budget.xlsx        → table `budget`  (sheet Q1)
    │
    └── On each query:
            1. read the file list
            2. sql.Open("sqlite", "file::memory:?cache=shared")
            3. load each file into its table (typed columns)
            4. run the user's SELECT with bound parameters
            5. return rows, close the database
                └── the model sees ONE connection, MANY tables
```

Consequences:

- One `connection:` in a bundle. One `dialect: sqlite`. Nothing else changes in HDVB.
- `SELECT ... FROM sales s JOIN regions r ON r.code = s.region_code` is legal SQL.
- `WHERE geo_contains(r.geometry, st.lon, st.lat) = 1` is legal SQL.
- Cross-**connection** joins stay forbidden (unchanged, correct rule).

---

## 4. Alternatives considered

| Option | Verdict | Why |
|---|---|---|
| **A. DuckDB engine** (`FILES_ENHANCEMENT.md`) | **Reject** | CGO, ~5 MB, per-platform native libs, runtime extension download for spatial; breaks the existing build pipeline |
| **B. Many single-file sources + join in page JS** | **Reject** | HDVB forbids cross-connection joins; the model would have to emit two queries and hand-write a JS join. Fragile, and it teaches bad SQL habits |
| **C. One source, N files, `ATTACH` each as a separate SQLite schema** | Reject | Same result as the proposal, more moving parts; no benefit over per-query load |
| **D. One source, N files, one in-memory SQLite, one table per file** | **Adopt** | Matches the shipped code shape, zero new dependencies, gives in-connection joins, and unlocks SQLite's built-in spatial/JSON features |
| **E. A virtual table (`vtab`) reading files lazily** | Defer | Attractive for huge files, but `modernc.org/sqlite`'s vtab API is low-level; not needed for v1 |
| **F. Materialise into a read-only cached SQLite *file*** | Defer (Phase 4) | Gets parameter binding for free and avoids re-loading per query, at the cost of a cache lifecycle (§14.3) |

---

## 5. Data model

### 5.1 Storage: reuse `extra`, no schema migration

`data_sources.extra` is already the per-driver JSON escape hatch (`BigQueryExtra`,
`PostgresExtra`, `RedshiftExtra`). The file list goes there as `FilesExtra`. **No new
columns, no new table, no migration.**

```
data_sources
  type        = "files"
  file_path   = ""            (kept empty; legacy single-file types keep using it)
  file_type   = "files"       (mirrors type; keeps the existing detail-line rendering honest)
  extra       = { "version":1, "files":[ … ] }   ← the file set
  config      = DataSourceConfig (unchanged: prompts, limits, table descriptions)
```

Why `extra` and not a `data_source_files` table: nothing in v1 needs per-file relational
queries, and `extra` is the established pattern. §19 records the migration path if that
changes (the JSON schema below is designed so it maps 1:1 onto rows).

### 5.2 The file-set JSON (`extra`)

```jsonc
{
  "version": 1,
  "files": [
    {
      "id": "sales",                                  // stable slug; default table name
      "table": "sales",                               // optional; SQL table name (default = id)
      "path": "/Users/bob/data/sales_2024.csv",       // absolute, or ~-relative
      "format": "csv",                                // optional; auto-detected from the extension
      "header": true,                                 // csv/tsv: first row is the header
      "delimiter": ",",                               // csv/tsv: override sniffing
      "encoding": "utf-8",                            // csv/tsv/json: utf-8 (default) | utf-16
      "description": "2024 sales by region"           // optional; becomes the table description
    },
    {
      "id": "regions",
      "table": "regions",
      "path": "/Users/bob/data/regions.geojson",
      "format": "geojson",
      "description": "US states, WGS84",
      "max_features": 50000,                          // optional cap on materialised features
      "properties": "flatten"                         // "flatten" (default) | "json"
    },
    {
      "id": "budget",
      "table": "budget",
      "path": "/Users/bob/data/budget.xlsx",
      "format": "xlsx",
      "sheet": "Q1"                                   // one sheet, or omit for all sheets
    }
  ]
}
```

### 5.3 File entry field reference

| Field | Required | Default | Applies to | Meaning |
|---|---|---|---|---|
| `id` | **yes** | — | all | Stable slug. Unique within the set. Default table name. |
| `path` | **yes** | — | all | Absolute path (a leading `~` is expanded). `http(s)://` is **rejected** (§15). |
| `table` | no | `id` | all | SQL table name. Sanitised, de-duplicated (§7). |
| `format` | no | sniffed | all | `csv`·`tsv`·`json`·`jsonl`·`geojson`·`xlsx`. |
| `description` | no | — | all | Human note; surfaced as the table's description in the schema (§10). |
| `header` | no | `true` | csv/tsv | First row is the header. `false` → `col_1…col_n`. |
| `delimiter` | no | sniffed | csv/tsv | One character. Sniffed from the first line if absent. |
| `encoding` | no | `utf-8` | csv/tsv/json | `utf-8` (BOM-aware) or `utf-16`. |
| `sheet` | no | all sheets | xlsx | One sheet → table `table`. Omitted → one table per sheet, named `table_<sheet>`. |
| `json_path` | no | auto | json | JSONPath to the record array (`$`, `$.data`, …). Auto-detects the first array of objects. |
| `max_rows` | no | 1,000,000 | csv/tsv/xlsx/jsonl | Materialisation cap; exceeding it is **reported**, not silent (§16). |
| `max_features` | no | 50,000 | geojson | Materialisation cap on features. |
| `properties` | no | `flatten` | geojson | `flatten` = one typed column per key; `json` = keep `properties_json` only. |
| `geometry` | no | `true` | geojson | Emit the geometry columns of §9.1. |
| `columns` | no | inferred | all | Optional explicit overrides: `[{ "from":"Region Name", "to":"region", "type":"TEXT", "description":"…" }]`. |

### 5.4 Supported formats

| Format | Extensions | Table shape | Notes |
|---|---|---|---|
| CSV | `.csv` | one table | reuses today's reader + type inference |
| TSV | `.tsv` | one table | delimiter sniffed/declared |
| Excel | `.xlsx` | one table per selected sheet | reuses `excelize`; `.xls` not supported (as today) |
| JSON | `.json` | one table | array of objects, or `json_path` |
| JSON Lines | `.jsonl` / `.ndjson` | one table | one object per line; streams well |
| **GeoJSON** | `.geojson` | one table + spatial index | §9 |
| SQLite | `.db`/`.sqlite` | (future) | attach and expose its tables — deferred |

---

## 6. How a query actually runs

`files` becomes a driver that implements `DBDriver` + `NativeQuerier` + **`NativeParamQuerier`**.

```
executeSQLWithParams(conn, sql, args, isExploration)
  ├─ applyDefaultLimit(sql)                       (unchanged)
  ├─ engine.ValidateReadOnlySQL(sql)              (unchanged — the single choke point)
  ├─ GetDriver("files") → FilesDriver implements NativeParamQuerier
  │     └─ QueryRowsNativeParams(conn, sql, args)
  │           1. parse extra.files
  │           2. db := sql.Open("sqlite", "file::memory:?cache=shared")
  │           3. for each file:  load → CREATE TABLE → INSERT (batched)
  │           4. rows := db.Query(sql, args...)
  │           5. return columns, rows            (db closed)
  └─ result
```

Two hard requirements fall out of this:

1. **`NativeParamQuerier` is mandatory, not optional.** CSV/Excel today implement only
   `NativeQuerier`, and `executeSQLWithParams` *rejects* parameterised queries for drivers
   that don't implement `NativeParamQuerier` ("does not support parameterized queries").
   Dashboards need `{{param}}` binding, so a `files` driver without it is useless for the
   feature that motivates it. (The alternative — Variant F, §14.3 — gets this for free.)
2. **Load order matters little, but table naming is deterministic.** Tables must be created
   in `files[]` order so introspection is stable run to run (the HDVB bundle hash depends on
   authored text, not data, but the *prompt* must be stable).

---

## 7. Table naming, collisions, reserved columns

- Start from `table` (or `id`), then run the existing `sanitizeColumnName` rules
  (lowercase, non-alphanumerics → `_`, no leading digit).
- **Collisions** get a numeric suffix in `files[]` order: `sales`, `sales_2`, `sales_3`.
- Excel without `sheet`: `<table>_<sheet>` per sheet; a sheet name that sanitises to
  nothing becomes `sheet`, and per-sheet collisions resolve the same way.
- A **reserved-name guard** applies to GeoJSON property columns (§9.1): a property whose
  sanitised name equals a reserved geometry/identity column is prefixed `prop_`
  (e.g. a property `centroid_lon` → `prop_centroid_lon`).
- `ColumnInfo.Description` carries the **original** header/key when sanitisation changed it
  (`original: "Region Name"`), so the model can still understand lossy mappings.

---

## 8. Materialisation details (non-geo)

- CSV/TSV: stream in batches (`INSERT` in transactions of ~1000 rows), sample the first
  1000 rows for type inference (today's behaviour), and infer with the existing
  `inferTypes` (all-TEXT fallback — deliberately conservative).
- Excel: read all sheets in one pass when `sheet` is absent (today's behaviour) but cap at
  `max_rows`.
- JSON/JSONL: one column per key seen in the first N objects; later keys are added too
  (a second pass or a union of keys), missing values become NULL. Objects/arrays are
  stored as JSON text and are queryable with `json_extract`.
- Row counts are recorded per table so `introspect_schema` can report them.

---

## 9. GeoJSON mapping

### 9.1 One feature per row

A GeoJSON `FeatureCollection` becomes one row per `Feature`.

| Column | Type | Source |
|---|---|---|
| `feature_id` | TEXT | `feature.id`, else `properties.id`, else the 0-based index |
| `geom_type` | TEXT | `Point` · `MultiPoint` · `LineString` · `MultiLineString` · `Polygon` · `MultiPolygon` · `GeometryCollection` |
| `geometry` | TEXT | the GeoJSON **geometry object**, verbatim (this is what renderers consume) |
| `properties_json` | TEXT | the whole `properties` object as JSON — nothing is ever lost |
| `bbox_min_lon` | REAL | derived bounding box |
| `bbox_min_lat` | REAL | " |
| `bbox_max_lon` | REAL | " |
| `bbox_max_lat` | REAL | " |
| `centroid_lon` | REAL | representative point (polygon centroid, else bbox centre) |
| `centroid_lat` | REAL | " |
| `<property>` … | TEXT / INTEGER / REAL | one column per flattened `properties` key |

Property type mapping (JSON types are already known, so this is better than string
inference):

| JSON value | Column type |
|---|---|
| string | TEXT |
| integer number | INTEGER |
| fractional number | REAL |
| `true`/`false` | INTEGER (`1`/`0`) — SQLite convention |
| `null` | NULL (column nullable) |
| object / array | TEXT (JSON; use `json_extract`) |

Mixed types in one key → TEXT (with `properties_json` as the escape hatch).

Nested objects are flattened **one level** (`address.city` → `address_city`); deeper
nesting stays JSON. `properties: "json"` skips flattening entirely for very wide or
irregular property sets.

### 9.2 What SQLite already gives us (no new dependency)

Verified against the SQLite that ships in `modernc.org/sqlite@v1.53.0` (SQLite
**3.53.2**): the build enables `SQLITE_ENABLE_RTREE`, `SQLITE_ENABLE_GEOPOLY`,
`SQLITE_ENABLE_JSON1`, `SQLITE_ENABLE_MATH_FUNCTIONS`, `SQLITE_ENABLE_FTS5`.

| Built-in | Use |
|---|---|
| `geopoly_contains_point(poly, x, y)` | exact point-in-polygon |
| `geopoly_overlap(a, b)`, `geopoly_within(a, b)` | polygon vs polygon |
| `geopoly_bbox(poly)`, `geopoly_area(poly)` | bbox / area |
| `geopoly_json(poly)`, `geopoly_blob(poly)` | GeoPoly's `[[x,y],…]` ↔ BLOB |
| `geopoly_svg(poly)` | an SVG path string straight from a polygon |
| `json_extract`, `json_each`, `json_tree` | read geometry/properties without extra columns |
| `RTREE` virtual tables | R-tree index over bounding boxes |
| `MATH` | `sqrt`, `sin`, `cos`, `radians` for haversine |

### 9.3 The design decision: our own thin `geo_*` contract

GeoPoly is fast and indexed, but it has an awkward polygon format and **cannot represent
holes**, and it needs the model to know about it. So:

> **The implementation uses SQLite's built-ins; the contract the model (and a bundle) sees
> is a small set of documented `geo_*` functions over ordinary columns.**

This keeps the authored SQL readable, keeps geometry as the raw GeoJSON text the renderer
wants anyway, and means a *different* host (PostGIS, DuckDB) can satisfy the same contract.

**Registration.** `modernc.org/sqlite.RegisterScalarFunction` is **process-global** and
applies to connections opened after registration — so the functions are registered once at
startup and are then available on *every* SQLite-backed connection (including plain
`sqlite` sources). They are pure and side-effect free, so that is harmless; the *documented*
contract only applies to tables that have geometry columns.

### 9.4 Proposed `geo_*` functions

| Function | Signature | Returns |
|---|---|---|
| `geo_contains` | `(geometry TEXT, lon REAL, lat REAL)` | `1`/`0` — point inside polygon/multipolygon, **holes honoured** |
| `geo_bbox_overlap` | `(geometry TEXT, min_lon, min_lat, max_lon, max_lat)` | `1`/`0` |
| `geo_distance_km` | `(lon1, lat1, lon2, lat2)` | haversine distance |
| `geo_area_km2` | `(geometry TEXT)` | spherical area, approximate |
| `geo_centroid_lon` / `geo_centroid_lat` | `(geometry TEXT)` | derived centroid (ad-hoc cases only; columns are precomputed) |
| `geo_length_km` | `(geometry TEXT)` | line length |
| `geo_valid` | `(geometry TEXT)` | `1`/`0` parse check |
| `geo_simplify` | `(geometry TEXT, tolerance REAL)` | *(Phase 3)* reduced geometry for payload size |

Implementation notes:
- Parsing is simple Go over GeoJSON's `[lon, lat]` arrays; a ray-cast point-in-polygon test
  handles holes and multipolygons correctly (unlike GeoPoly).
- Coordinates are treated as **WGS84 / EPSG:4326** to match the GeoJSON spec.

### 9.5 Optional companion index (Phase 3)

To make spatial filtering index-driven rather than scan-driven, each GeoJSON table may get a
companion `<table>_rtree` (an R-tree over `bbox_min_lon/max_lon/min_lat/max_lat`). The
satellite table is an implementation detail the model never names: the *prompt* teaches the
two-step pattern, and, if profiling shows it matters, a small query rewrite can turn a bare
`geo_contains(r.geometry, x, y)` into a bbox-prefiltered form. v1 ships **without** the
rewrite — the bbox columns alone already let the planner use plain indexes.

### 9.6 The two-step pattern (what the prompt teaches)

```sql
-- 1. cheap: narrowing by bounding box (indexed by <table>_rtree when present)
-- 2. exact: the geometry predicate
SELECT r.name, COUNT(*) AS stores
FROM   stores st
JOIN   regions r
  ON   st.lon BETWEEN r.bbox_min_lon AND r.bbox_max_lon
 AND   st.lat BETWEEN r.bbox_min_lat AND r.bbox_max_lat
 AND   geo_contains(r.geometry, st.lon, st.lat) = 1
GROUP  BY r.name
ORDER  BY stores DESC;
```

A non-spatial join is simply a join:

```sql
SELECT r.name, SUM(s.amount) AS total
FROM   sales s
JOIN   regions r ON r.region_code = s.region_code
WHERE  s.month = {{month}}
GROUP  BY r.name;
```

`geo_distance_km` example ("stores within 25 km of a warehouse"):

```sql
SELECT s.name, w.name AS warehouse,
       geo_distance_km(s.lon, s.lat, w.lon, w.lat) AS km
FROM   stores s JOIN warehouses w
WHERE  geo_distance_km(s.lon, s.lat, w.lon, w.lat) <= 25
ORDER  BY km;
```

### 9.7 Rendering a map — offline, with a library we already ship

**No new library is needed.** `d3@7.9.0` is already in the dashboard asset registry
(`pkg/services/vizpage_assets.go`) with the global `d3`, and `dist/d3.min.js` is the full
bundle, which includes `d3-geo`:

```js
const proj = d3.geoMercator().fitExtent([[8,8],[w-8,h-8]], collection);
const path = d3.geoPath(proj);
svg.selectAll("path").data(collection.features)
   .join("path").attr("d", path).attr("fill", ...);
```

The page builds a `FeatureCollection` from the query rows
(`{type:"Feature", geometry: JSON.parse(row.geometry), properties: {...}}`).

**Basemaps — a genuine, offline answer.** The dashboard sandbox forbids network access
(HDVB §9.2), so there are **no tile servers**. That is not a blocker:

- A basemap is just **another file in the file set** — add `world_countries.geojson` or
  `us_states.geojson`, query it, and draw it underneath at low opacity. The user owns it,
  it is cached locally, and it renders identically forever.
- For point/line data, no basemap is often correct (scatter-over-regions, choropleths).
- `geopoly_svg()` is also available as a shortcut if a page wants a raw path string, but
  `d3.geoPath` is preferable (projections, MultiPolygon, holes).

We should say this plainly in the docs rather than pretending tiles will appear.

### 9.8 GeoJSON limitations (documented, not hidden)

| Limitation | Behaviour |
|---|---|
| CRS other than EPSG:4326 | A `crs` member is honoured only when it is 4326; otherwise the file is **refused** with a clear error (reprojection is future work) |
| `GeometryCollection` | Stored with `geom_type='GeometryCollection'`; spatial predicates return `false`; `geometry` is still renderable |
| Very large files | `max_features` cap; payload size capped by the query's `max_rows` (§9.9) |
| Payload size | Full polygons are large; see §9.9 |
| Non-convex/holes | Handled by `geo_contains` (GeoPoly would not); the optional `_rtree` index is bbox-only, which is exact-preserving with the two-step pattern |

### 9.9 Payload size (important)

Raw polygon geometry is large. A 5,000-polygon result can be megabytes of JSON, which then
flows into the HDVB payload, the dashboard frame, and any snapshot publish.

Guidance:
- **Cap** with `max_rows` / `max_features`, and say so in the prompt.
- **Prefer aggregate or simplified shapes**: return `centroid_lon/centroid_lat` for marker
  maps, or a `geo_simplify(geometry, tol)` (Phase 3) for outlines.
- The results table renders `geometry` as text, which is ugly but truthful; the *chart* is
  the intended surface, so `render.entry: page` with a map is the recommended shape.

---

## 10. What the model sees

Two strings change. Everything else in the engine's prompt assembly is untouched.

**1. The dialect hint** (`SQLDialectHint`, per source type):

```
SQLite (in-memory). One table per file.
Tables: sales, regions, budget.
GeoJSON tables carry: feature_id, geom_type, geometry (GeoJSON text), properties_json,
bbox_min_lon, bbox_min_lat, bbox_max_lon, bbox_max_lat, centroid_lon, centroid_lat,
plus one column per feature property.
Spatial helpers: geo_contains(geometry, lon, lat), geo_bbox_overlap(geometry, min_lon,
min_lat, max_lon, max_lat), geo_distance_km(lon1, lat1, lon2, lat2), geo_area_km2(geometry),
geo_length_km(geometry). Prefer a bbox test on bbox_* before an exact geo_* predicate.
A KML-style basemap is just another file: join or cross-join it and draw it first.
Render maps with d3.geoPath (declare library d3; there is no network, so no tile servers).
```

**2. The schema** (`GetSchema`) — ordinary `DataSchema.Tables`, one per file, with row
counts and per-file descriptions, so `introspect_schema` and the schema section of the
system prompt work unchanged. Table descriptions come from `files[].description` merged
with `DataSourceConfig.TableDescriptions` (user-authored wins).

No new tools. `introspect_schema`, `query_database`, `write_query`, `preview_vizpage` all
work as-is.

---

## 11. HDVB/1 impact

**None structurally.** This is worth stating precisely, because it is the strongest
argument for the design: a multi-file source is *one connection with more tables*, and
HDVB already models that.

| HDVB section | Impact |
|---|---|
| §4.3 `connection` / `dialect` | unchanged — a file set is one connection, one dialect |
| §5.8 dialect list | `sqlite` already exists; `DialectForDataSource` gains `case "files": return "sqlite"` |
| §8.9.2 catalog | one entry, `driver: files`, `dsn: "file-set://<name>"` (no credential, by construction), `dialect: sqlite`, `read_only: true` |
| §8.9.3 resolution | unchanged; in-connection joins are *allowed*, cross-connection joins remain forbidden |
| §8.9.4 discovery | unchanged (name + dialect). Table discovery is **not** a catalog concern — the builder uses `introspect_schema` |
| §6 sandbox | unchanged; the page is still network-free, and maps render from query rows with `d3` |
| §7 payload | unchanged; geometry arrives as TEXT columns and is subject to `max_rows` |
| §10 signed links | unchanged |
| §11 extensions | if a host wants to advertise tables, it should use an `x-tables:` key (§11 extension rule), not a new normative field |

Example catalog entry:

```yaml
connections:
  sales_files:
    driver: files
    dsn: "file-set:///Users/bob/data"
    dialect: sqlite
    read_only: true
    max_rows: 10000
    # informational only; the schema comes from introspection
    x-tables: [sales, regions, budget]
```

**Portability.** A bundle authored against a file set is `dialect: sqlite` and references
table names/columns that exist only in that host's file set (or an equivalent connection).
That is exactly the HDVB contract: name the connection, let the host resolve it. The
file-set columns are a *virtual schema contract* — a host could satisfy it with real SQLite
tables, or (future) a PostGIS host implementing the same `geo_*` functions.

**Publishing.** Snapshot mode bakes the rows into the bundle and is portable and correct.
**Live mode cannot work** — Online has no access to the user's files. The publish dialog
should disable Live for file-set sources and explain why.

**Export.** `BuildVizPageBundle(id, includeData=false, …)` is unaffected: the exported HDVB
bundle carries queries and a connection *name*, never a file path (see §15).

---

## 12. UI

### 12.1 Create / edit a file set

Settings → Data Sources → New → type **"Files (CSV, Excel, JSON, GeoJSON)"**:

```
┌──────────────────────────────────────────────────────────────────────┐
│ Name: [Reference Data                                              ] │
│ Type: [Files (CSV, Excel, JSON, GeoJSON)                         ▾] │
│                                                                      │
│ Files                              [+ Add file…]  (drop files here)  │
│ ┌──────────────────────────────────────────────────────────────────┐ │
│ │ 📄 sales_2024.csv      table [sales      ]  12,480 rows   [×]    │ │
│ │    └ options: header ☑  delimiter [auto ▾]                       │ │
│ │ 🗺 regions.geojson     table [regions    ]   1,240 features [×]  │ │
│ │    └ geometry ☑  properties [flatten ▾]                          │ │
│ │ 📊 budget.xlsx         table [budget     ]       567 rows [×]    │ │
│ │    └ sheet [Q1 ▾]                                                │ │
│ └──────────────────────────────────────────────────────────────────┘ │
│                                                                      │
│ Preview  (on Save/Test)                                             │
│   sales   region TEXT, month TEXT, amount REAL         12,480 rows  │
│   regions name TEXT, region_code TEXT, geometry, bbox_*, centroid_* │
│   budget  item TEXT, q1_budget REAL                       567 rows  │
│                                                                      │
│ [Test connection]                                      [Save]       │
└──────────────────────────────────────────────────────────────────────┘
```

**How files get added** — three affordances, and one is a real constraint:

1. **Drag & drop** (primary). Wails v2.13 supports it but it must be switched on:
   `options.App{ DragAndDrop: &options.DragAndDrop{ EnableFileDrop: true } }` in `main.go`,
   then `runtime.OnFileDrop(ctx, func(x, y int, paths []string) { … })` in the frontend
   delivers **all dropped absolute paths at once**. This is the best multi-file UX.
2. **"+ Add file…"** — a native `OpenFileDialog`. **Caveat:** in Wails v2.13.0,
   `OpenDialogOptions` has **no multi-select field** (verified: `DefaultDirectory`,
   `DefaultFilename`, `Title`, `Filters`, `ShowHiddenFiles`, `CanCreateDirectories`,
   `ResolvesAliases`, `TreatPackagesAsDirectories` only). So this adds **one file per
   open**, repeatable. A multi-select is a v3 feature.
3. **Paste/edit a path** — the existing text-input affordance, kept as a fallback.

Per-file options are inline, revealed per row. Per-file validation (exists? readable? format
recognised? CRS ok?) is reported inline, and "Test connection" runs the full
materialisation + introspection so the column list above is real, not a guess.

New binding: `PickDataFiles() ([]string, error)` wrapping `runtime.OpenFileDialog` with a
multi-format filter (`*.csv;*.tsv;*.json;*.jsonl;*.ndjson;*.geojson;*.xlsx`), returning a
one-element slice today and many when Wails supports it.

### 12.2 List card

```
Reference Data
📁 Files · sales_2024.csv, regions.geojson, budget.xlsx · 14,287 rows
```

(Replaces the single-line `📄 {file_path}` detail for this type.)

### 12.3 What the UI must not offer

- **Live publish** for a file-set source → disabled, with the reason.
- Anything that implies the files are copied or uploaded (they are referenced, not moved).

---

## 13. Back-compatibility

- `csv_file` and `excel_file` **keep working unchanged**. Existing rows are never
  rewritten.
- New sources use `files`, including the one-file case (one type, one code path).
- `DialectForDataSource` already maps the legacy `csv`/`xlsx` tokens to `ansi`; add
  `files → sqlite`. (Note: the *types* today are `csv_file`/`excel_file` while the legacy
  mapping checks `csv`/`xlsx` — a latent inconsistency to tidy in the same change.)
- Optional convenience later: "Convert this CSV source into a file set" — a one-click
  rewrite of `extra` that leaves `id`, name and config alone. Not required for v1.

---

## 14. Performance

### 14.1 The cost model

Per query today: *load every file, then run one SELECT*. With F files and a dashboard that
runs Q queries per refresh, that is **F × Q loads**. For one 30 MB CSV and 5 queries, that
is five full parses.

### 14.2 v1 (correct, simple)

Ship the straightforward version: materialise on every query, exactly like `csv_file` does
today. Add a visible per-query note in the build/preview log when materialisation exceeds a
threshold, so the cost is never invisible.

### 14.3 Phase 3/4 optimisation (two options, both already scoped)

- **Option 1 — in-process materialisation cache.** A small LRU (2 entries) of
  `*sql.DB` keyed by `sha256(paths + mtimes + sizes + options)`, with a short TTL. Identical
  queries in one dashboard refresh reuse one database. Invalidation is automatic because the
  key includes mtime+size.
- **Option 2 — on-disk read-only SQLite cache (Variant F).** Materialise the file set once
  into `~/.yourql/cache/fileset-<hash>.db`, then let the *standard* `database/sql` path run
  the query: `OpenDriver()="sqlite"`, `BuildDSN="file:…?mode=ro&immutable=1"`. This removes
  the need for `NativeParamQuerier` entirely and gives parameter binding, row caps and
  timeouts for free — at the cost of a cache lifecycle (build, invalidate, prune, explain).

Recommendation: **1 then 2**, and only when measurements justify them. Both are drop-in
behind the same `FilesDriver` surface.

### 14.4 Limits

| Limit | Value | Behaviour on breach |
|---|---|---|
| Per-file rows | `max_rows` (default 1,000,000) | load stops; a **warning** is returned as query metadata (§16) |
| GeoJSON features | `max_features` (default 50,000) | same |
| Total bytes materialised | ~256 MB | refuse with a clear message suggesting a smaller extract |
| Result rows | existing `max_rows` / `applyDefaultLimit` | unchanged |

---

## 15. Security & privacy

| Concern | Position |
|---|---|
| Read-only | Enforced before the driver runs (`engine.ValidateReadOnlySQL`); files are opened read-only; nothing is written to the user's files |
| Paths | Absolute or `~`-relative **local** paths only. `http(s)://`, `file://` and UNC-style remote paths are rejected — no SSRF, no network, reproducible |
| Remote/cloud sources | Out of scope by design (§18); this is a *local files* feature |
| Credentials in bundles | A file set has none by construction; a `file-set://` DSN is not a secret. HDVB §8.9 already forbids credentials in a catalog DSN |
| Path leakage | Paths never enter the HDVB payload, a published bundle, or a log line beyond the local diagnostic log |
| Published dashboards | Snapshot only (§11); the user consents before data leaves the machine (existing flow) |
| Malicious files | Parsing is bounded (row/byte caps); malformed input produces an error, never a panic. Coordinates are validated as finite numbers |
| `geo_*` registration is global | Process-wide, pure, side-effect free; documented as available on SQLite-backed sources |

---

## 16. Edge cases and error messages

Every message names **which file** and **what was expected** — a file set is many things at
once, so "the data source failed" is useless.

| Case | Message |
|---|---|
| File missing | `sales_2024.csv not found at /Users/bob/data/sales_2024.csv` |
| Permission denied | `cannot read regions.geojson: permission denied` |
| Extension vs content mismatch | `budget.xlsx looks like CSV; set format: csv or pick the right file` |
| Empty CSV / no header | `sales_2024.csv has no header row; set header: false to use col_1…col_n` |
| Non-FeatureCollection GeoJSON | `regions.geojson has no FeatureCollection; found a bare geometry (wrap it in a Feature)` |
| Non-4326 CRS | `regions.geojson declares CRS EPSG:3857; only EPSG:4326 is supported` |
| Malformed JSON | `budget.json is not valid JSON at line 42` |
| Duplicate table names | resolved silently (`sales_2`) and **reported** in the Test output |
| Row cap hit | query metadata note: `sales: loaded first 1,000,000 of 3,214,558 rows` |
| Geometry predicate on a non-geometry column | SQLite returns NULL/false; the empty result is explained by the schema hint (no geometry columns ⇒ no `geo_*` use) |

---

## 17. Testing and acceptance

**Unit**
- `extra` parse/serialise round-trip; unknown keys preserved.
- Table naming: sanitisation, collisions, Excel sheet expansion, reserved-name prefixing.
- Each loader: CSV (delimiter/BOM/header), TSV, JSON/JSONL (`json_path`), Excel (one/many sheets), GeoJSON (Point/Line/Polygon/MultiPolygon, mixed, nullable, nested properties).
- GeoJSON property typing and the mixed-type → TEXT fallback.
- `geo_contains` (square, polygon with a hole, multipolygon, point on the boundary), `geo_bbox_overlap`, `geo_distance_km` (known city pairs ±0.5%), `geo_area_km2`, `geo_valid`.
- `introspect_schema` reports every table, every column, and the reserved geometry columns.
- Read-only: an `INSERT` is rejected **before** any file is opened.

**Integration**
- Fixture set `{sales.csv, regions.geojson}`: a property join and a spatial join through the
  real `ExecuteSQLWithParams` with `args` (proving `NativeParamQuerier` works).
- A parameterised dashboard query (`WHERE month = {{month}}`) that returns different rows
  for two parameter values — the core HDVB parameter path over a file set.
- `GetSchema` row counts match reality for each loader.

**Dashboard / HDVB**
- Build a page from the file set, preview, save, export the bundle.
- Assert the exported `manifest.yaml` names `connection:` + `dialect: sqlite` and contains
  **no path** anywhere in the bundle.
- Render a map page with `d3` and assert the payload carries geometry text and the frame
  makes no network request (existing sandbox check).

**Acceptance criteria**
1. A file set of CSV + Excel + JSON + GeoJSON introspects as N tables with correct columns and row counts.
2. A single SQL statement can join two files in the set.
3. A single SQL statement can join a point file to a polygon file with `geo_contains`.
4. A dashboard built on the set exports a valid HDVB bundle that carries no path and validates.
5. `csv_file` / `excel_file` sources behave exactly as before.

---

## 18. Non-goals

- **No remote URLs, cloud buckets, or databases-as-files in v1.** Local files only.
- **No writes** — never create, modify, or move a user's file.
- **No DuckDB / CGO.**
- **No runtime extension download** (DuckDB spatial, SpatiaLite).
- **No live-publish** for file sets.
- **No spatial index rewrite in v1** (bbox columns + optional `_rtree` only).
- **No reprojection** beyond EPSG:4326.
- **No Parquet** (needs a reader dependency) and **no `sqlite`-file member** in v1.
- **No cross-connection joins** (an HDVB rule, unchanged).

---

## 19. Open questions

1. **Type key.** `files` (recommended, shortest, pairs with the float `Files` label) vs
   `file_set` vs `multi_file`? This name becomes part of `DialectForDataSource`, the UI, and
   any future catalog `driver:` value.
2. **One type or two?** Should the UI keep three file types (`csv_file`, `excel_file`,
   `files`) or collapse to `files` for all new sources? (Recommend: one type for new
   sources; legacy types preserved for existing rows.)
3. **Storage.** `extra.files` (recommended, no migration) vs a `data_source_files` table
   (better for per-file metadata, sharing, and a future schema cache). The JSON schema in
   §5.2 is deliberately row-shaped so the migration is mechanical.
4. **Geometry column name.** `geometry` (matches GeoJSON) vs `geom` (matches PostGIS
   habit). Recommend `geometry`.
5. **Do we publish the `geo_*` contract?** As the first genuinely non-ANSI helper family,
   should it be documented in HDVB as an *extension* (`x-yourql-geo`) so other hosts can
   advertise compatibility? Or kept as a YourQL host feature?
6. **Precompute centroids?** Cheap and convenient, but wrong for some purposes (a
   multipolygon's centroid can land in the sea). Alternative: centroid only for simple
   polygons, else bbox centre, plus `geo_centroid_*` for the truth.
7. **`_rtree` companions by default or opt-in?** Disk/time cost vs query speed.
8. **Managed copies.** A "copy files into `~/.yourql/files/<source>/`" mode would make
   dashboards reproducible and publishable as data, at the cost of disk and confusion about
   which copy is authoritative.
9. **Wails multi-select.** Until v3, is drag & drop + single-file add acceptable, or do we
   build an in-app directory browser (a `ListDirectory` binding) for multi-file selection?

---

## 20. Phasing

| Phase | Deliverable | Notes |
|---|---|---|
| **1** | `files` type, `extra.files`, CSV/TSV/Excel/JSON loaders, CSV/Excel/JSONL tables, `NativeQuerier` + **`NativeParamQuerier`**, schema introspection, per-file errors | No spatial work; validate the join story end-to-end |
| **2** | UI: drag & drop (`main.go` + `OnFileDrop`), "+ Add file…", per-file options, preview, list card | Needs `EnableFileDrop` |
| **3** | **GeoJSON**: geometry columns, property flattening, `geo_*` functions, prompt/hint text, `d3` map guidance, payload-size caps | The headline feature |
| **4** | Optimisation: in-process materialisation cache, then (optionally) the on-disk read-only cache | Behind measurement |
| **5** | Nice-to-haves: `geo_simplify`, `_rtree` companions, `sqlite`-file members, Parquet, managed copies, "convert CSV source" | Individually shippable |

---

## Appendix A — Proposed Go shapes (illustrative, not final)

```go
// pkg/services/data_files.go (new)

type FilesExtra struct {
    Version int         `json:"version"`
    Files   []FileEntry `json:"files"`
}

type FileEntry struct {
    ID          string `json:"id"`
    Table       string `json:"table,omitempty"`
    Path        string `json:"path"`
    Format      string `json:"format,omitempty"`   // csv|tsv|json|jsonl|geojson|xlsx
    Description string `json:"description,omitempty"`
    Header      *bool  `json:"header,omitempty"`
    Delimiter   string `json:"delimiter,omitempty"`
    Encoding    string `json:"encoding,omitempty"`
    Sheet       string `json:"sheet,omitempty"`
    JSONPath    string `json:"json_path,omitempty"`
    MaxRows     int    `json:"max_rows,omitempty"`
    MaxFeatures int    `json:"max_features,omitempty"`
    Properties  string `json:"properties,omitempty"` // flatten|json
    Geometry    *bool  `json:"geometry,omitempty"`
    Columns     []ColumnOverride `json:"columns,omitempty"`
}

// FilesDriver implements DBDriver + NativeQuerier + NativeParamQuerier.
type FilesDriver struct{}

func (d *FilesDriver) TypeKey() string               { return "files" }
func (d *FilesDriver) OpenDriver() string            { return "sqlite" }
func (d *FilesDriver) BuildDSN(*models.DataSource) (string, error) {
    return "file::memory:?cache=shared", nil
}
func (d *FilesDriver) GetSchema(c *models.DataSource) (*DataSchema, error) { /* materialise + introspect */ }
func (d *FilesDriver) QueryRowsNativeParams(c *models.DataSource, sql string, args []any) ([]string, [][]any, error) { /* … */ }
```

```go
// pkg/services/geo_functions.go — registered once at startup (process-global).
func RegisterGeoFunctions() {
    sqlite.MustRegisterDeterministicScalarFunction("geo_contains", 3, geoContainsFn)
    sqlite.MustRegisterDeterministicScalarFunction("geo_bbox_overlap", 5, geoBBoxOverlapFn)
    sqlite.MustRegisterDeterministicScalarFunction("geo_distance_km", 4, geoDistanceKmFn)
    sqlite.MustRegisterDeterministicScalarFunction("geo_area_km2", 1, geoAreaKm2Fn)
    sqlite.MustRegisterDeterministicScalarFunction("geo_length_km", 1, geoLengthKmFn)
    sqlite.MustRegisterDeterministicScalarFunction("geo_valid", 1, geoValidFn)
}
```

## Appendix B — Reserved GeoJSON column names

`feature_id`, `geom_type`, `geometry`, `properties_json`, `bbox_min_lon`, `bbox_min_lat`,
`bbox_max_lon`, `bbox_max_lat`, `centroid_lon`, `centroid_lat`.

A property key that sanitises to one of these is prefixed `prop_`.
A future `<table>_rtree` companion is reserved at the table-name level (`<table>_rtree`).

## Appendix C — Worked example (S1 end-to-end)

**Setup** — one data source `Reference Data` (`files`) with `sales_2024.csv` and
`us_states.geojson`.

**Ask** — "Show 2024 revenue by state on a map."

**The builder model sees** (via `introspect_schema`):

```
sales      region_code TEXT, month TEXT, amount REAL            — 12,480 rows
us_states  name TEXT, stusps TEXT, geometry TEXT, properties_json TEXT,
           bbox_min_lon REAL, bbox_min_lat REAL, bbox_max_lon REAL, bbox_max_lat REAL,
           centroid_lon REAL, centroid_lat REAL                  — 56 features
```

**It writes** (`queries/revenue_by_state.sql`):

```sql
-- yourql:query revenue_by_state
SELECT s.stusps AS state_code,
       s.name    AS state_name,
       SUM(f.amount) AS revenue,
       s.centroid_lon AS lon,
       s.centroid_lat AS lat,
       s.geometry     AS geometry,
       s.bbox_min_lon AS bbox_min_lon,
       s.bbox_min_lat AS bbox_min_lat,
       s.bbox_max_lon AS bbox_max_lon,
       s.bbox_max_lat AS bbox_max_lat
FROM   us_states s
LEFT   JOIN sales_2024 f ON f.region_code = s.stusps AND f.month >= '2024-01'
GROUP  BY s.stusps
ORDER  BY revenue DESC;
```

**It writes** (`manifest.yaml`) — `connection: reference_data`, `dialect: sqlite`,
`queries: [{name: revenue_by_state}]`, `libraries: [{id: d3, version: 7.9.0}]`,
`render: {entry: page}`.

**It writes** (`index.html`) — builds a `FeatureCollection` from the rows, projects with
`d3.geoMercator().fitExtent(...)`, paints a choropleth by `revenue`, and draws a hover
tooltip. No network, no tiles.

**Export** — the HDVB bundle contains `manifest.yaml`, `queries/revenue_by_state.sql`,
`index.html` and `lib/d3@7.9.0`. It contains **no file path**, and it runs on any host whose
catalog exposes a `reference_data` connection with those two tables — or, in snapshot mode,
on any host at all.

---

## Document control

| | |
|---|---|
| Name | Multi-File Data Sources (incl. GeoJSON) |
| Status | Proposal — no implementation started |
| Supersedes | Phase B of `FILES_ENHANCEMENT.md` (DuckDB for files) |
| Verified facts | `modernc.org/sqlite@v1.53.0` = SQLite 3.53.2 with `RTREE`/`GEOPOLY`/`JSON1`/`MATH`/`FTS5`; `geopoly_contains_point` present; `RegisterScalarFunction` is process-global; Wails v2.13.0 `OpenDialogOptions` has no multi-select but `DragAndDrop.EnableFileDrop` + `runtime.OnFileDrop` exists; `d3@7.9.0` already in the viz asset registry |
| Touches (if built) | `pkg/services/data_files.go` (new), `pkg/services/geo_functions.go` (new), `pkg/services/db_registry.go`, `pkg/services/vizpages.go` (`DialectForDataSource`), `pkg/models/db_connection.go` (`FilesExtra`), `frontend/.../DatabasesTab.svelte`, `app.go` (file picker binding), `main.go` (enabled file drop) |

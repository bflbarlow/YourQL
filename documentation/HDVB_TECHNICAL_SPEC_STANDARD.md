# Data Visualization in HTML Bundle Spec (HDVB) — Technical Specification

> **Status:** Proposed design. Not implemented yet.
> **Version:** HDVB/1 (`hdvb: 1`)
> **Purpose:** Define a **bundle**: a self-contained folder of files that a tiny
> server can drop in and serve as a data-driven web page, with no per-bundle
> code on the server.
>
> A bundle is a manifest plus three kinds of content:
>
> 1. a **manifest** (`manifest.yaml`) — the only required file;
> 2. a **page** (`index.html`) — one complete HTML+CSS+JS document;
> 3. one **query file per query** (`queries/<name>.sql`) — read-only SQL;
> 4. optional **libraries** and **assets**.
>
> The host reads the manifest, runs the queries read-only, hands the results to
> the page, and renders it. **No LLM is involved in a refresh.**
>
> This document is self-contained. It does not depend on any
> application-specific documentation.
>
> **This revision is deliberately small.** Earlier drafts modelled a bundle as
> exactly three canonical files (one SQL file with `-- bundle:query` markers, one
> HTML, one YAML) and pushed every host concern — chrome, export, print, access,
> publishing, i18n — into the manifest. That made the format hard to author and
> the manifest enormous. This revision keeps the manifest to the facts a *bundle*
> owns and leaves host policy to the host. Query files, not markers.

---

## Table of contents

1. [Overview](#1-overview)
2. [Conformance and terminology](#2-conformance-and-terminology)
3. [The bundle](#3-the-bundle)
4. [The manifest (`manifest.yaml`)](#4-the-manifest-manifestyaml)
5. [Query files (`queries/*.sql`)](#5-query-files-queriessql)
6. [The page (`index.html`)](#6-the-page-indexhtml)
7. [The payload](#7-the-payload)
8. [The host](#8-the-host)
9. [Security](#9-security)
10. [Signed links and sharing](#10-signed-links-and-sharing)
11. [Extensions](#11-extensions)
12. [Versioning and compatibility](#12-versioning-and-compatibility)
13. [Worked example](#13-worked-example)
- [Appendix A — Manifest JSON Schema](#appendix-a--manifest-json-schema)
- [Appendix B — Payload JSON Schema](#appendix-b--payload-json-schema)
- [Appendix C — Error codes](#appendix-c--error-codes)
- [Appendix D — Library registry](#appendix-d--library-registry)
- [Appendix E — Validation checklist](#appendix-e--validation-checklist)
- [Appendix F — Driver option portability](#appendix-f--driver-option-portability)

---

## 1. Overview

### 1.1 The one-sentence definition

**A bundle is a folder containing a `manifest.yaml`, an `index.html`, and one
read-only `.sql` file per query; a host executes the queries and renders the
page with the results.**

```
monthly-revenue/
├── manifest.yaml          # REQUIRED: name, connection, parameters, libraries
├── index.html             # the page
├── queries/
│   ├── revenue_by_region.sql
│   └── orders_by_month.sql
├── lib/                   # optional: vendored libraries
└── assets/                # optional: images, fonts, GeoJSON
```

### 1.2 Goals

- **Drop-in.** Copy a folder under the host's bundles root and it works. No
  registration, no per-bundle code.
- **Tiny server.** A conformant host is a directory scanner, a read-only SQL
  runner, and a static responder. Nothing else is required.
- **Deterministic.** A run is the same SQL against the same parameters. The page
  is plain web code. Refreshing never calls a model.
- **Read-only by construction.** A bundle can only read. Writes are rejected
  before execution.
- **Generic.** The core is "a page plus the data it draws". A chart, a table,
  or any other data-driven page is the same shape.
- **Portable.** A bundle is a folder or a zip. It contains no secrets, and any
  connection shape it carries (`datasources`, §4.7) is optional and non-secret.

### 1.3 Non-goals

- Not a writing tool. There is no path to `INSERT`, `UPDATE`, or DDL.
- Not a BI engine. Aggregation, joining, and shaping happen in SQL or in the
  page's JavaScript.
- Not a chart library. The page uses any library it declares.
- Not a UI kit. The host renders host chrome at its discretion; the page owns
  its own look.
- Not a scheduler. Interval/always-on refresh is a host feature, not a bundle
  feature.
- Not an access-control system. Who may view a bundle is host policy.

### 1.4 Design principles

1. **The folder is the unit.** Storage, refresh, migration, export, integrity,
   and publish all operate on the bundle folder (or its zip).
2. **Convention over configuration.** Sensible filenames are enough. Every
   manifest key beyond `hdvb` and `name` is optional.
3. **Files, not roles, inside the format.** A query is a file; the page is a
   file; an asset is a file. The manifest names the few things it must.
4. **The manifest is the only required file.** If everything else follows
   convention, the manifest can be three lines.
5. **The host owns policy.** Chrome, export, print, access, publishing, i18n,
   caching, and scheduling are the host's business. A bundle MAY carry hints in
   `extensions`.
6. **Read-only at the boundary.** Validation happens before execution, on every
   statement, every time.

### 1.5 What "drop and it works" means

A conformant host that starts with an empty bundles root:

1. copies `monthly-revenue/` into the bundles root;
2. discovers `manifest.yaml`, the queries, and the page;
3. validates the bundle (and refuses to serve it if invalid);
4. serves it at a URL derived from the folder name.

No restart, no registration, no configuration, no rebuild.

---

## 2. Conformance and terminology

### 2.1 Normative language

- **MUST / MUST NOT / REQUIRED / SHALL**: absolute requirement.
- **SHOULD / SHOULD NOT / RECOMMENDED**: strong recommendation; a host MAY
  deviate only with a documented reason.
- **MAY / OPTIONAL**: genuinely optional.

### 2.2 Definitions

| Term | Meaning |
|---|---|
| **Bundle** | A folder (or zip) containing a `manifest.yaml` and the files it references. The unit of storage, refresh, migration, export, and integrity. |
| **Manifest** | `manifest.yaml`, the bundle's only required file, listing identity, connection, queries, parameters, and libraries. |
| **Entry** | The page document (`index.html` by default). |
| **Query** | A single read-only SQL statement in its own file under `queries/`. |
| **Query name** | The file stem, e.g. `queries/revenue.sql` → `revenue`. |
| **Page** | The entry document plus the libraries and assets it inlines. |
| **Payload** | The JSON object the host hands the page: the results of every query, plus parameters and run metadata. |
| **Host** | The program that discovers, validates, executes, and serves bundles. |
| **Run** | One execution of every query in a bundle against one parameter set. |
| **Result** | The columns and rows a single query returns. |

### 2.3 Conformance

**A bundle is conformant** when it:

- has a `manifest.yaml` at its root that parses and validates (§4.6);
- has an entry document (§3.2) that exists and is a complete HTML document;
- has at least one query file, and every query file is a single read-only
  statement (§5.3);
- declares every library the page uses (§6.3);
- references only files that exist inside the bundle (no `..`, no URLs).

**A host is conformant** when it:

- discovers bundles by convention (§3.3) and validates before serving;
- executes every statement through a read-only validator (§8.3);
- binds parameters as driver arguments and never interpolates them (§5.4);
- delivers a payload matching Appendix B;
- fails closed: an invalid or unservable bundle produces an error, never a
  silent partial render.

There is **one** conformance level. A host MAY implement extra capabilities
(caching, exports, publishing, scheduling); those do not change what a
conformant bundle is. **Sharing is optional**: a host that offers signed links
MUST follow §10; a host that serves only authenticated or public bundles MAY
ignore it.

---

## 3. The bundle

### 3.1 Layout

```
<bundle-root>/                 # folder name is the bundle id
├── manifest.yaml              # REQUIRED — the only required file
├── index.html                 # the page (entry; name is configurable)
├── queries/                   # one .sql file per query (REQUIRED: ≥ 1 query)
│   ├── revenue_by_region.sql
│   └── orders_by_month.sql
├── lib/                       # optional: vendored libraries
│   └── chart.umd.min.js
└── assets/                    # optional: images, fonts, GeoJSON
    ├── logo.svg
    └── world.geo.json
```

The manifest, the entry, and the `queries/` directory live at the bundle root.
An entry MAY live in a subdirectory if the manifest says so (`entry: html/index.html`);
a query file MAY live anywhere if the manifest names it (`file:`).

### 3.2 Files

| Path | Required | Role |
|---|---|---|
| `manifest.yaml` | **yes** | The bundle's identity, connection, queries, parameters, and libraries. |
| Entry (default `index.html`) | **yes** | One complete HTML document containing its own markup, styles, and scripts. |
| `queries/<name>.sql` | **yes** (≥ 1) | One read-only SQL statement per file. |
| `lib/<file>` | no | A vendored library file a query or the page needs. Resolved by the library registry (§6.3). |
| `assets/<file>` | no | Author assets referenced by the page (images, fonts, GeoJSON, JSON). |
| `manifest.json` | no | Host-written index (file hashes, query names, bundle hash). |
| `data.json` | no | Host-written snapshot of the last successful payload. |

Only `manifest.yaml`, the entry, and the query files are authored by hand.
`manifest.json` and `data.json` are host-written and MUST NOT be hand-edited.

### 3.3 Discovery and identity

- A host serving from a directory treats **every immediate subdirectory that
  contains a `manifest.yaml`** as one bundle. It MUST NOT descend into a
  bundle's subdirectories looking for nested bundles.
- The **bundle id** is the directory name. The manifest has no `id` field.
- The bundle id MUST be unique within a host. A duplicate is a load error
  (`duplicate_id`); the host MUST skip the second bundle and flag the conflict.
- **All paths** in a bundle (manifest values, page references) are relative to
  the **bundle root**, never to the entry's directory. Paths use `/`.
- Ids MUST match `^[a-z0-9]+(?:-[a-z0-9]+)*$` (lowercase slug).

### 3.4 Packaging: folder or zip

A bundle is delivered as a **folder** or a **zip archive of that folder**. Both
are canonical; the layout inside is identical. A zip MUST NOT contain absolute
paths, `..` segments, or more than one top-level directory. A host that accepts
zips MUST reject unsafe member paths before extraction. A host MUST also reject
(`unsafe_archive`) symlinks and hard links, duplicate member paths, and archives
whose declared uncompressed size or compression ratio exceeds the limits of §8.7
(zip-bomb defence).

### 3.5 The bundle hash

The bundle hash identifies a bundle's exact content. It is:

```
hash = "hdvb1:" + hex( sha256( for each bundled file X, sorted by path:
                              X.path + 0x00 + X.bytes + 0x00 ) )
```

- "Bundled files" are the manifest, the entry, every query file, every library
  file, and every asset — i.e. the files a bundle author controls.
- **Host-written files are excluded** (`manifest.json`, `data.json`), so adding
  a snapshot does not change the hash.
- **Text files** are those with extension `.html .css .js .sql .yaml .yml .json
  .svg .txt .md`. For hashing, a text file's CRLF is normalized to LF. Every
  other file is **binary** and hashed byte-for-byte.
- Paths use `/` separators, are NFC-normalized, and are sorted by their UTF-8
  byte order.
- `X.path` is relative to the bundle root, with no leading `./`.
- The hash is recorded in `manifest.json` and in the payload. It keys caches
  and marks a published snapshot as stale when superseded.

---

## 4. The manifest (`manifest.yaml`)

The manifest is the canonical metadata for the bundle. It should be small.
Everything it does not declare is either a convention (§4.5) or host policy
(§8.5).

### 4.1 Encoding and parse rules

- UTF-8, no BOM, one YAML 1.2 document.
- A host MUST parse in **strict mode**: an unknown field is an **error**, not
  silently ignored. Typos must fail loudly.
- Anchors and aliases MUST be resolved before validation.
- The host MUST NOT rewrite the manifest text; it feeds the bundle hash (§3.5).

### 4.2 The whole manifest

A complete manifest for the worked example. Every key except `hdvb` and `name`
is optional.

```yaml
hdvb: 1                       # REQUIRED — format version
name: Monthly revenue        # REQUIRED — display name
description: Revenue by region and month.

connection: main             # logical connection; the host maps it to a real DB
dialect: postgres            # SQL dialect the queries are written in
entry: index.html            # the page; default is index.html

# Optional. Omit entirely to auto-discover queries/*.sql.
queries:
  - name: revenue_by_region
  - name: orders_by_month
    max_rows: 5000
    timeout_seconds: 60

parameters:                  # bound into SQL as {{name}}
  - name: start_month
    type: date
    default: "2026-01-01"
    label: From month
  - name: organization_id    # part of the signed access grant (§10)
    type: identifier
    immutable: true

libraries:                   # resolved from the registry and inlined
  - id: chart.js
    version: "4.4.1"

datasources:                 # optional sanitized connection descriptors (§4.7)
  - name: main               # matches `connection:` / queries[].connection
    driver: postgres         # engine family
    dialect: postgres        # defaults to the driver's natural dialect
    label: Analytics warehouse
    host: db.example.com     # non-secret; MAY be omitted when shared (§8.9.9)
    port: 5432
    database: analytics
    prompts:                 # what a viewer must collect; NEVER values
      - { name: username, type: string, default: analytics_ro }
      - { name: password, type: secret }

meta:                        # freeform; the host may display it
  tags: [revenue, finance]

extensions:                  # x-* keys; the host ignores unknown ones
  x-acme:
    workspace: finance
```

### 4.3 Field reference

| Field | Type | Required | Constraints | Default | Meaning |
|---|---|---|---|---|---|
| `hdvb` | integer | **yes** | must equal `1` | — | Format version. |
| `name` | string | **yes** | 1–200 chars | — | Display name. |
| `description` | string | no | ≤ 2000 chars | `""` | Short description. |
| `connection` | string(identifier) | no | identifier | `main` | Logical connection for every query that does not override it. |
| `dialect` | string | no | `ansi` / `postgres` / `mysql` / `sqlite` / `mssql` / `bigquery` / `snowflake` / `duckdb` | `ansi` | SQL dialect of every query that does not override it (§5.8). |
| `entry` | string(path) | no | relative, no `..` | `index.html` | The page document. |
| `queries` | array&lt;QuerySpec&gt; | no | see §4.4 | discovered | Query declarations. Omit to discover `queries/*.sql`. |
| `parameters` | array&lt;ParameterSpec&gt; | no | §4.4 | `[]` | Page-level parameters, bound into SQL. |
| `libraries` | array&lt;LibrarySpec&gt; | no | §6.3 | `[]` | Public JS/CSS libraries to inline. |
| `datasources` | array&lt;DataSourceSpec&gt; | no | §4.7 | `[]` | Sanitized connection descriptors; declare what a viewer must prompt for (§8.9). |
| `meta` | map | no | freeform | `{}` | Non-normative metadata (`tags`, `author`, `license`, `homepage`, …). |
| `extensions` | map | no | keys start `x-` | `{}` | Host-specific data (§11). |

**`QuerySpec`**

| Field | Type | Required | Constraints | Default | Meaning |
|---|---|---|---|---|---|
| `name` | string(identifier) | **yes** | identifier, unique | — | Query name; the payload key. |
| `file` | string(path) | no | relative, no `..` | `queries/<name>.sql` | The SQL file. |
| `description` | string | no | ≤ 2000 chars | `""` | Human note. |
| `connection` | string(identifier) | no | must be known | manifest `connection` | Per-query override. |
| `dialect` | string | no | as manifest `dialect` | manifest `dialect` | Per-query override. |
| `types` | map&lt;column, type&gt; | no | type ∈ `int` `decimal` `float` `string` `bool` `date` `timestamp` `json` | inferred | Declared column types (§7.2). |
| `max_rows` | integer | no | 1–100000 | `1000` | Row cap; results are truncated, never error. |
| `timeout_seconds` | integer | no | 1–300 | `30` | Execution timeout. |
| `on_error` | string | no | `fail` / `skip` / `empty` | `skip` | How an error affects the run (§4.4). |

**`LibrarySpec`**

| Field | Type | Required | Meaning |
|---|---|---|---|
| `id` | string | **yes** | Registry key, e.g. `chart.js`. |
| `version` | string | no | Pinned version; defaults to the registry's current version. |
| `global` | string | no | Browser global the library defines; defaults to the registry's. |

### 4.4 ParameterSpec and query semantics

`ParameterSpec` is the shape of a declared parameter.

| Field | Type | Required | Constraints | Default | Meaning |
|---|---|---|---|---|---|
| `name` | string(identifier) | **yes** | identifier | — | Placeholder name (`{{name}}`). |
| `type` | string | **yes** | `string` / `integer` / `number` / `boolean` / `date` / `datetime` / `time` / `date_range` / `datetime_range` / `enum` / `list` / `identifier` / `column` / `table` | — | Value type. |
| `label` | string | no | ≤ 100 chars | `name` | Display label. |
| `description` | string | no | ≤ 2000 chars | `""` | Help text. |
| `default` | string | no | — | `""` | Used when the value is absent or empty. |
| `required` | boolean | no | — | `false` | Empty value is a `missing_parameter` error. |
| `multiple` | boolean | no | — | `type == list` | Multi-value binding (`IN (...)`). |
| `options` | array&lt;string&gt; | no | — | `[]` | Allowed values for `enum`; the allowlist for `identifier`/`column`/`table`. |
| `min` | number | no | — | — | Advisory lower bound. |
| `max` | number | no | — | — | Advisory upper bound. |
| `placeholder` | string | no | ≤ 200 chars | `""` | Input placeholder. |
| `immutable` | boolean | no | — | `false` | Part of the signed access grant; a viewer cannot change it (§10). |

A control is inferred from the type: `enum` → select, `date` → date picker,
`list` → multi-select, `boolean` → checkbox, otherwise a text/number input. A
host MAY render parameters however it likes; a page that draws its own controls
MAY ignore the host's parameter bar entirely.

**Parameter classification.** Each parameter is either **immutable** — part of
the signed access grant — or **mutable**, a view control. Immutable parameters
are declared `immutable: true`; everything else is mutable. The bundle owns the
classification; the host owns the signing algorithm, secret, and lifetime
(§10).

**`on_error` semantics.** A run executes all queries independently.

- `fail` — any error in this query makes the overall run status `error`. Other
  queries still execute and their data is still delivered.
- `skip` — the query stays in the payload with `error` set and empty
  `columns`/`rows`; the run status is not affected by it.
- `empty` — the query appears with zero columns and rows and `error: null`
  (the error is swallowed; the host SHOULD log it).

A query is **never omitted** from the payload. Except under `empty`, every
per-query error is recorded in `payload.queries[name].error`.

**Parameter scope.** Page-level parameters are available to every query. HDVB/1
does not define query-scoped parameters; if a query needs different values,
declare the parameter at the page level and use it only where it applies.

### 4.5 Defaults

| Key | Default | Key | Default |
|---|---|---|---|
| `connection` | `main` | `queries[].max_rows` | `1000` |
| `dialect` | `ansi` | `queries[].types` | inferred |
| param `immutable` | `false` | param `multiple` | `type == list` |
| `entry` | `index.html` | `queries[].timeout_seconds` | `30` |
| `queries` | discover `queries/*.sql` | `queries[].on_error` | `skip` |
| `parameters` | `[]` | `LibrarySpec.version` | registry default |
| `libraries` | `[]` | `LibrarySpec.global` | registry default |

### 4.6 Validation

A manifest is valid when, at minimum:

1. `hdvb == 1` and `name` is present;
2. every key is known (strict mode) or under `meta`/`extensions`;
3. `connection` and every `queries[].connection` are non-empty identifiers;
4. `entry` and every `queries[].file` exist inside the bundle and contain no
   `..` or absolute path;
5. query names are unique and valid identifiers;
6. when `queries` is present it declares at least one query, and every declared
   query's file exists;
7. when `queries` is absent, `queries/*.sql` contains at least one file;
8. every parameter name is a valid identifier and unique; every
   `identifier`/`column`/`table` parameter has a non-empty `options` allowlist;
9. every library `id` exists in the host registry;
10. every `extensions` key starts with `x-`;
11. every `datasources[].name` is a valid identifier and unique, and each is a
    name referenced by `connection` or a `queries[].connection`;
12. every `datasources[]` `prompt` with `type: secret` has no `default`, and no
    `datasources[].options` key names a secret (`password`, `passwd`, `pwd`,
    `token`, `secret`, `key`, `credential`, `apikey`, `api_key`; case-insensitive).

The complete host checklist is Appendix E.

### 4.7 DataSourceSpec and PromptSpec

A bundle is portable because it names connections instead of embedding them
(§8.9). But a viewer that has **no preconfigured catalog** — a standalone HDVB
viewer opening a downloaded bundle — must still be able to bind the connection.
The optional `datasources` array solves this: it is a **sanitized connection
descriptor** that carries the non-secret shape of each connection and the list
of credentials the viewer must *collect*, so the viewer can read the bundle and
prompt for the missing parts.

A datasource descriptor is a **requirement**, never a working connection. It
MUST NOT contain a secret value: no password, token, private key, or a DSN that
embeds one. A `secret` prompt declares a field to prompt for; it never carries
its value.

```yaml
datasources:
  - name: main                    # matches `connection:` / queries[].connection
    driver: postgres              # engine family (placeholder syntax, §5.4)
    dialect: postgres             # default = the driver's natural dialect
    label: Analytics warehouse    # display label
    description: Read-only replica used by this dashboard.
    host: db.example.com          # non-secret; omit/redact when shared (§8.9.9)
    port: 5432
    database: analytics
    schema: public
    options:                      # non-secret driver options only
      sslmode: require
    read_only: true               # hint; the host enforces read-only (§8.3)
    prompts:                      # what the viewer must collect; NEVER values
      - name: username
        type: string
        label: Username
        default: analytics_ro     # a non-secret default is allowed
      - name: password
        type: secret              # MUST NOT carry a `default`
        label: Password
        required: true
```

**`DataSourceSpec`**

| Field | Type | Required | Constraints | Default | Meaning |
|---|---|---|---|---|---|
| `name` | string(identifier) | **yes** | unique; must be referenced by a connection | — | Logical connection name. |
| `driver` | string | **yes** | `^[a-z][a-z0-9_]*$` | — | Engine family (`postgres`, `mysql`, `sqlite`, …); determines the placeholder rewrite (§5.4). |
| `dialect` | string | no | as manifest `dialect` | driver's natural dialect | SQL dialect this connection speaks (§5.8). |
| `label` | string | no | ≤ 100 chars | `name` | Display label. |
| `description` | string | no | ≤ 2000 chars | `""` | Help text. |
| `host` | string | no | ≤ 253 chars | — | Host name or address. Non-secret; MAY be omitted or redacted (§8.9.9). |
| `port` | integer | no | 1–65535 | driver default | Port. |
| `database` | string | no | ≤ 200 chars | — | Database/catalog name. |
| `schema` | string | no | ≤ 200 chars | — | Default schema. |
| `options` | map&lt;string,string&gt; | no | value strings; key MUST NOT name a secret | `{}` | Non-secret driver options (e.g. `sslmode`, `charset`). |
| `read_only` | boolean | no | — | `true` | Hint; the host runs read-only regardless (§8.3). |
| `prompts` | array&lt;PromptSpec&gt; | no | — | `[]` | Fields the viewer must collect to bind; NEVER carries secret values. |

**`PromptSpec`**

| Field | Type | Required | Constraints | Default | Meaning |
|---|---|---|---|---|---|
| `name` | string(identifier) | **yes** | unique within the datasource | — | Field name (`username`, `password`, `token`, …). |
| `type` | string | **yes** | `string` / `secret` | — | `secret` MUST NOT carry a `default`. |
| `label` | string | no | ≤ 100 chars | `name` | Display label. |
| `description` | string | no | ≤ 2000 chars | `""` | Help text. |
| `required` | boolean | no | — | `true` | The binding is incomplete without it. |
| `default` | string | no | **forbidden when `type: secret`** | `""` | Non-secret prefilled value. |
| `options` | array&lt;string&gt; | no | — | `[]` | Allowed values; renders a select. |

**`options` are driver-specific.** A key is meaningful only in the context of
the datasource's `driver`. A host MUST NOT forward an `options` key to a DSN in
a position the driver would interpret as a session variable, an unknown
parameter, or an error; a key that does not apply to the driver MUST be ignored,
not fatal. Appendix F lists the portable keys and their per-driver mapping. In
particular, `sslmode` is a TLS-mode hint: a PostgreSQL connection may pass it
through, but a MySQL/MariaDB connection MUST map it to `tls` and MUST NOT emit
`sslmode` (MySQL would run `SET sslmode=…` and fail with `execution_error`).

**Collected values are transient.** A host that binds from a descriptor MUST
collect the prompted values at bind time, MUST keep them only in memory or the
host's secret store, and MUST NOT write them back into the bundle, the manifest,
or the payload, nor return them over the data channel. See §8.9.9.

---

## 5. Query files (`queries/*.sql`)

### 5.1 One file per query

Each query is **one file** containing **one SQL statement**. There are no
markers, no separators, and no ordering. The query name is the file stem.

```
queries/revenue_by_region.sql   →   query name "revenue_by_region"
queries/orders_by_month.sql     →   query name "orders_by_month"
```

This is the whole convention. A query that needs a different name or file
location is declared explicitly in the manifest (`queries[].name` / `.file`).

### 5.2 Encoding

- UTF-8, no BOM. Line endings MAY be LF or CRLF; the host MUST parse them
  equivalently and MUST normalize to LF for hashing (§3.5).
- Comments are preserved in the artifact and shown in any SQL block the host
  renders.
- A trailing `;` is permitted and stripped before execution. Anything after the
  single statement (a second statement, for example) is a validation error.

### 5.3 SQL rules

Every query file MUST be exactly one statement and MUST begin with `SELECT` or
`WITH` (after leading whitespace and comments). A host MUST validate every
statement with a read-only validator **before** execution, and MUST reject, at
minimum:

- any statement not starting with `SELECT` or `WITH`;
- `INSERT`, `UPDATE`, `DELETE`, `MERGE`, `UPSERT`, `REPLACE`, `DROP`, `ALTER`,
  `CREATE`, `TRUNCATE`, `GRANT`, `REVOKE`, `CALL`, `EXEC`, `ATTACH`, `VACUUM`,
  and write forms of `PRAGMA`;
- multiple statements in one file;
- `SELECT ... INTO`, `FOR UPDATE`, and di### 5.4 Parameters

- Placeholders use **`{{name}}`** (canonical). `:name` is accepted as an
  **alias** for compatibility, but new bundles SHOULD use `{{name}}`.
- The host MUST bind values as **driver arguments**. It MUST NOT interpolate
  them into SQL under any circumstance. `{{name}}` is *syntax*, not string
  substitution — it is compiled to a bound placeholder.
- A placeholder is recognized only in value position — never inside a string
  literal, a quoted identifier, or a comment. Unlike `:name`, `{{name}}` does
  not collide with PostgreSQL casts (`::`), `:=`, or other `:`-overloaded SQL
  syntax.
- The host rewrites `{{name}}` to the driver's placeholder syntax before
  binding:

| Driver | Placeholder |
|---|---|
| MySQL, MariaDB, SQLite, Snowflake, DuckDB | `?` |
| PostgreSQL, Redshift | `$1`, `$2`, … |
| SQL Server, BigQuery | `@p1`, `@p2`, … |

- When a placeholder appears more than once, positional drivers MUST supply one
  argument per occurrence.

**Absent and empty values.** A parameter with no supplied value and no
`default`, or an empty string, binds as SQL `NULL` (unless `required`, which is
a `missing_parameter` error). Values are converted to the declared `type`
before binding; failure is `invalid_parameter`. A `{{name}}` with no
declaration is `unknown_parameter`.

**Optional parameter idiom.** Bind `NULL` and test for it:

```sql
WHERE ({{status}} IS NULL OR status = {{status}})
```

**Dynamic identifiers.** `identifier`, `column`, and `table` parameters are
*structural*: they cannot be bound. The host MUST resolve the value against the
declared `options` allowlist, reject anything else (`invalid_parameter`), and
substitute the **quoted identifier** — never the raw value. This is the one
place a `{{...}}` token is replaced rather than bound, and the allowlist is the
security boundary.

### 5.5 Multi-value and ranges

- A `list` parameter binds to many values. The SQL uses one placeholder:
  `WHERE status IN ({{status_list}})`. The host expands it into one placeholder
  and one argument per value.
- An **empty list** MUST match zero rows. The host MUST rewrite the
  `IN (...)` to a false predicate rather than emit invalid `IN ()`.
- `date_range` / `datetime_range` use the wire form `<start>..<end>` (the host
  SHOULD also accept `<start>,<end>`). A range parameter `window` exposes two
  placeholders, `{{window_start}}` and `{{window_end}}`; the bare `{{window}}`
  is invalid for a range type (`unknown_parameter`). The range is half-open by
  convention (`>= start AND < end`); the SQL decides.
  ```sql
  WHERE created_at >= {{window_start}} AND created_at < {{window_end}}
  ```
- A `list` value on the wire is repeated keys (§8.6); inside a manifest
  `default` it is comma-separated, with `\,` escaping a literal comma.

### 5.6 Result shape

A result has **columns** (ordered) and **rows** (arrays ordered to match the
columns). The host MUST NOT reorder columns. Duplicate column names are
permitted; the `index` map keeps the first occurrence. Values are coerced per
§7.2.

### 5.7 Limits and timeouts

- Effective row cap = `min(queries[].max_rows, host connection limit, host
  global cap)`. Over the cap, the host MUST truncate and set
  `truncated: true` — truncation is not an error.
- The host MUST enforce `timeout_seconds` and abort with a `timeout` error.

### 5.8 Dialect and portability

SQL is not portable across engines, so a bundle declares the dialect its
queries are written in (`dialect`, default `ansi`; per-query override allowed).

- A host MUST know the dialect of each connection. If a query's dialect differs
  from its connection's (and is not `ansi`), the host MUST refuse the run with
  `dialect_mismatch`. An `ansi` query MAY run on any connection.
- A host MUST NOT translate SQL between dialects.
- To serve several engines, ship one bundle per dialect (or per-query `file`
  overrides), not a bundle that "mostly works".
- The placeholder rewrite (§5.4) and the `IN`-list expansion (§5.5) are the
  only transformations a host performs on SQL text.

---

## 6. The page (`index.html`)

### 6.1 Requirements

The entry is **one complete HTML document**:

- it declares `<!DOCTYPE html>` and a `<meta charset="utf-8">`;
- it contains all of its markup, CSS (`<style>`), and JavaScript
  (`<script>`) — a bundle with a page that is not self-contained is invalid;
- it references libraries only by their declared **global** (§6.3) and assets
  only by **relative bundle paths** (§6.4);
- it performs **no network requests** and opens **no host APIs** — it draws
  only from the payload (§7);
- it handles the loading, empty, and error states described in §6.5.

### 6.2 The runtime contract

The host MUST set `window.DataVizBundle` before the page's scripts run. The page
reads its data from it and never from a network response.

```js
window.DataVizBundle = {
  schema: "hdvb-payload/1",
  bundle: "monthly-revenue",          // bundle id
  hash:   "hdvb1:9f2c…",               // bundle hash (§3.5)
  name:   "Monthly revenue",
  run:    { at: "2026-12-10T09:00:00Z", status: "success",
            duration_ms: 42, row_count: 128 },
  params: { start_month: "2026-01-01" },
  queries: {
    revenue_by_region: {
      columns: ["region", "month", "revenue"],
      index:   { region: 0, month: 1, revenue: 2 },
      rows:    [["EMEA", "2026-01", 1234.5]],
      row_count: 1,
      truncated: false,
      error: null,
    },
  },

  // `ready` is REQUIRED; the methods below are optional and a page MUST
  // feature-detect them.
  ready: Promise,                     // resolves once the payload is delivered (§6.2.1)
  refresh: () => {},                  // re-run and re-deliver
  setParam: (name, value) => {},      // set a parameter and re-run
  on: (event, handler) => {},         // "ready" | "refreshed" | "error"
  escapeHtml: (v) => "",              // HTML-escape a value for innerHTML
};
```

`escapeHtml` is a convenience a host MAY provide so a page never hand-writes an
entity map. A hand-written map is a frequent source of JavaScript syntax errors
(the entity strings get written as raw characters), so authors SHOULD prefer
`DataVizBundle.escapeHtml` where available and MAY fall back to a plain
`textContent` assignment.

The payload delivered here is exactly the object in §7. `window.DataVizBundle`
is the payload augmented with the methods above; the methods are not serialized
into `data.json`.

**Events.** The host SHOULD dispatch `ready` after `window.DataVizBundle` is set,
`refreshed` after a refresh completes, and `error` on a failed run. A page that
does not listen still works: it reads the data synchronously at load.

**Server-side fallback.** A host MAY render the payload into a `<script
type="application/json" id="hdvb-payload">` element for the no-JavaScript
case. If it does, the JSON MUST be identical to `window.DataVizBundle` minus the
methods.

#### 6.2.1 Runtime readiness: `ready` and its timing (normative)

A host MUST expose `window.DataVizBundle.ready`, a promise that resolves **once
the payload has been delivered and the document has finished parsing**. A page
MAY `await DataVizBundle.ready` from any script block and rely on the fact that,
when the await resumes, *every* `<script>` block in the document has already
executed — including blocks that appear after the one doing the awaiting.

This timing is a hard requirement, not an implementation detail:

- A host that delivers the payload **inline** (applied in `<head>`, before the
  page's body scripts) MUST NOT settle `ready` synchronously when the payload is
  applied. It MUST defer settlement to `DOMContentLoaded` while the document is
  still parsing, so a page that defines functions in later `<script>` blocks can
  still call them after `await ready`.
- A host that delivers the payload via the `#hdvb-payload` element or by
  `postMessage` (§7.3) MUST settle `ready` at or after `DOMContentLoaded` in the
  same way.

The same bundle MUST behave identically under all three delivery modes; a bundle
MUST NOT need to know which mode its host used.

**Global name.** The stable global is `window.DataVizBundle` (§6.2). For
compatibility with bundles exported before this name was standardized, a host
MUST **also** expose `window.YourQLVizPage` as an alias of the same object. The
alias is deprecated; page authors MUST use `window.DataVizBundle`, and the alias
will be removed in HDVB/2.

### 6.3 Libraries

The page uses a library through its browser **global** (for example `Chart`,
`d3`, `echarts`). It MUST NOT load it by URL and MUST NOT perform a network
request. The host resolves every declared library from its registry, verifies
integrity, and **inlines** the asset before the page runs.

```yaml
libraries:
  - id: chart.js
    version: "4.4.1"      # optional; defaults to the registry's current version
    global: Chart          # optional; defaults to the registry's global
```

- Declaration order is load order. There is no dependency resolver; declare
  dependencies first.
- An undeclared library global is a validation error (`unknown_library` when the
  id is unknown; a warning when a declared library's global is unused).
- The host MUST verify the registry `integrity` hash before inlining.

The registry is Appendix D.

### 6.4 Assets

Any file under `assets/` MAY be referenced by a **relative path** inside the
bundle:

```html
<img src="assets/logo.svg" alt="">
<link rel="stylesheet" href="assets/theme.css">
<script>fetch('assets/world.geo.json')</script>  <!-- NO: no network -->
```

- Relative references MUST resolve inside the bundle. `..`, absolute paths, and
  `http(s)://` URLs are forbidden (`invalid_reference`).
- A host MUST resolve references against the bundle root and inline or serve
  them; it MUST reject traversal.
- Because the sandbox has no network, a page MUST NOT `fetch()` its own assets
  at run time. Assets meant to be read as data SHOULD be embedded in the page as
  a JSON literal or delivered by a query.

### 6.5 Loading, empty, and error states

The host MAY render the page before data is ready (streaming, or a failed run),
so the page MUST tolerate a missing or partial payload and MUST show a visible
message for:

- **loading** — data not yet available;
- **empty** — a query returned zero rows;
- **error** — the host signalled a run error, or a query carries a non-null
  `error`.

A page that assumes data is always present is non-conformant.

---

## 7. The payload

### 7.1 Shape

The payload is the object the host delivers to the page (§6.2) and writes to
`data.json` on a successful run.

```json
{
  "schema": "hdvb-payload/1",
  "bundle": "monthly-revenue",
  "hash": "hdvb1:9f2c…",
  "name": "Monthly revenue",
  "run": { "at": "2026-12-10T09:00:00Z", "status": "success",
           "duration_ms": 42, "row_count": 128 },
  "params": { "start_month": "2026-01-01" },
  "queries": {
    "revenue_by_region": {
      "columns": ["region", "month", "revenue"],
      "index": { "region": 0, "month": 1, "revenue": 2 },
      "rows": [["EMEA", "2026-01", 1234.5]],
      "row_count": 1,
      "truncated": false,
      "error": null
    }
  }
}
```

| Field | Type | Meaning |
|---|---|---|
| `schema` | string | Always `hdvb-payload/1`. |
| `bundle` | string | Bundle id. |
| `hash` | string | Bundle hash the data was produced from (§3.5). |
| `name` | string | Display name. |
| `run` | object | `at` (ISO-8601), `status` (`success` / `error`), `duration_ms`, `row_count`. |
| `params` | object | Resolved parameter values, keyed by name. |
| `queries` | object | Results keyed by query name. |
| `queries[].columns` | array&lt;string&gt; | Column names, in order. |
| `queries[].index` | object | Column name → ordinal (first occurrence wins). |
| `queries[].rows` | array&lt;array&gt; | Row-major values. |
| `queries[].row_count` | integer | Number of rows present (after truncation). |
| `queries[].truncated` | boolean | The host hit the row cap. |
| `queries[].error` | string \| null | Per-query error, if any. |

A run whose `status` is `error` MAY still carry successful query results; the
page should render what it can and show the error.

### 7.2 Value typing

The payload is JSON. Column values are coerced:

| SQL kind | JSON |
|---|---|
| integers | number |
| reals / floats | number (see **Precision** for `DECIMAL`/`NUMERIC`) |
| booleans | boolean |
| text / UUID / enums | string |
| dates / timestamps | ISO-8601 string |
| `NULL` | `null` |
| JSON / arrays / maps | the JSON value, unchanged |

**Precision.** To avoid silent loss in JSON/JavaScript:

- an integer outside ±2^53−1 MUST be serialized as a **string**;
- every `DECIMAL`/`NUMERIC` value MUST be serialized as a **string**;
- other integers and floats are JSON numbers; `NaN`/`Infinity` become `null`;
- binary values are base64 strings.

A page MUST NOT assume a numeric column is a JSON number; it SHOULD coerce with
`Number(x)` (or a decimal library) before arithmetic. A bundle MAY declare
`queries[].types` so the page and host agree on each column's type without
guessing; a declared type overrides inference, and a value that cannot be
coerced is an `execution_error` for that query.

**Time.** Timestamps are ISO-8601 **UTC with a `Z` suffix**
(`2026-01-01T00:00:00Z`). A timestamp without a zone is interpreted in the
connection's configured zone (default UTC) and converted. Dates are
`YYYY-MM-DD`; times are `HH:MM:SS`. The page formats for display.

### 7.3 Delivery

- **Live.** The host runs the queries on demand and serves the page with a
  fresh payload.
- **Snapshot.** The host serves a stored `data.json` (from a previous successful
  run). This is what makes a bundle work offline and what a publish ships.

A snapshot whose `hash` differs from the current bundle hash is **stale**; a
host SHOULD surface staleness and MUST NOT serve it as if it were current
without saying so.

**Live vs. snapshot precedence.** A bundle that carries a snapshot can be viewed
with no connection; a bundle whose referenced names resolve live can be
refreshed. When both are possible, the live path MUST win and the snapshot MUST
be used only as a fallback (§8.9.3) or on explicit user request. A host MUST
label which one it served, so a viewer never mistakes stale data for a refresh.

---

## 8. The host

### 8.1 Minimal contract

A conformant host only has to:

1. **Discover** bundles under a bundles root (§3.3).
2. **Validate** each bundle (§4.6, Appendix E) and refuse invalid ones.
3. **Execute** each query read-only through the validator of §8.3.
4. **Deliver** the payload (§7) to the page and serve the page (§6).

Everything else is optional.

### 8.2 Lifecycle

```
DISCOVER ─▶ VALIDATE ─▶ RUN ─▶ SERVE
   │            │         │       │
   │            │         │       └─ deliver window.DataVizBundle + entry
   │            │         └───────── execute queries read-only; build payload
   │            └─────────────────── reject if any rule fails
   └──────────────────────────────── scan for manifest.yaml
```

- A bundle that fails validation is never served.
- A failed run MUST NOT overwrite a previous good `data.json`.
- A run is atomic from the page's point of view: the page either gets a payload
  or an error state, never a half-merged one.

### 8.3 Read-only enforcement

The single non-negotiable rule: **every statement, on every run, passes through
a read-only validator before it reaches a database.** The validator:

- strips leading comments and requires `SELECT` or `WITH` first;
- rejects the write keywords listed in §5.3, including writes hidden in CTEs
  or sub-statements;
- rejects a second statement;
- re-validates after any host-side expansion (for example SQL snippets).

A host MUST fail closed — if it cannot prove a statement is read-only, it must
not run it.

### 8.4 Caching

Caching is a host optimization, not part of the format. If a host caches:

- the cache key MUST be the bundle hash **and** the resolved parameter values;
- a cached result MUST NOT be served when the bundle hash has changed;
- a cached result MUST NOT outlive the host's chosen TTL.

### 8.5 Host policy (what left the manifest)

The earlier drafts put presentation, export, print, access, publishing, i18n,
and refresh scheduling in the manifest. They are **host concerns**. A host
configures the following globally (or per bundle, in host configuration), so a
bundle stays small and portable:

| Concern | Owner | Notes |
|---|---|---|
| **Connections** (databases, credentials) | host | The catalog maps logical names to real connections (§8.9). |
| **Chrome** (header, footer, parameter bar, toolbar) | host | The host decides what to render around the page. |
| **Export** (HTML, Markdown, CSV, PNG, PDF) | host | Derived from the payload + page. |
| **Print** | host | Uses the page's own `@media print` styles. |
| **Access control** (who may view) | host | Never a bundle fact. |
| **Publishing / sharing** | host | Snapshots are built by the host (§7.3). |
| **Scheduling / intervals** | host | The bundle does not carry a schedule. |
| **i18n of host chrome** | host | The page owns its own text and may use `Intl`. |

A bundle that genuinely needs a per-bundle hint MAY put it under `extensions`
(§11); a conformant host MUST ignore unknown hints.

### 8.6 Minimal HTTP API

A host that exposes an HTTP API SHOULD offer, at least:

| Method & path | Purpose |
|---|---|
| `GET /` | List bundles (id, name, description). |
| `GET /r/{id}` | Serve the page (live or snapshot) with the payload. |
| `GET /r/{id}/data.json` | The current payload. |
| `GET /r/{id}/bundle` | The bundle as a zip (artifacts + resolved libs). |
| `GET /connections` | Logical connection names and dialects (§8.9). Never credentials. |
| `GET /healthz` | Liveness. |

Errors use a JSON body `{ "error": "<code>", "message": "…" }` with the codes
of Appendix C.

**Parameter transport.** Parameters are supplied as query-string keys prefixed
`p.`: `?p.start_month=2026-01-01`. A list is repeated keys
(`p.status=a&p.status=b`); a range is `p.window=<start>..<end>`; an empty value
(`p.status=`) means absent. Unknown `p.` keys are `unknown_parameter`.

### 8.7 Resource limits

A host MUST enforce limits and fail with `limit_exceeded`. Recommended
defaults (a host MAY set stricter values):

| Limit | Default |
|---|---|
| Bundle size (uncompressed) | 50 MiB |
| File count | 1000 |
| `manifest.yaml` size | 256 KiB |
| Entry size | 10 MiB |
| Single query file | 256 KiB |
| Queries per bundle | 50 |
| Total payload size | 50 MiB |
| Zip compression ratio | 100:1 |

### 8.8 Conformance test vectors

Interoperability is the point of a standard, so an implementation SHOULD pass a
published `conformance/` corpus, each case a folder or fixture plus expected
output:

1. **Hash** — sample bundles with their expected `hdvb1:` hash (covering CRLF
   text, binary assets, non-ASCII paths).
2. **Placeholder rewrite** — per driver: repeated placeholders, `IN` expansion,
   empty list, range endpoints, and `::`/`:=`/string/comment cases.
3. **Read-only validator** — accept/reject corpus: CTE-hidden writes, keywords
   in strings/comments, multi-statement, `SELECT … INTO`.
4. **Invalid bundles** — one per error code in Appendix C, with the expected
   code.
5. **Payload typing** — big integers, decimals, timestamps, nulls.
6. **Runtime readiness** — the payload delivered inline, via `#hdvb-payload`,
   and by `postMessage`; a page that awaits `ready` and defines helpers in later
   `<script>` blocks must render identically under all three (§6.2.1).
7. **Options portability** — `sslmode` on a MySQL descriptor is mapped to `tls`
   and never emitted as a session variable (Appendix F).

Two hosts that pass the corpus agree on the details that otherwise diverge.

### 8.9 Connections: binding a bundle to a host's databases

A bundle never knows a database; it **names** a connection. The application owns
the mapping from that name to a real database and its credentials. This
subsection defines that mapping exactly, so one bundle resolves identically on
every conformant application.

#### 8.9.1 The two sides

**Bundle side — `manifest.yaml`.** A bundle's entire knowledge of a database is
two strings:

| Field | Meaning |
|---|---|
| `connection` | A logical connection name. Default `main`; per-query override allowed. |
| `dialect` | The SQL dialect the query files are written in (§5.8). |

A bundle MUST NOT contain any **secret** — no password, token, private key, or
a DSN that embeds one. A bundle that embeds a secret is invalid.

A bundle MAY additionally declare **sanitized datasource descriptors**
(`datasources`, §4.7): the driver, dialect, non-secret connection shape
(`host`, `port`, `database`, `schema`, `options`), and the credentials a viewer
must collect. A descriptor is a **requirement**, never a working connection —
it carries no secret value. When a bundle omits `datasources`, it knows only the
two strings above and the host MUST bind by name from its catalog.

**Application side — the connection catalog.** A separate, application-owned
file (conventionally `connections.yaml`; `databases.yaml` is an accepted alias)
maps each logical name to a real connection. The catalog is never packaged
inside a bundle, is never returned to a page, and is never served over the data
channel.

#### 8.9.2 The connection catalog

```yaml
# connections.yaml — owned by the application; contains no bundle content.
version: 1
connections:
  main:                                    # the logical name a bundle refers to
    driver: postgres                      # engine family
    dsn: "postgres://db.internal:5432/analytics"   # host+port+database, no credential
    dialect: postgres                     # SQL dialect this connection speaks
    read_only: true                       # enforced, not merely declared
    max_rows: 5000                        # host cap; effective cap is a min() (§5.7)
    timeout_seconds: 30
    credentials:
      username: analytics_ro
      password: { env: ANALYTICS_RO_PASSWORD }     # a reference, never a literal
  sales:
    driver: mysql
    dsn: "mysql://db.internal:3306/sales"
    dialect: mysql
    read_only: true
    credentials:
      username: sales_ro
      password: { keychain: sales-ro-password }
```

Catalog rules:

| Field | Required | Rule |
|---|---|---|
| `driver` | **yes** | The engine; determines the placeholder rewrite (§5.4). |
| `dsn` | **yes** | Host + port + database only. A DSN containing a password is invalid. |
| `dialect` | no | Defaults to the driver's natural dialect. |
| `read_only` | no | Default `true`; a host MUST run read-only regardless (§8.3). |
| `max_rows` | no | Defaults to the host cap; bounds the query cap (§5.7). |
| `timeout_seconds` | no | Defaults to the host cap. |
| `credentials` | no | A `username` and a `password` **reference** (`env`, `keychain`, or `secret`). |

#### 8.9.3 Resolution algorithm (normative)

For every run the application MUST, in order:

1. Read the manifest `connection` (default `main`) and each query's
   `connection` override.
2. Read the manifest `dialect` (default `ansi`) and each query's `dialect`
   override.
3. Look up each referenced name in the catalog.
4. If a referenced name is absent from the catalog but declared in a
   `datasources` descriptor (§4.7), the host MAY bind from the descriptor after
   collecting the declared `prompts`; it MUST NOT use a descriptor when the
   catalog already has the name. If neither resolves the name →
   `source_unavailable`.
5. If a query's effective dialect is not `ansi` and differs from the
   connection's `dialect` → `dialect_mismatch`. (`ansi` runs anywhere.)
6. Open the connection through a **read-only** role or transaction, and apply
   `min(queries[].max_rows, connection.max_rows, host cap)`.
7. Resolve credentials from their references at this moment.

**Snapshot fallback.** Steps 1–7 describe the *live* path. When step 4 would
yield `source_unavailable` — no catalog entry and no usable descriptor, or a
descriptor whose `driver` the host cannot open (§5.4) — and the bundle ships a
`data.json` snapshot (§3.2, §7.3), the host MUST serve the snapshot instead of
failing, and MUST mark the run as a snapshot (§7.3 staleness rules apply). A
snapshot is a **fallback only**: a name that resolves live (catalog first, then
descriptor) MUST be refreshed from the live connection and MUST NOT be shadowed
by the snapshot. A host MAY let the user view the snapshot explicitly, but MUST
prefer live whenever a connection resolves.

A host MUST NOT fall back to a default connection when a named one is missing,
and MUST NOT cache credentials into a bundle, a payload, or a log.

A bundle MAY route different queries to different connections: a query's own
`connection` overrides the manifest default (§4.3), so one page can read from
several databases. Each query then runs on its own connection. A host MUST NOT
attempt to join across connections, and a bundle that needs data from more than
one database issues one query per database and combines the result sets in the
page's own code.

#### 8.9.4 Discovery

An application SHOULD expose the catalog's **names and dialects only**, so a
bundle author or an editor can learn what is valid. Over HTTP this is
`GET /connections` (§8.6); in a desktop app it is the data-source picker. The
response MUST NOT contain a host, port, database name, DSN, username, or
password.

```json
{ "connections": [ { "name": "main", "dialect": "postgres" } ] }
```

A **bundle-aware viewer** (a standalone HDVB viewer opening a downloaded
bundle) does not call the catalog at all: it reads the `datasources`
descriptors (§4.7) from the bundle's own manifest to build its connection form.
Descriptors carry no secret values, so they are safe to read and display.

#### 8.9.5 Same bundle, different catalog

The same bundle resolves differently per deployment, by design:

| Environment | `connection: main` resolves to |
|---|---|
| Developer | a local SQLite file |
| Staging | a staging read replica |
| Production | the production analytics replica |

Nothing in the bundle changes. This separation is the central portability
guarantee.

#### 8.9.6 Credentials are not the signing secret

The database credential (application ↔ database) and the link-signing secret
(application ↔ viewer, §10) are independent. Signing a link never grants a
database credential, and holding a database credential never forges a link.

#### 8.9.7 Binding an existing application

An application that already has configured data sources binds a bundle by
mapping the manifest `connection` name to a data source **by name** — never by
an integer id — and keeps credentials in the application's secret store.

| Source system | Bundle `connection` value | Catalog |
|---|---|---|
| YourQL Local | the `data_sources.name` | the configured data sources (SQLite) |

#### 8.9.8 Reading a bundle for binding (the viewer contract)

A viewer that opens a bundle with **no catalog** (an HDVB viewer, a downloaded
folder) binds it in three steps:

1. Read `datasources` from the manifest (§4.7). If absent, the bundle can only
   be served by a host whose catalog already resolves every referenced name.
2. Render a connection form from each descriptor: prefill the non-secret shape
   (`host`, `port`, `database`, `schema`, `options`) and one input per `prompt`.
   A `prompt` of `type: secret` MUST render as a masked input and MUST NOT be
   prefilled from the bundle.
3. Bind and run. The viewer MUST NOT write the collected values back into the
   bundle, and MUST NOT send them over the data channel to the page.

A descriptor's `host`/`database` are **suggestions**: the viewer MAY let the
user override them. Secret values always come from the user or a secret store.

#### 8.9.9 Redaction for sharing

`host`, `port`, `database`, and `schema` are non-secret but MAY be sensitive
(internal host names, schema layout). When a bundle is published or shared
beyond the environment it was authored for, the author SHOULD omit them or
replace them with a placeholder before packaging. The `prompts` list, `driver`,
and `dialect` are always safe to share — they name *what* is needed, not *where
it is*. A viewer MUST treat a missing `host` or `database` as "ask the user",
never as a bind failure.

---

## 9. Security

### 9.1 Read-only

The only safety-critical rule is read-only execution (§8.3). Parameters are
always bound, never interpolated (§5.4). There is no path from a bundle to a
write.

### 9.2 Sandbox

A host SHOULD render the page in a sandboxed frame (for example an iframe with a
restrictive `sandbox` attribute and no `allow-same-origin`, or an equivalent
isolated context) and deliver data only through `window.DataVizBundle`. The page
runs no server code and reaches no host API.

### 9.3 Secrets and connections

A bundle **never** contains a secret — no password, token, private key, or a
credential-bearing DSN. It references a connection by a **logical name**; the
host maps names to real connections and holds the credentials. A bundle that
embeds a secret is invalid.

A bundle MAY declare a **sanitized datasource descriptor** (`datasources`,
§4.7) carrying the non-secret connection shape and the list of credentials a
viewer must prompt for — the field *names*, types, and labels, never the values.
This lets a viewer with no preconfigured catalog (an HDVB viewer) read the
bundle and prompt for the binding, while the bundle stays secret-free. The
binding algorithm and the catalog format are defined in §8.9.

### 9.4 Integrity

Every library is resolved from the host registry and verified against its
`integrity` hash before inlining (§6.3). The bundle hash (§3.5) covers the
authored files so a host can detect post-publish modification and key caches.

---

## 10. Signed links and sharing

A bundle is often shared as a **link** — an `<iframe src>`, an emailed URL, a
QR code — that grants access to a specific slice of data with no login session.
HDVB standardizes a **signature** so a host can mint a link and any host holding
the same secret can verify it, and so a viewer cannot widen what the link
grants.

Sharing is **optional**. A host that offers signed links MUST follow this
section; a host that serves only authenticated or public bundles MAY ignore it.

### 10.1 The access model: immutable vs. mutable parameters

Every parameter is one of two kinds:

- **Immutable** — part of the **access grant**. The value is fixed in the
  signed link; if a viewer changes it, the signature no longer verifies. This
  is the security boundary. Use it for `organization_id`, `user_id`, `tenant`,
  `account_id`, and anything else that scopes *which data* someone may see.
- **Mutable** — a **view control**. The viewer may change it freely without
  invalidating the link; it is not part of the grant. Use it for `start_date`,
  `end_date`, `status`, `page`, `sort`, and other presentation choices.

A parameter is immutable when the manifest sets `immutable: true` (§4.4);
the default is mutable. The **bundle** owns the classification; the **host**
owns the algorithm, the secret, and the lifetime policy.

### 10.2 The canonical signing string

Signer and verifier MUST agree on the exact bytes. The canonical string is
UTF-8, LF-separated, and built as:

```
hdvb1
<bundle_id>
<expires>
<nonce>
<canonical_params>
```

- `hdvb1` — the format version (the same value as the manifest `hdvb`).
- `<bundle_id>` — the bundle id (§3.3).
- `<expires>` — the expiry as a Unix timestamp in seconds.
- `<nonce>` — the replay nonce (opaque).
- `<canonical_params>` — the immutable parameters, canonicalized below.

**10.2.1 Canonical parameter encoding.** Only parameters declared
`immutable: true` participate. For each such name, sorted by UTF-8 byte order:

- collect its value(s), sort them by byte order, and join them with `|`;
- URL-encode each value (RFC 3986; `application/x-www-form-urlencoded`);
- emit `name=value`.

Join the per-parameter entries with `&`. With no immutable parameters,
`<canonical_params>` is the empty string.

### 10.3 The signature

- Default algorithm **HMAC-SHA256**, output **base64url without padding**.
- The secret is shared between signer and verifier and never appears in a
  bundle.
- A host MAY offer **Ed25519** (asymmetric) instead: the signer holds the
  private key, verifiers hold only the public key. The encoding is base64url;
  the algorithm is host policy.

### 10.4 The link

```
GET /r/{bundle_id}?expires={unix}&nonce={nonce}&sig={sig}&p.{name}={value}&…
```

- The bundle id is in the path.
- `expires`, `nonce`, and `sig` are reserved, unprefixed query keys.
- Parameters travel as `p.` keys (§8.6). **Every immutable parameter MUST be
  present** in the link; a missing one is `missing_immutable_param`. Mutable
  parameters MAY be present or absent.

### 10.5 Verification

A host verifies in order and rejects with the first failure:

1. Parse `expires`, `nonce`, `sig`, and the `p.` parameters.
2. If `expires` is past (beyond any grace) → `url_expired`.
3. If `expires` is beyond `now + max_ttl` → `link_ttl_invalid`.
4. If the nonce has been consumed → `nonce_used`.
5. Rebuild the canonical string (§10.2) from the **declared** immutable
   parameters and the request values.
6. Compare the signature in **constant time**; mismatch → `bad_signature`.
7. Consume the nonce (§10.6).
8. Validate every value per its declared type (§4.4).

Step 5 is authoritative: the host recomputes the immutable set from the
manifest, never from the request, so an attacker cannot drop a parameter to
weaken the signature.

### 10.6 Nonces, expiry, and lifetime

- `expires` is a Unix timestamp in seconds; the host enforces a configurable
  `[min, max]` lifetime.
- A **nonce** is opaque and single-use by default. The host tracks consumed
  nonces and MAY allow a bounded number of uses within a sliding window.
- The host SHOULD distinguish an **embed** (which consumes a nonce use) from a
  **refresh** (which does not, so a page can reload within its lifetime).

### 10.7 What lives where

| Thing | Owner |
|---|---|
| Which parameters are immutable | the **bundle** (`immutable: true`) |
| The HMAC secret / Ed25519 key | the host |
| The algorithm | the host |
| `[min, max]` lifetime, grace, nonce policy | the host |
| Chrome, export, publishing | the host (§8.5) |

A bundle MAY carry `extensions.<x>.sharing.expires_after` as a default-lifetime
hint; a conformant host ignores an extension it does not support.

### 10.8 Aligning an existing host

A host that already signs links with an `immutable_params` / `mutable_params`
split aligns by:

- moving the two lists into one `parameters` list, with `immutable: true` on the
  granted ones;
- adopting the `hdvb1`-prefixed, LF-separated canonical string of §10.2;
- keeping `{{name}}` SQL placeholders and the `expires` / `nonce` / `sig`
  query keys.

## 11. Extensions

`extensions` is the namespaced escape hatch for host-specific data.

| Rule | Value |
|---|---|
| Key format | MUST start with `x-` (for example `x-acme`, `x-yourql`) |
| Value | Any YAML |
| Host behaviour | MUST ignore unknown `x-` keys; MUST NOT reject them |
| Guarantee | No `x-` content affects conformance |

```yaml
extensions:
  x-yourql:
    data_source_id: 7
```

Reserved for future versions; an HDVB/1 host MUST reject these top-level keys as
unknown: `imports`, `includes`, `plugins`, `hooks`, `code`, `onRun`, `schedule`.

---

## 12. Versioning and compatibility

- The manifest's `hdvb` field is the format version. HDVB/1 is `hdvb: 1`.
- A host MUST reject a bundle with an `hdvb` it does not support
  (`unsupported_version`). It MUST NOT guess.
- Within HDVB/1, a host MUST ignore unknown `x-` extension keys and MUST reject
  unknown top-level keys (strict mode, §4.1). New *optional* features are added
  either as new `x-` namespaces or in a future `hdvb: 2`; a feature that changes
  required semantics MUST bump `hdvb`.
- The payload `schema` string versions the data ABI independently
  (`hdvb-payload/1`).
- The bundle hash algorithm is namespaced (`hdvb1:`) so a future change to
  canonicalization does not collide with existing hashes.

---

## 13. Worked example

A complete bundle that reads from **two databases**: revenue comes from the
default connection, region targets from a second one, and the page joins them
in its own code (§8.9.3).

**`manifest.yaml`**

```yaml
hdvb: 1
name: Monthly revenue
description: Revenue by region and month, with targets from a second database.
connection: main          # default for every query that does not override it
dialect: postgres
parameters:
  - name: start_month
    type: date
    default: "2026-01-01"
    label: From month
queries:
  - name: revenue_by_region
    description: Actual revenue per region and month (default connection).
  - name: region_targets
    description: Target per region, from the planning database.
    connection: planning   # per-query override (§4.3)
libraries:
  - id: chart.js
    version: "4.4.1"
datasources:              # optional; lets a catalog-less viewer prompt (§4.7)
  - name: main
    driver: postgres
    host: db.example.com
    database: analytics
    prompts:
      - { name: username, type: string, default: analytics_ro }
      - { name: password, type: secret }
  - name: planning        # the second connection the page reads from
    driver: postgres
    host: db.example.com
    database: planning
    prompts:
      - { name: username, type: string }
      - { name: password, type: secret }
```

**`queries/revenue_by_region.sql`**

```sql
-- One statement, read-only. The query name is the file stem.
SELECT region, month, SUM(amount) AS revenue
FROM orders
WHERE month >= {{start_month}}
GROUP BY region, month
ORDER BY month;
```

**`queries/region_targets.sql`** — runs on `planning`, not the default (§8.9.3)

```sql
-- One statement, read-only. The query name is the file stem.
SELECT region, SUM(target) AS target
FROM region_targets
GROUP BY region
ORDER BY region;
```

**`index.html`** (abridged; a real page handles the states of §6.5)

```html
<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <title>Monthly revenue</title>
  <style>
    body { font: 14px system-ui, sans-serif; margin: 16px; }
    #error { color: #b00020; }
  </style>
</head>
<body>
  <h1 id="title"></h1>
  <div id="error" hidden></div>
  <canvas id="chart" width="640" height="320"></canvas>

  <script>
    (function () {
      const rb = window.DataVizBundle;
      const title = document.getElementById('title');
      const err = document.getElementById('error');

      if (!rb) {                       // loading / no data yet
        title.textContent = 'Loading…';
        return;
      }
      title.textContent = rb.name;

      const rev = rb.queries.revenue_by_region;
      const tgt = rb.queries.region_targets;
      const bad = [rev, tgt].find(q => !q || q.error);
      if (bad) {                       // error state
        err.hidden = false;
        err.textContent = 'Could not load data' + (bad.error ? ': ' + bad.error : '');
        return;
      }
      if (rev.row_count === 0) {        // empty state
        title.textContent += ' — no data';
        return;
      }

      // Join in code: the two queries ran on different databases.
      const ri = rev.index, ti = tgt.index;
      const targets = {};
      for (const r of tgt.rows) targets[r[ti.region]] = Number(r[ti.target]);

      const labels = rev.rows.map(r => r[ri.month] + ' · ' + r[ri.region]);
      const actual = rev.rows.map(r => Number(r[ri.revenue]));
      const goal = rev.rows.map(r => targets[r[ri.region]] ?? 0);

      new Chart(document.getElementById('chart'), {
        type: 'bar',
        data: { labels, datasets: [
          { label: 'Revenue', data: actual },
          { label: 'Target', data: goal },
        ] },
      });
    })();
  </script>
</body>
</html>
```

**A successful payload**

```json
{
  "schema": "hdvb-payload/1",
  "bundle": "monthly-revenue",
  "hash": "hdvb1:9f2c…",
  "name": "Monthly revenue",
  "run": { "at": "2026-12-10T09:00:00Z", "status": "success",
           "duration_ms": 48, "row_count": 5 },
  "params": { "start_month": "2026-01-01" },
  "queries": {
    "revenue_by_region": {
      "columns": ["region", "month", "revenue"],
      "index": { "region": 0, "month": 1, "revenue": 2 },
      "rows": [["EMEA", "2026-01", 1234.5], ["APAC", "2026-01", 987.25]],
      "row_count": 2,
      "truncated": false,
      "error": null
    },
    "region_targets": {
      "columns": ["region", "target"],
      "index": { "region": 0, "target": 1 },
      "rows": [["APAC", 900.0], ["EMEA", 1200.0], ["AMER", 1100.0]],
      "row_count": 3,
      "truncated": false,
      "error": null
    }
  }
}
```

---

## Appendix A — Manifest JSON Schema

```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "title": "HDVB/1 manifest",
  "type": "object",
  "additionalProperties": false,
  "required": ["hdvb", "name"],
  "properties": {
    "hdvb": { "const": 1 },
    "name": { "type": "string", "minLength": 1, "maxLength": 200 },
    "description": { "type": "string", "maxLength": 2000 },
    "connection": { "$ref": "#/$defs/identifier" },
    "dialect": { "$ref": "#/$defs/dialect" },
    "entry": { "$ref": "#/$defs/relpath" },
    "queries": {
      "type": "array",
      "minItems": 1,
      "items": { "$ref": "#/$defs/query" }
    },
    "parameters": {
      "type": "array",
      "items": { "$ref": "#/$defs/parameter" }
    },
    "libraries": {
      "type": "array",
      "items": { "$ref": "#/$defs/library" }
    },
    "datasources": {
      "type": "array",
      "items": { "$ref": "#/$defs/datasource" }
    },
    "meta": { "type": "object" },
    "extensions": {
      "type": "object",
      "propertyNames": { "pattern": "^x-" },
      "additionalProperties": true
    }
  },
  "$defs": {
    "identifier": { "type": "string", "pattern": "^[A-Za-z_][A-Za-z0-9_]*$" },
    "dialect": {
      "enum": ["ansi", "postgres", "mysql", "sqlite", "mssql", "bigquery", "snowflake", "duckdb"],
      "default": "ansi"
    },
    "slug": { "type": "string", "pattern": "^[a-z0-9]+(?:-[a-z0-9]+)*$" },
    "relpath": {
      "type": "string",
      "pattern": "^(?!/)(?!.*\\.\\.)(?!.*://).+$"
    },
    "query": {
      "type": "object",
      "additionalProperties": false,
      "required": ["name"],
      "properties": {
        "name": { "$ref": "#/$defs/identifier" },
        "file": { "$ref": "#/$defs/relpath" },
        "description": { "type": "string", "maxLength": 2000 },
        "connection": { "$ref": "#/$defs/identifier" },
        "dialect": { "$ref": "#/$defs/dialect" },
        "types": {
          "type": "object",
          "additionalProperties": {
            "enum": ["int", "decimal", "float", "string", "bool", "date", "timestamp", "json"]
          }
        },
        "max_rows": { "type": "integer", "minimum": 1, "maximum": 100000, "default": 1000 },
        "timeout_seconds": { "type": "integer", "minimum": 1, "maximum": 300, "default": 30 },
        "on_error": { "enum": ["fail", "skip", "empty"], "default": "skip" }
      }
    },
    "parameter": {
      "type": "object",
      "additionalProperties": false,
      "required": ["name", "type"],
      "properties": {
        "name": { "$ref": "#/$defs/identifier" },
        "type": {
          "enum": ["string", "integer", "number", "boolean", "date", "datetime",
                   "time", "date_range", "datetime_range", "enum", "list",
                   "identifier", "column", "table"]
        },
        "immutable": { "type": "boolean", "default": false },
        "label": { "type": "string", "maxLength": 100 },
        "description": { "type": "string", "maxLength": 2000 },
        "default": { "type": "string" },
        "required": { "type": "boolean", "default": false },
        "multiple": { "type": "boolean" },
        "options": { "type": "array", "items": { "type": "string" } },
        "min": { "type": "number" },
        "max": { "type": "number" },
        "placeholder": { "type": "string", "maxLength": 200 }
      }
    },
    "datasource": {
      "type": "object",
      "additionalProperties": false,
      "required": ["name", "driver"],
      "properties": {
        "name": { "$ref": "#/$defs/identifier" },
        "driver": { "type": "string", "pattern": "^[a-z][a-z0-9_]*$" },
        "dialect": { "$ref": "#/$defs/dialect" },
        "label": { "type": "string", "maxLength": 100 },
        "description": { "type": "string", "maxLength": 2000 },
        "host": { "type": "string", "maxLength": 253 },
        "port": { "type": "integer", "minimum": 1, "maximum": 65535 },
        "database": { "type": "string", "maxLength": 200 },
        "schema": { "type": "string", "maxLength": 200 },
        "options": {
          "type": "object",
          "propertyNames": { "pattern": "^(?!(password|passwd|pwd|token|secret|key|credential|apikey|api_key)$).+$" },
          "additionalProperties": { "type": "string" }
        },
        "read_only": { "type": "boolean", "default": true },
        "prompts": {
          "type": "array",
          "items": { "$ref": "#/$defs/prompt" }
        }
      }
    },
    "prompt": {
      "type": "object",
      "additionalProperties": false,
      "required": ["name", "type"],
      "properties": {
        "name": { "$ref": "#/$defs/identifier" },
        "type": { "enum": ["string", "secret"] },
        "label": { "type": "string", "maxLength": 100 },
        "description": { "type": "string", "maxLength": 2000 },
        "required": { "type": "boolean", "default": true },
        "default": { "type": "string" },
        "options": { "type": "array", "items": { "type": "string" } }
      },
      "allOf": [
        {
          "if": { "properties": { "type": { "const": "secret" } }, "required": ["type"] },
          "then": { "not": { "required": ["default"] } }
        }
      ]
    },
    "library": {
      "type": "object",
      "additionalProperties": false,
      "required": ["id"],
      "properties": {
        "id": { "type": "string" },
        "version": { "type": "string" },
        "global": { "type": "string" }
      }
    }
  }
}
```

## Appendix B — Payload JSON Schema

```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "title": "HDVB/1 payload",
  "type": "object",
  "required": ["schema", "bundle", "hash", "run", "params", "queries"],
  "properties": {
    "schema": { "const": "hdvb-payload/1" },
    "bundle": { "type": "string" },
    "hash": { "type": "string" },
    "name": { "type": "string" },
    "run": {
      "type": "object",
      "required": ["at", "status"],
      "properties": {
        "at": { "type": "string" },
        "status": { "enum": ["success", "error"] },
        "duration_ms": { "type": "integer" },
        "row_count": { "type": "integer" }
      }
    },
    "params": { "type": "object" },
    "queries": {
      "type": "object",
      "additionalProperties": {
        "type": "object",
        "required": ["columns", "rows"],
        "properties": {
          "columns": { "type": "array", "items": { "type": "string" } },
          "index": { "type": "object" },
          "rows": { "type": "array", "items": { "type": "array" } },
          "row_count": { "type": "integer" },
          "truncated": { "type": "boolean" },
          "error": { "type": ["string", "null"] }
        }
      }
    }
  }
}
```

## Appendix C — Error codes

| Code | Meaning |
|---|---|
| `manifest_missing` | No `manifest.yaml` at the bundle root. |
| `manifest_parse` | The manifest is not valid YAML or not one document. |
| `manifest_invalid` | A manifest field is missing, wrong-typed, or unknown (strict mode). |
| `entry_missing` | The declared entry does not exist. |
| `unknown_library` | A declared library `id` is not in the host registry. |
| `invalid_reference` | A page or manifest references a file with `..`, an absolute path, or a URL. |
| `query_missing` | A declared query file does not exist, or `queries/` is empty. |
| `query_not_readonly` | A statement is not read-only, or contains more than one statement. |
| `unknown_parameter` | SQL uses `:name` with no matching declaration, or a request supplies an unknown `p.` key. |
| `missing_parameter` | A required parameter has no value. |
| `invalid_parameter` | A value does not satisfy its type/constraints. |
| `source_unavailable` | The host has no usable connection for a referenced name. |
| `timeout` | A query exceeded `timeout_seconds`. |
| `execution_error` | Any other database error. |
| `unsupported_version` | `hdvb` is not a version the host supports. |
| `duplicate_id` | Two bundles resolve to the same id. |
| `unsafe_archive` | A zip has unsafe paths, links, duplicates, or exceeds ratio limits. |
| `dialect_mismatch` | A query's dialect differs from its connection's. |
| `limit_exceeded` | A resource limit (§8.7) was exceeded. |
| `stale_snapshot` | The stored payload's hash no longer matches the bundle (§7.3). |
| `bad_signature` | A signed link's signature does not verify (§10.3). |
| `url_expired` | A signed link is past `expires` (§10.5). |
| `nonce_used` | A signed link's nonce was already consumed (§10.6). |
| `missing_immutable_param` | A signed link omits an immutable parameter (§10.4). |
| `link_ttl_invalid` | A signed link's `expires` is beyond the host maximum (§10.5). |

## Appendix D — Library registry

A host maintains a registry of known libraries. A registry entry:

| Field | Meaning |
|---|---|
| `id` | Registry key (`chart.js`, `d3`, `echarts`, …). |
| `version` | A pinned version string. |
| `file` | Path in the host's vendored library cache. |
| `global` | Browser global the library defines. |
| `kind` | `js` or `css`. |
| `integrity` | SRI hash (`sha256-…`, `sha384-…`, `sha512-…`). |
| `license` | SPDX id, surfaced when a host lists libraries. |

Adding a library is a registry entry, not a code path. A host SHOULD prefer its
offline/vendored cache and MUST verify `integrity` before inlining.

## Appendix E — Validation checklist

A host validates a bundle against every rule; the first failure code (Appendix
C) is reported.

| # | Check | Failure |
|---|---|---|
| 1 | `manifest.yaml` exists at the bundle root. | `manifest_missing` |
| 2 | The manifest parses as one YAML 1.2 document, UTF-8, no BOM. | `manifest_parse` |
| 3 | `hdvb == 1`; `name` present. | `manifest_invalid` |
| 4 | All keys are known or under `meta`/`extensions` (`x-`). | `manifest_invalid` |
| 5 | Every `extensions` key starts with `x-`. | `manifest_invalid` |
| 6 | The entry exists and is inside the bundle. | `entry_missing` / `invalid_reference` |
| 7 | The entry is a complete HTML document (§6.1). | `manifest_invalid` |
| 8 | Every declared library exists in the registry. | `unknown_library` |
| 9 | At least one query exists (declared or discovered). | `query_missing` |
| 10 | Every declared `file` exists and has no `..`/absolute path. | `query_missing` / `invalid_reference` |
| 11 | Query names are unique and valid identifiers. | `manifest_invalid` |
| 12 | Every query is a single read-only statement. | `query_not_readonly` |
| 13 | Every `:name` in SQL has a declared parameter. | `unknown_parameter` |
| 14 | Every required parameter has a default or a supplied value. | `missing_parameter` |
| 15 | All page references resolve inside the bundle. | `invalid_reference` |
| 16 | `hdvb` is supported. | `unsupported_version` |
| 17 | Bundle id is unique in the host. | `duplicate_id` |
| 18 | Query dialect matches its connection. | `dialect_mismatch` |
| 19 | Resource limits (§8.7) hold; archives are safe. | `limit_exceeded` / `unsafe_archive` |
| 20 | Every `identifier`/`column`/`table` parameter has an `options` allowlist. | `manifest_invalid` |
| 21 | Every immutable parameter is present in a signed link. | `missing_immutable_param` |
| 22 | The link `expires` is within `[min, max]`. | `link_ttl_invalid` / `url_expired` |
| 23 | The link signature verifies (constant-time) and the nonce is unused. | `bad_signature` / `nonce_used` |
| 24 | Every referenced `connection` resolves in the catalog or a `datasources` descriptor; no secret value appears in the bundle or in discovery. | `source_unavailable` |
| 25 | `datasources` names are unique and each is referenced; every `type: secret` prompt has no `default`; no `options` key names a secret. | `manifest_invalid` |

---

## Appendix F — Driver option portability

`datasources[].options` (§4.7) and any catalog options are **driver-specific**.
Only the keys below are portable across conformant hosts; a host MUST map an
applicable key and MUST ignore (not forward) a key it does not recognize, so an
option intended for one engine is never sent to another as a session variable or
an invalid parameter.

| Key | Values | Meaning | Per-driver mapping |
|---|---|---|---|
| `sslmode` | `disable`, `require`/`required`, `verify-ca`, `verify-full` | TLS mode hint. | `postgres`: passed through. `mysql`/`mariadb`: mapped to `tls` (`require`→`true`, `verify-ca`/`verify-full`→`skip-verify`, `disable`→omit); `sslmode` MUST NOT be emitted. `sqlserver`: mapped to the driver's encryption option. |
| `charset` | e.g. `utf8mb4` | Connection character set. | `mysql`/`mariadb`: passed through. Others: ignored. |
| `parseTime` | `true`/`false` | Decode date/time columns to typed timestamps before payload coercion (§7.2). | `mysql`/`mariadb`: passed through. Others: ignored. |

A host SHOULD warn (not fail) when it drops an unknown option, and MUST NOT put
a value that names a secret in `options` (§4.7).

---

## Document control

| Field | Value |
|---|---|
| Standard | Data Visualization in HTML Bundle Spec (HDVB) |
| Version | HDVB/1 (`hdvb: 1`) |
| Payload ABI | `hdvb-payload/1` |
| Hash namespace | `hdvb1:` |
| This revision | Simplifies to a folder + one manifest + one file per query; moves host policy out of the bundle; adds `{{name}}` placeholders, `identifier`/`column`/`table` allowlist parameters, signed links with immutable/mutable parameters (§10), and the exact bundle↔catalog connection binding (§8.9). Clarifications in this revision: the `ready` promise and its delivery-independent timing (§6.2.1), the `DataVizBundle`/`YourQLVizPage` global contract (§6.2.1), driver-specific `options` portability (Appendix F), and live-vs-snapshot precedence (§7.3, §8.9.3). |

*End of specification.*

# Proposed Amendment — Agreement §2.5 (Idempotency vs. Data Refresh)

| | |
|---|---|
| **Status** | **PROPOSED** (needs Online + Local sign-off) |
| **Date** | 2026-12-08 |
| **Proposed by** | YourQL **Local** |
| **Amends** | `YOURQL_ONLINE_LOCAL_AGREEMENT.md` §2.5 (and two cross-references) |
| **Change control** | This is **not** a wire change: endpoints, hash recipe, bundle members, and schema string are unchanged, so **no new test vector is required**. It is a behavioral clarification of an already-frozen ruling. |

---

## 1. Problem

The agreement defines the idempotency key as `(organization_id, bundle_hash)` and
says "identical republish → `200 OK` no-op." But:

- `bundle_hash` is computed over **`yaml`, `sql`, `html` only** (§2.4).
- `data.json` and `document.html` are **carried, un-hashed** (§2.3).

Therefore a **snapshot republish after a data-only refresh** — the user re-runs
the queries and publishes again, with **unchanged** artifacts — has the **same
`bundle_hash`**. Under a literal reading of §2.5, Online treats it as an
idempotent no-op and **discards the fresh rows**. The served page then keeps
showing the *first* publish's data forever. For any report whose data changes
(e.g. daily), "re-run and republish to refresh" silently does nothing.

`document.html` embeds `run.started_at` / `duration_ms` / the rows, so the same
artifact set with a new run yields **different bytes but the same hash** — Online
cannot distinguish them from the key alone.

## 2. Proposed ruling

> **Idempotency means *same version*, not *same bytes*.**

The key stays `(organization_id, bundle_hash)`, and `bundle_hash` remains the
version identifier (R7). But on a repeat of an existing key, the server compares
the **carried payload**, not just the key:

| Case | Response | Effect |
|---|---|---|
| New `bundle_hash` | `201 Created` | New version |
| Same `bundle_hash`, **identical** payload (`sha256(data.json)` matches stored) | `200 OK` | True no-op; nothing changes |
| Same `bundle_hash`, **different** payload | `200 OK` | **Replace** `data_json` + `document_html` in place; set `data_updated_at = now()`. Version and `bundle_hash` unchanged |
| Same `bundle_hash`, **no payload carried** (source-only `live` republish) | `200 OK` | No-op; **must not erase** an existing snapshot payload |

Only `data_updated_at` advances on a data refresh. `created_at` remains outside
the hashed bytes and is never an ordering/idempotency input (§5).

### 2.1 Replacement text for §2.5

Replace the current §2.5 body with:

```markdown
### 2.5 Idempotency

- Key: `(organization_id, bundle_hash)`; echoed via the `Idempotency-Key` header.
- `bundle_hash` recomputed server-side must equal both the header and
  `manifest.json.bundle_hash`; a disagreement → `409 bundle_mismatch`. The
  client's manifest value is never trusted.
- **"Idempotent" means *same version*, not *same bytes*.** The hash covers the
  three source artifacts only (yaml/sql/html), so two publishes can share a
  `bundle_hash` while carrying different `data.json`/`document.html` — the user
  re-ran the queries and republished without changing the report. The server
  compares the carried payload, not just the key:
  - New `bundle_hash` → `201 Created` (new version).
  - Same `bundle_hash`, identical payload (`sha256(data.json)` matches the stored
    one) → `200 OK`, true no-op.
  - Same `bundle_hash`, different payload → `200 OK`, **replace** `data_json` +
    `document_html` in place and set `data_updated_at = now()`. The version and
    `bundle_hash` are unchanged; only the snapshot's data is refreshed. This is
    the "re-run and republish to refresh the data" path.
  - Same `bundle_hash`, no payload carried (source-only `live` republish) →
    `200 OK` no-op; it must **not** erase an existing snapshot payload.
- The version identifier remains `bundle_hash` (R7); a data refresh does not mint
  a new version. `created_at` is never an ordering/idempotency input (§5). Only
  `data_updated_at` advances.
```

### 2.2 One-line touch-ups elsewhere

- **§2.3 table**, `data.json` / `document.html` rows — append to Notes:
  *"Carried, un-hashed; a republish with a different payload refreshes the stored
  data in place without a new version (§2.5)."*
- **§2.6 table**, `snapshot` row — append to v1 behaviour:
  *"Re-publishing with fresh data replaces the stored payload (200 OK); it does
  not require a new `bundle_hash`."*
- **§5** — append: *"`data_updated_at` may advance on an in-place data refresh;
  `created_at` does not."*

## 3. Local client obligations (no wire change)

1. **Never suppress an upload just because `bundle_hash` is unchanged.** If the
   data changed, the upload *is* the refresh; skipping it would lose the update.
   (Local's publish client always uploads on user action.)
2. **Ensure a current run before building a snapshot.** Local already treats a
   run whose `bundle_hash` ≠ the page's as *no current data*
   (`getCurrentVizPageResult`); the publish flow re-runs first so a stale page
   never ships stale rows, and the bundle always carries both `data.json` and
   `document.html` (else `422 bundle_incomplete`).
3. **Show a "refreshed" vs "no change" result** using the server's response
   (`created` / `updated`), so the user can tell a data refresh from a true no-op.

## 4. Why not the alternatives

- **Key on `(org, bundle_hash, data_hash)`** — inflates versions on every data
  refresh and contradicts R7 ("`bundle_hash` = version identifier").
- **A separate `POST …/data` endpoint** — more surface for no gain; the bundle
  already carries the payload.
- **Leave §2.5 as written** — ships a data-freshness trap; unacceptable for
  reports whose data changes.

## 5. Sign-off

| Party | Decision | Date |
|---|---|---|
| YourQL Online | ☐ accept · ☐ amend | |
| YourQL Local | ☑ accept (implemented) | 2026-12-08 |

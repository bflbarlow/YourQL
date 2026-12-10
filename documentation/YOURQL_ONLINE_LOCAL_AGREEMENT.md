# YourQL Online ⇄ YourQL Local — Viz Page Publishing Agreement

| | |
|---|---|
| **Status** | **AGREED** (v1.0) |
| **Date** | 2026-12-08 |
| **Parties** | YourQL **Online** (Laravel-for-Go web app, `/p` + `viz.<host>`) · YourQL **Local** (Wails desktop app) |
| **Scope** | Publishing a Viz Page from the desktop to Online, v1 (snapshot mode) |
| **Precedence** | This document is the **contract of record**. Where the source docs disagree, this wins. It defers to `YOURQL_ONLINE_RECEIVE_SPEC.md` for Online implementation detail and to `SEND_VIZ_PAGES_ONLINE.md` for the desktop wire format. |

This agreement consolidates the rulings reached across both teams' reviews. It is
meant to be **mirrored byte-for-byte** into each repo at
`documentation/YOURQL_ONLINE_LOCAL_AGREEMENT.md`. Any change to the wire follows
§8 (Change control).

---

## 1. Rulings (final)

| # | Question | Ruling | Position |
|---|---|---|---|
| **R1** | What is the object called? | **"Viz Page"**. Wire namespace `/api/v1/vizpages`. "Report" and `/api/v1/reports` are retired for v1. | Online-proposed; Local adopted. |
| **R2** | How does the desktop authenticate? | **User-issued API tokens** (`yql_...`), created in the web Account UI, pasted into desktop Settings, sent as `Authorization: Bearer`. **No OAuth/PKCE/device flow in v1** — v1 ships token-paste only. **v2 clause:** an interactive path (OAuth Authorization Code + PKCE, loopback) is specified in `YOURQL_ONLINE_LOCAL_LOGIN.md`; its access token **is** a `yql_...` `api_tokens` row, so the wire is unchanged, and token-paste remains supported. | Online-proposed; Local accepted with conditions (§3.2, R9). **Amended 2026-12-08** (v2 clause, §5). |
| **R3** | One ingest path or two? | **One: the bundle zip.** `POST /api/v1/vizpages`. The bundle **carries the pre-assembled `document.html`**; Online stores it verbatim for snapshot and re-bakes only for live. Online does **not** re-implement the desktop assembler for snapshot. | Revised per Local feedback; Online adopted. |
| **R4** | Snapshot vs live? | **Snapshot is the only supported publish mode in v1.** Live bundles are accepted and stored, but refresh is gated behind a server-side data-source binding. **Condition: publish requires explicit data-upload consent and a retention/erasure policy (§5).** | Online-proposed; Local attached consent condition (→ R8). |
| **R5** | Tenancy & idempotency? | Org is **derived from the token's user**, never from client input. Idempotency key is **`(organization_id, bundle_hash)`**. Cross-tenant probes return **404**, not 403. | Online-proposed; Local adopted. |
| **R6** | Where is untrusted HTML served? | On a **dedicated origin** (`viz.<host>`), never the app origin. No app cookies/storage on that origin; strict CSP; embeds use `<iframe sandbox="allow-scripts">`. | Online-proposed; Local adopted and promoted to recommended in `SEND` §7.3. |
| **R7** | Canonical hash vocabulary? | Adopt the desktop's **`bundle_hash`** verbatim as the idempotency key and version identifier. Online **recomputes** it and rejects mismatches. | Online-proposed; Local adopted. |
| **R8** | Does snapshot upload the report's data? | **Yes.** A snapshot publishes real result rows. Publishing requires plain-language consent in the desktop UI, and a defined retention/erasure policy on Online. An audience (`self`/`users`/`organization`/`public`) is access control, **not** a data-residency guarantee. | Raised by Local; Online owned and adopted (§5). |
| **R9** | Token lifetime? | Tokens carry a **default expiry (90 days)**; "no expiry" is an explicit opt-in. Scopes stay minimal. OS-keychain storage on the desktop is **prioritized, not deferred**. The `tokenStore` seam stays for a future interactive flow. | Local-proposed; Online adopted. |
| **R10** | Can you republish *fresh data* under the same artifacts? | **Yes — idempotency is by *version*, not bytes.** Same `bundle_hash` + a changed data fingerprint ⇒ replace `data_json` + `document_html` in place, keep the version, advance `data_updated_at` (§2.5). | Raised by Local (data-freshness trap); Online adopted, with a content-fingerprint refinement. |
| **R11** | Slugs collide across orgs — how are pages addressed? | **Serving URLs are tenant-qualified: `/p/{org}/{slug}` and `/pages/{org}/{slug}`** (plus `/frame`, `/sharing`). `slug` stays unique per org; each user gets one hidden, non-promotable **personal org**; membership moves to `memberships`. `GET /api/v1/me` gains `organizations`. Endpoints, scopes, hash, and bundle members are **unchanged**. | Online-proposed (live cross-org 404); Local review. **Amended 2026-12-08** (§5). |
| **R12** | Which org does a publish target, and who may publish? | **The publish request may name its target organization** (`POST /api/v1/vizpages` field `organization_id`, an opaque string); omitted ⇒ the token's **active org** (backward compatible). Authorization is by **user membership**, not token binding: the caller must be a **publisher** of that org — an **admin**, or a member carrying the **`is_publisher`** capability on `memberships`. This **tightens** v1, where any member could publish. | Online-proposed (Local request); Local concurred. **Amended 2026-12-08** (§5). |

---

## 2. Wire contract

### 2.1 Namespace & endpoints

All endpoints are under `/api/v1` (`bootstrap/app.go: APIPrefix: "/api/v1"`).

| Method | Path | Scope | Purpose |
|---|---|---|---|
| `POST` | `/api/v1/vizpages` | `vizpages:publish` | Publish a bundle (multipart `bundle`) into the organization named by the optional `organization_id` field, else the token's active org (R12) |
| `GET` | `/api/v1/vizpages` | `vizpages:read` | List (org-scoped, paginated) |
| `GET` | `/api/v1/vizpages/{id}` | `vizpages:read` | Show metadata + current hash + status |
| `PATCH` | `/api/v1/vizpages/{id}` | `vizpages:publish` | Change server-side `visibility`/`status` **without** a new bundle |
| `DELETE` | `/api/v1/vizpages/{id}` | `vizpages:publish` | Unpublish (rotates/retires the serving slug) |
| `POST` | `/api/v1/vizpages/{id}/refresh` | `vizpages:publish` | Live refresh (gated; §2.6) |
| `GET` | `/api/v1/vizpages/{id}/result` | `vizpages:read` | Last stored payload |
| `DELETE` | `/api/v1/vizpages/{id}/data` | `vizpages:publish` | **Purge** payload + document (§5) |
| `GET` | `/api/v1/me` | `account:read` | `{id, email, name, organization:{id,name,slug,publisher}, organizations:[{id,name,slug,role,is_personal,publisher}], personal_organization_id, role, scopes}` — `organization` is the token's active org (§2.9); `publisher` marks orgs the owner may publish into (R12) |

`PATCH` exists because `publish.visibility` lives **inside the hashed YAML** —
toggling `organization → public` in the bundle would mint a new `bundle_hash` and a
new version. The server-side `viz_pages.visibility` is authoritative for serving
and is PATCHed independently.

**Wire identifiers are opaque strings.** `id`, `organization.id`, and `remote_id`
are always JSON strings, never numbers, so clients never depend on the database's
integer type (or hit JSON number-precision limits). `GET /api/v1/me` also returns
`role` and the token's `scopes`.

### 2.2 Authentication

- Header: `Authorization: Bearer yql_<id>_<secret>`.
- Format: `id` = 12 lowercase base32 chars (public, stored plaintext); `secret` =
  32 random bytes (never stored). `token_hash = sha256(secret)`, the lookup key.
  Full token shown to the user **once**.
- Guard: stateless (`auth.Via(apitokens.User)`), constant-time compare, filters on
  `revoked_at IS NULL` and `(expires_at IS NULL OR expires_at > now())`. Scope
  check is a separate step, not part of authentication.
- On paste, the desktop verifies by calling `GET /api/v1/me`.
- **On `401`: clear the stored token and re-paste. There is no refresh in v1.**
- Storage: OS keychain prioritized; `tokenStore` interface retained.

### 2.3 Bundle members

The uploaded artifact is the deterministic zip from `BuildVizPageBundle`
(`pkg/services/vizpage_export.go`). Members:

| Member | Present when | Hashed? | Notes |
|---|---|---|---|
| `vizpage.yaml` | always | **yes** | source |
| `vizpage.sql` | always | **yes** | source |
| `vizpage.html` | always | **yes** | source |
| `manifest.json` | always | no | `schema`, `bundle_hash`, `created_at`, assets, etc. |
| `assets/<sha256>.<kind>` | as referenced | no | integrity checked against `manifest.libraries[]` |
| `data.json` | `includeData=true` (snapshot) | **no** | §5.1 payload; the report's rows |
| `document.html` | `includeData=true` (snapshot) | **no** | desktop-assembled serving doc; **carried, un-hashed** |

**Rule:** the hash is over **`yaml`, `sql`, `html` only**. Adding `document.html`
or `data.json` never moves `bundle_hash`. The Online validator must treat
`document.html` as a *known carried* member (not an unknown member) and must
**not** feed it into the recompute.

### 2.4 Hash recipe & shared vector

```
bundle_hash = "sha256:" + hex( sha256(
    "yourql-vizpage-v1" + 0x00 + yaml + 0x00 + sql + 0x00 + html ) )
```

Pinned by a shared test vector agreed by both teams:

```
sha256:20ecdceb6c57db2f9a5dcad09f2dacc3609e55ea8e7d9b803576c2253941b818
```

- Artifacts: `documentation/bundle_hash_test_vector.json` (base64-exact) +
  `documentation/BUNDLE_HASH_TEST_VECTOR.md`.
- Local: `pkg/vizpages/vizpages_test.go:TestBundleHashVector` (passing).
- Online: mirror the same assertion in CI.
- Verified independently: the Go `BundleHash` output, the JSON
  `expected_bundle_hash`, and an independent Python recompute all agree.
- Gotchas: hash the **three source artifacts only** — not `manifest.json`, not
  `document.html`, not the zip. Do **not** normalize before hashing.

### 2.5 Idempotency & data freshness (R10)

- Key: `(organization_id, bundle_hash)`; echoed via the `Idempotency-Key` header.
- `bundle_hash` recomputed server-side must equal both the header and
  `manifest.json.bundle_hash`; a disagreement → `409 bundle_mismatch`. The
  client's manifest value is never trusted.
- **Idempotent means same *version*, not same *bytes*.** Because the hash is over
  `yaml/sql/html` only, re-running the queries and republishing yields the same
  `bundle_hash` — but possibly fresher rows. The server must not discard them.

**R10 — snapshot republication.** On a POST whose `(org, bundle_hash)` already
exists, the server compares a **data fingerprint**, not raw bytes:

| Case | Result |
|---|---|
| New `(org, bundle_hash)` | `201`; new version |
| Same hash, **same fingerprint** | `200`; true no-op, nothing changes |
| Same hash, **different fingerprint** | `200`; replace `data_json` + `document_html` in place, advance `data_updated_at`; **version identity and `bundle_hash` unchanged** |

**Data fingerprint.** `data.json` embeds run metadata (`run.started_at`,
`run.duration_ms`, `run.id` — `payload.go:RunInfo`), so hashing the raw bytes
would report "changed" for two runs with *identical rows*. The fingerprint is
`sha256` over the canonical `queries` subtree **with the `run` object excluded**
(columns/rows/index/row_count/truncated only). Equal ⇒ no-op. **No wire change**
— the server already holds both payloads.

- **Client corollary:** the publish client must **not** skip the upload merely
  because `bundle_hash` is unchanged — it must send whenever the data or
  artifacts changed, or R10 never fires. Simplest correct rule: always POST on
  publish.
- R7 still holds: `bundle_hash` identifies the **version**; data is a mutable
  attachment to that version.

### 2.6 Modes

| `publish.mode` | Bundle must carry | v1 behaviour |
|---|---|---|
| `snapshot` | `data.json` **and** `document.html`, else `422 bundle_incomplete` | Served from `document.html` verbatim |
| `live` | nothing (source-only is valid) | Accepted/stored; refresh gated by a `data_source_binding` |

**Client flow.** On publish the desktop must ensure a **current run** for the
current artifacts (re-run if the stored payload's `bundle_hash` ≠ the page's), so
an edited-but-unrun page doesn't publish a data-less bundle and trip `422
bundle_incomplete`. Data refresh under an unchanged `bundle_hash` is R10 (§2.5).

### 2.7 Serving

- Dedicated origin `viz.<host>`; `Content-Type: text/html; charset=utf-8`.
- CSP scoped to that origin (inline script/style allowed *because* it is a
  separate, cookieless origin).
- Visibility (the audience): `public` (anyone, embeddable; dedicated origin) ·
  `organization` (any org member) · `self` (the owner) · `users` (the owner plus
  the `viz_page_grants` allowlist). Only `public` is served on the dedicated
  origin; the rest require an app session. An org admin may view every page in
  their org. Making a page `public` is an explicit opt-in and is audited. (Was
  `private`/`unlisted`/`public`; see `REPORT_ACCESS_MODEL.md`.)
- Unpublish rotates/retires the slug so the old URL 404s. **Unpublish does not
  erase the payload** (§5).

### 2.8 Error envelope

`{"error": {"code", "message", "details"}}` — same taxonomy both sides.

| HTTP | codes |
|---|---|
| 401 | `unauthenticated` |
| 403 | `forbidden` (missing scope; or a member who is not a publisher of the target org) |
| 404 | `not_found` (also cross-tenant probes, and a publish naming an org the caller may not publish into) |
| 409 | `conflict`, `bundle_mismatch`, `data_source_unmapped` |
| 413 | `payload_too_large` |
| 422 | `validation_failed`, `bundle_invalid`, `bundle_incomplete`, `secret_detected`, `unsupported_schema` |
| 429 | `rate_limited` (+ `Retry-After`) |
| 500 | `server_error` |

Transport limits: zip ≤ **default 50 MiB per org** (configurable); streamed to
disk. Reject over-limit with `413`.

Secret scan: **high-confidence patterns only** (PEM headers, `yql_`/`AKIA`/`sk-`/
`ghp_` keys, concrete DSNs). Do **not** match bare `password=` or `user:pass@host`
fragments. On hit → `422 secret_detected` with matched pattern + location, plus a
documented override path.

### 2.9 Tenant-qualified serving URLs (R11)

`viz_pages.slug` is unique only **per organization**
(`UNIQUE(organization_id, slug)`), but v1 serving URLs were flat
(`/pages/{slug}`, `/p/{slug}`). A slug present in two orgs then resolved to
whichever row the database returned first — non-deterministic, and the cause of
a live cross-org `404`.

- **Paths.** Public origin `GET /p/{org}/{slug}`; app origin
  `GET /pages/{org}/{slug}` (plus `/pages/{org}/{slug}/frame`, `/sharing`,
  `/sharing/grants`). `{org}` is `organizations.slug`, which is globally unique
  and immutable once set.
- **`remote_url` is org-qualified** and authoritative: clients persist and use
  it verbatim (the publish response, `GET /{id}`, and `PATCH`).
- **Legacy flat URLs** (`/p/{slug}`, `/pages/{slug}`) `301` to the qualified URL
  when the slug resolves to exactly one published page; `404` when ambiguous or
  unknown (an ambiguous legacy URL is expected to 404).
- **Uniqueness stays per-org.** There is no global slug constraint; the resolver
  is tenant-scoped by construction, so no cross-org probe can surface another
  tenant's page.
- **Personal organizations.** Every user has exactly **one** personal org
  (`organizations.is_personal`), owned by that user, **hidden** from listings,
  **never promotable**, never invitable, and cascade-deleted with the account.
  It is *per user*, never a single shared org — a shared one would leak, because
  the default `organization` visibility would let every personal user see every
  other's pages. Membership moves to a `memberships(user_id, organization_id,
  role)` table; `users.organization_id`/`users.role` are retired.
- **Token binding.** An access token binds to **one** org at a time (the org
  active when minted/consented); a multi-org user mints a token per org. The org
  is still derived server-side, never from client input — but R12 lets a publish
  request *name* its target org, subject to a membership check (§2.10).
- **No wire expansion.** No new endpoints, scopes, hash recipe, or bundle
  members; wire IDs remain opaque strings. Full model:
  `documentation/TENANT_MODEL.md`.

### 2.10 Publish-time organization & the Publisher capability (R12)

The desktop chooses **which** organization to publish into at **publish** time,
per request — not at connect/consent, and with no re-auth or token re-mint.

- **Target org.** `POST /api/v1/vizpages` may carry a multipart form field
  `organization_id` (an opaque string). When it is omitted the token's
  **active organization** is used, so pre-R12 clients are unchanged.
- **Authorization is by membership, not token binding.** The caller must be a
  **publisher** of the named org: an **organization admin**, or a member whose
  `memberships.is_publisher` flag is set. A plain member can **not** publish — a
  **tightening** from v1, where any member with `vizpages:publish` could.
- **Capability, not role.** `role` stays `{admin, viewer}`; publishing is a
  *capability* (`is_publisher`) carried on the membership, so the role vocabulary
  does not widen. Admins publish implicitly; the backfill marks admins and every
  personal-org membership as publishers.
- **`/api/v1/me`** exposes `publisher` (boolean, *effective*) on the active
  `organization` and on each `organizations[]` entry, so the desktop filters its
  org picker with no extra round trip.
- **Denials.** A named org the caller may not publish into is a **404** (never
  silently re-targeted, never a leak). A caller who is a member but not a
  publisher of their **active** org is a **403**.
- **Scope of the gate.** Only **create/publish** (`POST /vizpages`) is gated on
  publisher; `PATCH`/`DELETE`/refresh/purge-data keep their existing
  owner-or-admin (`CanManage`) rule. The creator becomes the page owner, so a
  publisher manages the pages they create and admins manage all.
- No new endpoints, scopes, hash recipe, or bundle members. Full model:
  `documentation/TENANT_MODEL.md` §5.

---

## 3. Data governance (R8)

**What leaves the machine.** A snapshot's `data.json` **and** the served
`document.html` both contain the actual result rows. `private` is access control,
not a data-residency guarantee.

1. **Consent.** The desktop UI must state, plainly and before publishing,
   *"Publishing uploads this report's data to YourQL Online."* Show row counts /
   approximate size; require an affirmative action for the first publish and when
   visibility widens. **Prerequisite for R4.**
2. **Retention.** Payload + document are retained for a configurable per-org TTL
   (**default 90 days**, confirmed by both teams 2026-12-08), not indefinitely.
   `document.html` counts as payload. Purged/torn-down pages keep only source
   artifacts + `bundle_hash`.
3. **Erasure.** `DELETE /api/v1/vizpages/{id}/data` nulls `data_json` +
   `document_html`, sets `data_purged_at`, and keeps the page/source version.
   Unpublish and purge are independent. Tenant offboarding purges payloads and
   sources across the org after an export.
4. **Encryption & audit.** Payload columns encrypted at rest; org-scoped access
   (404 on cross-tenant); every serve/purge audited.

---

## 4. Open items

One point remains; everything else is frozen.

| # | Item | Owner | Impact |
|---|---|---|---|
| O4 | Worst-case bundle size (large `data.json` + `document.html`) vs the 50 MiB default. | Both | May need per-org tuning. |

**Closed:**

| # | Item | Resolution |
|---|---|---|
| O1 | `document.html` in `BuildVizPageBundle` | ✅ Implemented (gated on `includeData`; byte-identical to `ExportVizPageHTML`; `bundle_hash` proven unchanged with/without). |
| O2 | Payload TTL | ✅ 90 days confirmed by both teams (§3). |
| O3 | Online pins the shared `bundle_hash` vector | ✅ `services/vizpages/bundle_test.go:TestBundleHashVector` asserts `sha256:20ecdceb…1b818`. |
| O5 | `document.html` member path | ✅ `<slug>/document.html`, same directory as `vizpage.yaml`. |

**Implementation (Online, 2026-12-08):** Phases 0–4 of the receive spec are
implemented and covered by tests; Phase 5 is implemented to the v1 gate
(`409 data_source_unmapped`). The two serving-path deviations are recorded in
`YOURQL_ONLINE_RECEIVE_SPEC.md` Appendix C. The wire contract (§2) is unchanged.

---

## 5. Versioning & compatibility

- Bundle schema string: **`yourql.vizpage.bundle/1`** (exact match required;
  anything else → `422 unsupported_schema`).
- Unknown optional keys within v1 are tolerated (**Online-ingest rule only**;
  the desktop's stricter `KnownFields(true)` parser is not bound by it).
- `created_at` in `manifest.json` is UTC and is **not** an ordering or idempotency
  input. The zip is byte-identical for identical artifacts; a rebuild after an
  edit is a new `bundle_hash` **by design**.
- The desktop's zip mod time is pinned to UTC epoch 0 (the `1969-12-31 18:00`
  rendering is local-TZ only).
- **Amendment (2026-12-08) — visibility audiences.** `viz_pages.visibility`
  becomes `public | organization | self | users` (was `private | unlisted |
  public`); `unlisted` folds into `public`, and `serving_token` is removed. The
  desktop's manifest `publish.visibility` is mapped on ingest (`private →
  organization`, `unlisted → public`), so no desktop change is required. Full
  model: `documentation/REPORT_ACCESS_MODEL.md`.
- **Amendment (2026-12-08) — R2 v2 / interactive login.** v1 still ships
  token-paste only. A **v2** interactive path — OAuth Authorization Code +
  PKCE (S256) on a loopback redirect — is specified in
  `documentation/YOURQL_ONLINE_LOCAL_LOGIN.md`. Its **access token is a
  `yql_...` `api_tokens` row** (minted by the token endpoint), so `/api/v1/*`,
  `/api/v1/me`, the scopes, and the guard are **unchanged**. The desktop's
  reserved `refresh_token`/`expiry` seams (`yourql_web_refresh_token`,
  `yourql_web_token_expiry`) become live; R9's keychain priority is unchanged.
- **Amendment (2026-12-08) — tenant-qualified URLs (R11).** Serving paths
  become `/p/{org}/{slug}` and `/pages/{org}/{slug}`. Personal orgs
  (`organizations.is_personal`) and a `memberships(user_id, organization_id,
  role)` table replace `users.organization_id`/`users.role`. `GET /api/v1/me`
  gains `organizations` + `personal_organization_id`. This closes a live
  cross-org slug-collision `404`. Full model:
  `documentation/TENANT_MODEL.md`.
- **Amendment (2026-12-08) — publish-time org + Publisher capability (R12).**
  `POST /api/v1/vizpages` may name its target organization (`organization_id`,
  opaque string; omitted ⇒ the token's active org). Authorization is by **user
  membership**: the caller must be a **publisher** of that org — an admin or a
  member carrying the **`is_publisher`** capability on `memberships`. This is a
  **tightening** (a plain member can no longer publish). `GET /api/v1/me` gains
  an additive `publisher` field on `organization` and `organizations[]`. Full
  model: `documentation/TENANT_MODEL.md` §5.

---

## 6. References

**Online**
- `documentation/YOURQL_ONLINE_RECEIVE_SPEC.md` — implementation of record (R1–R9, §3–§13).
- `documentation/YOURQL_LOCAL_SUGGESTIONS.md` — Online's review/edits for the Local docs.
- `documentation/REPORT_ACCESS_MODEL.md` — the four audiences and the `viz_page_grants` allowlist.
- `documentation/YOURQL_ONLINE_LOCAL_LOGIN.md` — the interactive sign-in contract (Auth Code + PKCE; the amendment to R2).
- `documentation/YOURQL_LOCAL_INTERACTIVE_SIGNIN_REVIEW.md` — Online's review of the Local sign-in suggestion.
- `documentation/TENANT_MODEL.md` — tenant model, personal orgs, tenant-qualified URLs (Online).
- `documentation/YOURQL_REQUIREMENTS.md` — §4.4 API tokens; namespace.
- `documentation/BUNDLE_HASH_TEST_VECTOR.md` + `bundle_hash_test_vector.json` (mirror).

**Local**
- `documentation/SEND_VIZ_PAGES_ONLINE.md` — desktop wire format.
- `documentation/ONLINE_INTEGRATION.md` — token-paste integration (§2.2/§2.3).
- `documentation/enhancements/VIZ_PAGES.md` — §11.4 now points here.
- `documentation/BUNDLE_HASH_TEST_VECTOR.md` + `bundle_hash_test_vector.json`.
- `pkg/vizpages/bundle.go` (`BundleHash`), `pkg/services/vizpage_export.go`
  (`BuildVizPageBundle`, `ExportVizPageHTML`).

---

## 7. Change control

The wire (endpoints, hash recipe, bundle members, error codes, schema string) is
**frozen** as of O1's completion. Any change:

1. Propose it in writing to both teams.
2. Land a **new** shared test vector if the hash or bundle members change.
3. Bump the schema string (`…/2`) for breaking changes; document the migration.
4. Update this document, `YOURQL_ONLINE_RECEIVE_SPEC.md`, and
   `SEND_VIZ_PAGES_ONLINE.md` in the same change.

---

## 8. Acceptance

| Item | Online | Local |
|---|---|---|
| R1, R3, R5, R6, R7 | ✅ | ✅ |
| R2 (token-paste in v1; interactive PKCE flow specified for v2) | ✅ | ✅ with `tokenStore` seam + keychain priority |
| R4 (snapshot-only; consent condition) | ✅ | ✅ |
| R8 (data governance) | ✅ | ✅ |
| R9 (default token expiry) | ✅ | ✅ |
| Bundle hash recipe + shared vector | ✅ | ✅ |
| R10 (snapshot republication refreshes data in place) | ✅ | ✅ |
| R11 (tenant-qualified URLs; personal orgs) | ✅ interim resolver landed; full phase planned | ✅ |
| R12 (publish-time org; Publisher capability on memberships; `publisher` in `/me`) | ✅ implemented + tested | ⏳ desktop org picker pending mirror |
| `document.html` carried verbatim / un-hashed | ✅ | ✅ (emit + carry; O1 closed) |

# YourQL Local ↔ YourQL Online — Sign-In & Auth Integration Plan

**Status:** plan / proposal. Not yet implemented.
**Scope:** adding **account authentication** to the **YourQL Local** desktop app
(`/Users/bflbarlow/Wails/YourQL`) so it can talk to the **YourQL Online** service
(`/Users/bflbarlow/Laravel/YourQL`).
**Related:**
[`documentation/SEND_VIZ_PAGES_ONLINE.md`](SEND_VIZ_PAGES_ONLINE.md) (the wire
format for publishing), `documentation/enhancements/VIZ_PAGES.md` §11
(publishing, which *consumes* the auth defined here).
**Contract of record:** the Online receive spec
(`/Users/bflbarlow/Laravel/YourQL/documentation/YOURQL_ONLINE_RECEIVE_SPEC.md`),
§0 R2 and §2. Where this plan and that spec disagree, **the receive spec wins.**

> **One-line summary.** A user can optionally **connect YourQL Online** from the
> desktop app by pasting a **`yql_...` API token** created in the web Account UI.
> We store it locally (never logged, never exported, never in a bundle), verify
> it on paste, and expose a small, typed Wails binding surface. **Connecting is
> optional — the app stays fully functional offline and without an account.**

---

## 0. What this is (and is not)

**Is:** the account layer for *our own* service. It authenticates the user to
`yourql_online`, and is the prerequisite for publishing Viz Pages (§11 of
`VIZ_PAGES.md`), and for any future online feature (sync, sharing, usage).

**Is not:**

- Not the **Google Sheets OAuth** flow. That (`pkg/services/google_auth.go`)
  authorizes access to a *user's spreadsheet* and stores its token in
  `data_sources.auth_config`. The two are unrelated trust domains and must stay
  separate (see §9).
- Not a change to the **data-source read-only invariant** (§0 of
  `AGENT_READ_FIRST.md`). The app still only ever runs `SELECT`/`WITH` against
  user data sources. Connecting talks to *our* API, never to the user's database.
- Not a requirement to use the app. No account ⇒ no online features, everything
  else unchanged.

---

## 1. Goals / non-goals

### Goals

1. One obvious **Connect / Disconnect** in Settings, with visible account state
   (including *which workspace/organization* a page publishes into).
2. **Secure token handling**: a single user-issued API token stored locally,
   never logged/exported, verified on paste, cleared on `401`.
3. A **typed, minimal Wails binding surface** (§6) the frontend can call.
4. Reuse existing patterns: `app_settings`, `runtime.EventsEmit`, the migration
   system, error sanitization.
5. Make **Viz Page publishing** work end-to-end once connected (§8).
6. **Graceful degradation**: offline/unauthenticated never crashes or blocks
   core features; the UI shows a clear state and a retry.

### Non-goals (v1)

- Password storage in the desktop app (we will never collect the user's
  password).
- An OAuth/PKCE or device-code **sign-in** flow — **later added** (§3.2:
  OAuth 2.0 Authorization Code + PKCE). Token paste remains the fallback.
- Token **refresh** machinery — **later added** for interactive sign-in (rotating
  refresh token, refresh-on-401; §3.3). Paste-only installs still have nothing
  to refresh.
- Multi-account / account switching (single active account for v1).
- End-to-end encrypted sync (future; out of scope here).
- Replacing the local SQLite as the source of truth for local data.

---

## 2. Architecture at a glance

```
┌─────────────────────────── YourQL Local (desktop) ───────────────────────────┐
│  Frontend (Svelte)                                                            │
│    Settings ▸ Account tab ──► wails bindings (app_account.go)                 │
│                                       │                                       │
│  Go                                                                          │
│    pkg/services/online_auth.go     # token paste/verify, lifecycle            │
│    pkg/services/online_client.go   # HTTP client: base URL, Bearer, retry     │
│    app_settings (yourql.db)        # token storage (local-only)               │
└───────────────────────────────────┬──────────────────────────────────────────┘
                                    │ HTTPS + Bearer
                                    ▼
┌─────────────────────────── YourQL Online (Laravel) ──────────────────────────┐
│  /api/v1/me   /api/v1/vizpages   /api/v1/vizpages/{id}/…   (API tokens)       │
│  Web UI: /account → create / list / revoke tokens                             │
└──────────────────────────────────────────────────────────────────────────────┘
```

Local data flow is unchanged: `models.DB` is still the only local store (§3.1 of
`AGENT_READ_FIRST.md`). The account layer is a **new, separate silo** (§1.6):
`pkg/services/online_*` depends on `net/http` + `app_settings`, and **nothing in
`pkg/vizpages`** ever sees a token.

---

## 3. Authentication model

### 3.1 Token type

| Token | Lifetime | Storage key | Notes |
|---|---|---|---|
| **API token** (`yql_<id>_<secret>`) | long; **default 90-day expiry** on the server, "no expiry" is opt-in (receive spec R9) | `yourql_web_api_token` | `Authorization: Bearer <token>`. Sent on every online call. Created in the **web** Account UI, shown once, pasted here. |
| **Account profile** | — | `yourql_web_account` | JSON: `{id, email, name, organization:{id,name,slug}, role, scopes}`. Non-secret, safe to display. |
| **Web base URL** | — | `yourql_web_url` | Defaults to the hosted endpoint; overridable for self-hosting. Dev override: `YOURQL_ONLINE_BASE_URL` env (forced). |

These keys live in the existing `app_settings` table (key/value), matching
`VIZ_PAGES.md` §11.4, and avoid a new table.

**Live with interactive sign-in** (`YOURQL_ONLINE_LOCAL_LOGIN.md`):
`yourql_web_refresh_token` (a rotating `yqr_...` token) and
`yourql_web_token_expiry` (an RFC 3339 hint used for proactive refresh). Both
are absent for a token-paste install (a pasted token is not refreshable) and are
populated only by the interactive flow.

### 3.2 How the token is obtained (v1 primary: paste)

The desktop never mints tokens and never collects a password. The v1 flow is:

1. The user signs in on the **website** Account page and clicks **Create token**
   (scopes: `vizpages:publish`, `vizpages:read`, `account:read`). The full
   `yql_...` token is shown **exactly once**.
2. The desktop Settings ▸ Account tab has a **paste field** and a **Verify**
   button (and a deep link that opens the web Account page in the system
   browser, so the flow is one click away).
3. **Verify** calls `GET /api/v1/me`; on success we store the token + profile and
   show the workspace/org it publishes into.

Suggested desktop copy: *"YourQL Online uses access tokens. Create one on the
web, then paste it here. You can revoke it any time."*

**Interactive sign-in (implemented, additive to paste).** The Account tab shows
**Sign in with YourQL Online** (primary) *and* the paste affordance
(secondary/advanced). Sign-in is OAuth 2.0 Authorization Code + PKCE (S256) with
a loopback redirect, per the frozen contract in
**`documentation/YOURQL_ONLINE_LOCAL_LOGIN.md`**: the desktop opens the system
browser, captures the `code` on a one-shot `127.0.0.1` listener, verifies
`state`, and exchanges it at `POST /oauth/token` for a `yql_...` access token
(1 h) plus a rotating `yqr_...` refresh token. The access token is an ordinary
row in the same `api_tokens` table, so `/api/v1/*`, the scopes, and the token
guard are unchanged and paste keeps working. The original advisory sketch is
`documentation/INTERACTIVE_SIGNIN_SUGGESTION.md`; Online's review is
`YOURQL_LOCAL_INTERACTIVE_SIGNIN_REVIEW.md`. The desktop client lives in
`pkg/services/online_login.go` (+ `loopback.go`).

**Explicitly not doing:** collecting the user's email/password in the desktop
app. Any password form belongs on the website, not here.

### 3.3 Token lifecycle

- **Verify on paste**: `GET /api/v1/me` must succeed before we store the token;
  a bad token is rejected at the point of entry with a clear message.
- **`401` → refresh once, then clear.** For an interactive sign-in (a refresh
  token is present) the first `401` triggers a single-flight refresh
  (`grant_type=refresh_token`) and the call is retried; a token within 60 s of
  expiry is refreshed proactively through the same guard. If the refresh is
  rejected `invalid_grant`, the tokens are cleared and the UI shows "Sign in
  again" (and emits `onlineAccountChanged {connected:false}`). For a paste-only
  install (no refresh token) a `401` means revoked/bad: clear and prompt to
  re-paste, with **no** refresh attempt.
- **Sign-out / Disconnect**: best-effort `POST /oauth/revoke` (the refresh
  token), then clear all `yourql_web_*` keys locally. A deep link to the web
  Account page remains for token revocation. Local data is untouched.
- **Offline**: if the service is unreachable, keep the token; surface a "can't
  reach YourQL Online" state. Never block core app features.

---

## 4. Storage & secrets

- **Local-only, plaintext-at-rest** — same posture as existing API keys and DB
  passwords (§3.5 of `AGENT_READ_FIRST.md`): stored in `yourql.db`, which is
  local to the machine.
- **Never logged.** No `slog`/`log`/diagnostic-log entry may contain the token,
  the `Authorization` header, or a token's `secret` part.
- **Redaction is mandatory**, not aspirational. The diagnostic logger
  (`pkg/services/diagnostic_log.go` / `diagnostic_transport.go`) must scrub
  `Authorization` and `token` fields (and URL query strings) **before**
  persisting. Add a test asserting a token never lands in `diagnostic_log`
  (mirrors the credential-redaction gap already flagged for the logger).
- **Never exported.** The database-export path (`ExportDatabase`) and the
  Viz Page bundle/HTML export must **exclude** `yourql_web_*` keys. Verify the
  export table allow-list does not include them and that bundles never read
  `app_settings`.
- **Keychain, prioritized (not deferred).** The token is a long-lived bearer
  credential, so an OS-keychain backing store (macOS Keychain / Windows
  Credential Manager / libsecret) is a first-class goal, not a phase-4 nicety
  (receive spec R9). Design storage behind a small interface now
  (`tokenStore`) so the keychain can replace `app_settings` without touching
  callers.
- **Keychain opt-out (macOS).** Because an ad-hoc-signed dev build triggers the
  macOS access prompt, the Account tab has a **Token storage** toggle
  (`online_keychain_enabled`, default on). Disabling it moves the token to
  `app_settings` and deletes the Keychain item. Items are created with
  `KeychainTrustApplication: true` so macOS does not prompt on every read.

---

## 5. HTTP client (`pkg/services/online_client.go`)

A single client used by all online calls (auth + publishing + future). Account
state and the token-store seam live in `pkg/services/online_account.go` +
`pkg/services/online_tokenstore*.go` (keychain on macOS, app_settings fallback):

```go
type OnlineClient struct {
    BaseURL string        // from yourql_web_url, default hosted
    HTTP    *http.Client  // Timeout: 30s
}

// do attaches Authorization: Bearer <token>, retries transient failures, and
// returns a typed error. On 401 it clears the stored token and surfaces
// unauthenticated (no refresh).
func (c *OnlineClient) do(ctx context.Context, method, path string, body any, out any) error
```

> **IDs are opaque.** The client decodes account/org `id` values as strings but
> tolerates integers (`flexString`), since YourQL Online uses integer primary
> keys while the receive spec's examples show string ids. Never interpret an id.

- **Base URL**: `yourql_web_url`, default the hosted endpoint. Validate scheme is
  `https` (allow `http://localhost` for dev).
- **Env override (dev)**: `YOURQL_ONLINE_BASE_URL`, read at startup from `.env`
  (working directory, and `~/.yourql/.env` so a double-clicked `.app` launched
  with cwd=`/` still picks it up) or the process environment. When set it is
  **forced** — it wins over both the stored `yourql_web_url` and the build-time
  default. E.g. `YOURQL_ONLINE_BASE_URL=http://127.0.0.1:8000` points the desktop
  app at the local Online dev server. Validated with `ValidateBaseURL`; an
  invalid value is logged and ignored. Remove the line to revert.
- **Auth header**: `Authorization: Bearer <token>`.
- **Retry**: reuse the transient-retry pattern from `llm_retry.go` — retry
  `5xx` / `429` / network errors with backoff; **do not** retry `4xx` (including
  `401`).
- **Timeouts & cancellation**: honor the app `ctx`; per-request timeout.
- **Error taxonomy**: map to a small enum (`unauthenticated`, `forbidden`,
  `not_found`, `conflict`, `bundle_mismatch`, `data_source_unmapped`,
  `secret_detected`, `bundle_invalid`, `unsupported_schema`, `rate_limited`,
  `server_error`, `network`) so the UI can react without string matching. This
  mirrors the Online error envelope (receive spec §9). Wrap raw messages;
  sanitize before display (§3.9).
- **User-Agent**: `YourQL/<appVersion> (<os>)` — `appVersion` is already injected
  at build time and is `"dev"` for local builds.

---

## 6. Wails bindings (`app_online.go`, on `*App`)

Keep bindings **small, typed delegators** (§2.1) — no `*http.Client`,
`context.Context`, or raw structs leaking to the frontend.

| Binding | Returns | Purpose |
|---|---|---|
| `VerifyOnlineToken(token string) (map[string]any, error)` | `{email, name, organization:{id,name,slug}, scopes}` | Validate a pasted token via `/api/v1/me`; on success store it. |
| `GetOnlineAccount() (map[string]any, error)` | `{connected, email, name, organization:{id,name,slug}, scopes, verified_at}` | Current state for the UI. Never returns the token. |
| `SignInOnline() (map[string]any, error)` | `{connected, email, name, organization, scopes}` | Run the interactive PKCE flow: open the system browser, wait for the loopback redirect, store the tokens + profile. Blocks until done / cancelled / timed out. |
| `CancelOnlineSignIn() error` | — | Abort an in-progress interactive sign-in. |
| `SignOutOnline() error` | — | Revoke the refresh token (best-effort) and clear all `yourql_web_*` keys locally. |
| `OpenOnlineTokenPage() error` | — | Open `<yourql_web_url>/account` in the system browser (deep link to token creation). |
| `SetOnlineBaseURL(url string) error` | — | Advanced/self-host; validates `https`. |

> There is deliberately **no** `RefreshOnlineAccount` binding: refresh is internal
> (single-flight, on `401` / near expiry), so the UI never drives it.

Publishing bindings (`PublishVizPage`, etc., per `VIZ_PAGES.md` §11) call
`OnlineClient` internally and return a **plain error string** on failure, so the
frontend never sees a token or a raw URL.

### Events (`runtime.EventsEmit`)

| Event | Payload | When |
|---|---|---|
| `onlineAccountChanged` | `{connected, email?, organization?}` | Token stored, cleared, or rejected by `401`. |
| `onlinePublishProgress` | `{viz_page_id, phase}` | Publishing progress (per `VIZ_PAGES.md`). |

---

## 7. Settings UI

Add a dedicated **Account** tab to `SettingsView.svelte`
(`frontend/src/components/settings/tabs/AccountTab.svelte`), modeled on the
existing tab pattern (load state on mount, call bindings, show inline status).

Contents:

- **Not connected**: a **Sign in with YourQL Online** button (primary; calls
  `SignInOnline()`, showing a "Waiting for your browser…" state with a **Cancel**
  button that calls `CancelOnlineSignIn()`), then an **or paste a token**
  affordance — a field, a **Verify** button, and a **Create a token** button that
  calls `OpenOnlineTokenPage()`.
- **Connected**: email + workspace/organization + scopes; a **Disconnect**
  button (confirm — it's a session-ending action, per §3.9) plus a link to the
  web Account page to revoke server-side.
- **Service URL** (advanced, collapsible): `yourql_web_url`, default hosted.
- **Token storage** (macOS only; shown when `OnlineKeychainAvailable()`): a
  checkbox for `online_keychain_enabled`. Toggling migrates the token between the
  Keychain and `app_settings`, and warns that disabling stores it in plaintext.
- **What connecting enables** copy: publishing/sharing Viz Pages; a note that
  local data never leaves the machine except when explicitly published (and that
  a snapshot publish uploads the report's data — see
  `SEND_VIZ_PAGES_ONLINE.md` and receive spec §8.3).
- **Offline/error states** with a Retry — never a blank panel (§3.9).

Dark mode: use existing CSS variables; verify both themes (§3.6).

---

## 8. Relationship to Viz Page publishing

This auth layer is the **prerequisite** for `VIZ_PAGES.md` §11:

- `PublishVizPage` obtains the token via `OnlineClient`, then
  `POST /api/v1/vizpages` (multipart field `bundle` — the zip from
  `BuildVizPageBundle`) with header **`Idempotency-Key: <bundle_hash>`**.
- Treat `remote_id` as **opaque**; use the returned `remote_url`. Accept both
  `201 Created` (new) and `200 OK` (identical republish) as success.
- To change visibility without minting a new `bundle_hash`, call
  `PATCH /api/v1/vizpages/{id}` (receive spec §4.4) rather than editing
  `publish.visibility` in the YAML.
- If not connected, the Publish action is disabled with a "Connect to publish"
  affordance that deep-links to the Account tab.
- Snapshot publishing sends **data, not credentials** (see
  `SEND_VIZ_PAGES_ONLINE.md` §7); the only secret on the wire is the Bearer
  token, which stays in the `Authorization` header and is never logged. The
  desktop must show the plain-language **"publishing uploads this report's data
  to YourQL Online"** consent before the first publish (receive spec §8.3).

---

## 9. Keeping the two auth domains separate

| | Google Sheets OAuth | YourQL Online account |
|---|---|---|
| Purpose | Access a user's spreadsheet | Authenticate to *our* service |
| Client | Bundled client id/secret | None (user-issued API token) |
| Token storage | `data_sources.auth_config` | `app_settings.yourql_web_api_token` |
| Scope | `spreadsheets.readonly` | `vizpages:publish`, `vizpages:read`, `account:read` |
| Revoke | Google revoke endpoint | Web Account UI (no desktop revoke in v1) |

Do not reuse `auth_config`, `StartLoopbackServer`'s Google config, or the
`googleAuth*` event names for the account flow. (If a future interactive flow is
built, share the generic **loopback helper** by extracting the `127.0.0.1`
redirect server into a reusable function — but keep the flows, storage, and
events distinct.)

---

## 10. Security

- **TLS required** for any non-localhost `yourql_web_url`.
- **No password** ever touches the desktop app.
- **No token** in logs, exports, bundles, URLs, or error messages. Sanitize
  before display (§3.9).
- **Minimal scope**: request only what publishing needs.
- **Explicit consent**: connecting is user-initiated; nothing auto-authenticates.
- **Fail closed**: on `401`, clear the token rather than keep a known-bad one.
- **Keychain** for the token (or a documented plan to get there), because the
  token is long-lived (receive spec R9).

---

## 11. Risk / reward analysis (per §4.4)

- **Change:** add an optional account token-paste + verification + a small online
  HTTP client to the desktop app; wire it to Viz Page publishing.
- **Fundamental goal impact:** **No impact on answer accuracy** (untouched). It
  **enables delivery** of a new capability (publishing/sharing) without
  affecting any existing local feature.
- **Risk category(ies):** Credential exposure (highest), regression (low),
  user trust (medium if handled poorly), network (new outbound calls).
- **Failure mode(s):**
  - A token is logged or exported → credential exposure. *Mitigation:* strict
    redaction + a test asserting the token never reaches `diagnostic_log`/exports;
    export allow-list excludes `yourql_web_*`.
  - A long-lived token sits in plaintext forever → large blast radius.
    *Mitigation:* default 90-day server expiry, minimal scopes, keychain
    storage, easy disconnect.
  - `401` handled as "expired" → confusing UI. *Mitigation:* `401` = revoked/bad;
    clear + prompt to re-paste (§3.3).
  - Offline service → app appears broken. *Mitigation:* keep core features
    independent; show a retry state; never block startup on the network.
  - Untrusted/self-hosted URL → token leak. *Mitigation:* require `https`
    (except localhost), user-initiated URL change.
  - **Snapshot publish uploads the report's data** → data leaves the machine.
    *Mitigation:* explicit plain-language consent before first publish; document
    the server-side retention/erasure policy (receive spec §8.3).
- **Reward:** unlocks online publishing/sharing for every user who wants it,
  while preserving the "local-first, private, no account required" promise for
  everyone else.
- **Mitigations:** additive only (new files, new settings keys, new bindings,
  new tab); no schema change to existing tables; no change to SQL execution or
  the read-only invariant; `go vet` + `go test` + `svelte-check`; manual test of
  paste/verify/`401`/disconnect and of offline behavior.
- **Decision:** **Proceed with changes** — implement behind the additive plan
  in §12, and keep the "no account required" guarantee.

> Append this analysis to `documentation/RISK_ANALYSIS_LOG.md` when the work
> starts (§4.4), or link this section.

---

## 12. Implementation plan (phased)

**Phase 1 — Auth core (no UI).**
- `pkg/services/online_auth.go`: token paste/verify (`GET /api/v1/me`), token
  lifecycle, `tokenStore` over `app_settings` (interface so keychain can swap
  in).
- `pkg/services/online_client.go`: base URL, Bearer, retry, error taxonomy,
  `401` → clear.
- `app_account.go`: the §6 bindings + events.
- Tests: verify-on-paste, `401`-clears, redaction (no token in
  `diagnostic_log`), export excludes `yourql_web_*`.

**Phase 2 — Settings UI.**
- `AccountTab.svelte` + wire into `SettingsView.svelte`; dark-mode + state tests.

**Phase 3 — Publishing.**
- `pkg/services/vizpage_publish.go` using `OnlineClient`; enable/disable the
  Publish action by account state; publish-consent step; progress events.

**Phase 4 — Hardening.**
- OS keychain for the token; rate-limit backoff tuning; optional deep-link
  polish.

**Phase 5 — Docs.**
- Update `AGENT_READ_FIRST.md` (§3.4 tables, §3.5 security, §7 file rows) and
  cross-link this doc + `VIZ_PAGES.md` §11.

---

## 13. Testing checklist

- [ ] Paste a valid token → `VerifyOnlineToken` returns the profile + org;
      `GetOnlineAccount` shows connected.
- [ ] Paste an invalid/revoked token → rejected at paste with a clear message;
      nothing stored.
- [ ] A stored token that later returns `401` → cleared; UI shows "paste a new
      one"; no refresh attempt.
- [ ] Disconnect → all `yourql_web_*` keys cleared; local data intact.
- [ ] Offline / service down → clear error state; core features unaffected.
- [ ] **No token** appears in `yourql.log`, `diagnostic_log`, DB exports, or
      bundles.
- [ ] Dark + light mode of the Account tab.
- [ ] Self-hosted URL: `https` enforced (localhost allowed).
- [ ] Publish is disabled when not connected; the publish-consent step is shown
      before the first snapshot publish.
- [ ] `go vet ./...`, `go test ./...`, `svelte-check` all clean.

---

## 14. Decisions (resolved by the receive spec)

The Online receive spec answered the questions this plan originally raised:

1. **Auth surface:** no OAuth/PKCE/device flow in v1 — **user-issued `yql_...`
   API tokens**, pasted into Settings (R2, §2).
2. **Client registration:** N/A — there is no OAuth client.
3. **Token policy:** **default 90-day expiry**, "no expiry" opt-in; no rotation
   (R9, §2.3).
4. **Scopes:** `vizpages:publish`, `vizpages:read`, `account:read` (§2.3).
5. **Revoke/logout:** in the **web Account UI**; the desktop only clears its
   local copy (§2.5).
6. **Base URL(s):** configured via `yourql_web_url`; self-hosting supported
   (https enforced).
7. **Profile:** `GET /api/v1/me` returns `{id, email, name, organization:{id,
   name, slug}, role, scopes}` (§4.8) — the desktop shows the workspace.
8. **Error envelope:** `{"error":{code,message,details}}`; mapped in §5.

**Still open (for the Online team):**

- Confirm the **50 MiB** default bundle ceiling against the largest realistic
  page (receive spec §13 #5).
- Confirm the desktop may **surface the publish-consent copy** and that a
  **90-day** default payload TTL is acceptable (receive spec §13 #7).
- For live mode (deferred): confirm the publisher selects the server-side data
  source **in the Online UI** (receive spec §13 #6).

---

## Appendix A — New/changed files (planned)

| File | Change |
|---|---|
| `pkg/services/online_auth.go` | New — token paste/verify, lifecycle, `tokenStore`. |
| `pkg/services/online_client.go` | New — base URL, Bearer, retry, error taxonomy. |
| `pkg/services/vizpage_publish.go` | New (Phase 3) — publish via `OnlineClient`. |
| `app_account.go` | New — §6 bindings + events. |
| `frontend/src/components/settings/tabs/AccountTab.svelte` | New — Account UI. |
| `frontend/src/components/settings/SettingsView.svelte` | Add the Account tab. |
| `documentation/AGENT_READ_FIRST.md` | Document the new silo, keys, and files. |
| `documentation/RISK_ANALYSIS_LOG.md` | Append the §11 analysis. |

## Appendix B — New `app_settings` keys

| Key | Secret? | Purpose |
|---|---|---|
| `yourql_web_url` | no | Online base URL (default hosted). |
| `yourql_web_api_token` | **yes** | The `yql_...` API token (Bearer). Created in the web UI, pasted here. |
| `yourql_web_account` | no | Profile JSON (id, email, name, organization, role, scopes). |
| `yourql_web_refresh_token` | **yes** | Rotating `yqr_...` refresh token; set only by interactive sign-in. |
| `yourql_web_token_expiry` | no | RFC 3339 access-token expiry hint (proactive refresh). |

`yourql_web_api_token` (and any future secret) is **excluded from every export
and log**.

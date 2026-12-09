# YourQL Online ↔ Local — Interactive Login

**Status:** Implementation contract. Supersedes the advisory sketch in
`INTERACTIVE_SIGNIN_SUGGESTION.md`; the shape agreed here is the one to build.
**Owners:** Online (provider, `/Users/bflbarlow/Laravel/YourQL`) · Local (client,
`/Users/bflbarlow/Wails/YourQL`).
**Contract of record:** `YOURQL_ONLINE_LOCAL_AGREEMENT.md` (this doc amends R2 —
see §14).
**Companions:** `ONLINE_INTEGRATION.md` (Local auth plan),
`YOURQL_ONLINE_RECEIVE_SPEC.md` (receive spec),
`YOURQL_LOCAL_INTERACTIVE_SIGNIN_REVIEW.md` (the review that produced this).

> **v1 is unaffected.** Token-paste (`yql_...`) ships and stays as the fallback.
> This document specifies the *interactive* path that sits in front of the same
> token table. Nothing here changes publishing, bundles, or the wire contract of
> `/api/v1/*`.

**Implementation status (Online, 2026-12-09):** the provider for §4–§6 is built and tested — schema, `services/oauth`, `handlers/oauth`, routes, consent/error views, the `yourql-desktop` seeder, and the public-endpoint CSRF exemption. Token-paste remains the v1 default; the interactive path is live and ready.

**Implementation status (Local, 2026-12-09):** the desktop client for §7 is built and live-verified against the dev server — PKCE (S256) + loopback sign-in, refresh-on-401 (single-flight), revoke-on-sign-out, and the Account-tab "Sign in" UI (paste retained). Files: `pkg/services/online_login.go`, `loopback.go`, `online_client.go` (OAuthToken/OAuthRevoke), `app_online.go`.

This changes no ruling.

---

## 1. TL;DR

- **Mechanism:** Authorization Code + **PKCE (S256)** with a **loopback
  redirect** (`http://127.0.0.1:<port>/callback`). RFC 8252, no client secret.
- **The access token is a `yql_<id>_<secret>` token.** The OAuth token endpoint
  mints an ordinary row in the existing `api_tokens` table. Therefore
  `/api/v1/*`, `/api/v1/me`, the scopes, and the guard are **unchanged**.
- **New on Online:** `GET/POST /oauth/authorize`, `POST /oauth/token`,
  `POST /oauth/revoke`, and three tables (`oauth_clients`,
  `oauth_auth_codes`, `oauth_refresh_tokens`). No PHP framework exists here —
  this is hand-rolled Go.
- **New on Local:** a loopback sign-in flow reusing the generic helper already in
  `pkg/services/google_auth.go`, a PKCE verifier, refresh-on-401, and two UI
  states. The `tokenStore` seam and the `OnlineClient` already exist.
- **Token-paste remains.** The Account tab shows "Sign in" *and* "or paste a
  token".

---

## 2. Decisions (locked)

| # | Decision |
|---|---|
| D1 | Flow = Authorization Code + PKCE (S256), loopback redirect. No client secret, no webview, no deep link. |
| D2 | **Access token = `yql_...`**, minted via `models.NewAPIToken`, 1-hour TTL. Reuses the existing guard. |
| D3 | Refresh token = opaque `yqr_<id>_<secret>`, hashed at rest, **rotating** (single use). |
| D4 | Authorization codes are single-use, ≤ 60 s, stored hashed. |
| D5 | Consent is a minimal first-party **Go template** that lists the scopes. |
| D6 | Redirect allow-list = **loopback only**, host exactly `127.0.0.1`/`[::1]`, port wildcarded. |
| D7 | OAuth endpoints return **RFC 6749 error JSON**; `/api/v1/*` keeps the app envelope. |
| D8 | Token-paste is retained; interactive sign-in is additive. |

---

## 3. End-to-end flow

```
 YourQL Local (desktop)            System browser              YourQL Online
        │                                │                          │
   1. click "Sign in"                    │                          │
        │  verifier = random(43..128)    │                          │
        │  challenge = S256(verifier)    │                          │
        │  state = random(32)            │                          │
        │  start loopback 127.0.0.1:P    │                          │
        │  open ────────────────────────►│                          │
        │  GET {base}/oauth/authorize?response_type=code             │
        │      &client_id=yourql-desktop&redirect_uri=http://127.0.0.1:P/callback
        │      &scope=vizpages:publish vizpages:read account:read
        │      &state=…&code_challenge=…&code_challenge_method=S256 ─►│
        │                                │  2. not signed in? ──────►│
        │                                │◄─ 302 /login (intended) ──│
        │                                │  3. login + consent ─────►│
        │                                │◄─ 302 http://127.0.0.1:P/callback
        │                                │      ?code=…&state=… ─────│
        │◄─ 4. GET /callback?code&state ─│                          │
        │  verify state (reject on mismatch)                        │
        │  5. POST {base}/oauth/token (form) ──────────────────────►│
        │      grant_type=authorization_code&code=…&redirect_uri=…   │
        │      &client_id=yourql-desktop&code_verifier=…            │
        │◄─ 6. {access_token, token_type, expires_in, refresh_token, scope}
        │  7. store; GET /api/v1/me → profile; emit onlineAccountChanged
```

**Refresh (silent, on `401` or when expired):**

```
POST {base}/oauth/token
  grant_type=refresh_token&refresh_token=yqr_…&client_id=yourql-desktop
→ 200 {access_token, expires_in, refresh_token(new), scope}      # rotation
→ 400 invalid_grant ⇒ clear locally, prompt to sign in again
```

**Sign-out:**

```
POST {base}/oauth/revoke  (token=<refresh>, token_type_hint=refresh_token)  # best-effort
clear yourql_web_api_token / _refresh_token / _token_expiry / _account
emit onlineAccountChanged {connected:false}
```

---

## 4. Online — endpoint contract

All OAuth endpoints live under `/oauth/*`. They are **not** under `/api/v1`, so
they do **not** use the `{"error":{"code",…}}` envelope (see §10).

### 4.1 `GET /oauth/authorize`

Session-authenticated (`auth.Authenticate` — a guest is redirected to `/login`
and returned here automatically via the framework's intended-URL handling).
Renders the consent template on success.

| Query param | Required | Rule |
|---|---|---|
| `response_type` | ✔ | must be `code` |
| `client_id` | ✔ | must match a registered `oauth_clients.client_id` |
| `redirect_uri` | ✔ | must be an exact match in that client's allow-list |
| `scope` | ✔ | space-delimited subset of `vizpages:publish vizpages:read account:read` |
| `state` | ✔ | echoed back verbatim |
| `code_challenge` | ✔ | 43–128 chars, base64url |
| `code_challenge_method` | ✔ | must be `S256` (reject `plain`) |

- **Valid** → `200` consent page (lists the requested scopes; hidden fields carry
  the request).
- **Invalid** → if `redirect_uri` is *not* a valid allow-listed URI, render a
  `400` error page (never redirect to an unvalidated URI); otherwise
  `302 redirect_uri?error=invalid_request&error_description=…&state=…`.

### 4.2 `POST /oauth/authorize` (consent decision)

Session + **CSRF** (`middleware.ValidateCSRFToken`, `X-CSRF-TOKEN`, `419` on
mismatch). Body: the same fields plus `decision=allow|deny`.

- `allow` → mint a code, `302 redirect_uri?code=<code>&state=<state>`.
- `deny` → `302 redirect_uri?error=access_denied&state=<state>`.

Codes: 32 random bytes, base64url; stored **hashed** (`sha256`), single-use,
`expires_at = now + 60s`, bound to `client_id`, `redirect_uri`, `user_id`,
`scopes`, `code_challenge`.

### 4.3 `POST /oauth/token`

Public (no session). `Content-Type: application/x-www-form-urlencoded`.
The framework reads form values off the underlying `*http.Request`.

**Grant `authorization_code`** — fields: `grant_type`, `code`, `redirect_uri`,
`client_id`, `code_verifier`.

Validation: code exists, not consumed, not expired; `client_id` and
`redirect_uri` match those stored with the code; `S256(code_verifier) ==
code_challenge`; `scope` (if sent) is a subset. On success, mark the code
consumed and mint tokens.

```json
200 OK
{
  "access_token": "yql_7f3k9qz2abcd_9m2…",
  "token_type": "Bearer",
  "expires_in": 3600,
  "refresh_token": "yqr_2p8xq1zzzzzz_4n7…",
  "scope": "vizpages:publish vizpages:read account:read"
}
```

**Grant `refresh_token`** — fields: `grant_type`, `refresh_token`, `client_id`.

Validation: refresh exists, not revoked, not expired; `client_id` matches. On
success: **rotate** (mark the old refresh replaced, issue a new refresh), revoke
the previously-issued access token, and mint a fresh access token.

Errors (RFC 6749 §5.2, HTTP `400`): `invalid_request`, `invalid_client`,
`invalid_grant`, `unauthorized_client`, `unsupported_grant_type`,
`invalid_scope`.

### 4.4 `POST /oauth/revoke`

Public, form-encoded. Fields: `token`, `token_type_hint` (`access_token` |
`refresh_token`). Revokes the matching `api_tokens` and/or
`oauth_refresh_tokens` row. **Always `200 OK`** (idempotent; RFC 7009 — never
leak whether the token existed).

### 4.5 `GET /api/v1/me`

**Unchanged.** The desktop calls it after storing the token to populate
`yourql_web_account`. Existing shape: `{id, name, email, role, scopes,
organization:{id,name,slug}}` with **string** ids.

---

## 5. Online — data model

Three new tables; the access token reuses the existing one.

**`oauth_clients`** — the public client registry.

| Column | Notes |
|---|---|
| `id` | PK |
| `client_id` | unique, e.g. `yourql-desktop` (public, not a secret) |
| `name` | shown on the consent screen ("YourQL Local") |
| `redirect_uris` | allow-list; JSON array or newline text |
| `created_at` | |

**`oauth_auth_codes`** — short-lived, single-use.

| Column | Notes |
|---|---|
| `id` | PK |
| `code_hash` | `sha256(code)`; the code is never stored in clear |
| `client_id`, `user_id` | FKs / references |
| `redirect_uri` | the exact URI bound at authorize time |
| `scopes` | space-delimited |
| `code_challenge`, `code_challenge_method` | PKCE binding (`S256`) |
| `expires_at`, `consumed_at` | `≤ 60 s`; consumed exactly once |
| `created_at` | |

**`oauth_refresh_tokens`** — rotating.

| Column | Notes |
|---|---|
| `id` | PK |
| `token_id` | public id part (`yqr_<id>_<secret>`) |
| `token_hash` | `sha256(secret)` (same posture as `api_tokens`) |
| `user_id`, `client_id` | references |
| `scopes` | space-delimited |
| `access_token_id` | the current `api_tokens` row this refresh issued |
| `replaced_by_id` | nullable; set on rotation (audit chain) |
| `expires_at`, `revoked_at` | rolling 90-day default |
| `created_at` | |

**Access tokens** are ordinary `api_tokens` rows: `models.NewAPIToken(user.ID,
user.OrganizationID, "YourQL Local", scopes, &expiresAt)` with
`expiresAt = now + OAUTH_ACCESS_TTL`. No schema change.

---

## 6. Online — implementation steps

1. **Migrations** (`database/migrations/`, registered in `migrations.go:All`):
   `…_create_oauth_clients_table`, `…_create_oauth_auth_codes_table`,
   `…_create_oauth_refresh_tokens_table`.
2. **Models** (`models/`): `oauthclient.go`, `oauthcode.go`,
   `oauthrefreshtoken.go`. Add `NewOAuthRefreshToken` / `ParseOAuthRefreshToken`
   mirroring `APIToken`'s `id`/`secret`/hash helpers (reuse
   `models.HashTokenSecret`). Add `database/factories/` for each.
3. **Handlers** (`handlers/oauth/`): `authorize.go` (GET+POST), `token.go`,
   `revoke.go`. Keep them thin; put PKCE verification and validation in a small
   `services/oauth` package so it is unit-testable.
4. **Routes** (`routes/`):
   - `web.go`: `GET /oauth/authorize` and `POST /oauth/authorize` behind
     `auth.Authenticate` (the POST also behind CSRF).
   - a public group (no `auth.Via`) for `POST /oauth/token`, `POST /oauth/revoke`.
   - a named route for the consent view.
5. **Views** (`resources/views/oauth/consent.html`): top-level content (no
   `{{define}}`), listing scopes and posting the decision with a CSRF field.
6. **Config / seeder**: `OAUTH_ACCESS_TTL` (default `1h`), `OAUTH_REFRESH_TTL`
   (default `2160h` = 90 d), `OAUTH_CLIENT_ID` (default `yourql-desktop`),
   `OAUTH_REDIRECT_HOSTS` (default `127.0.0.1,[::1]`). Seed the `yourql-desktop`
   client with a loopback allow-list.
7. **Redirect validation**: a single function that parses the URI and accepts
   only `http` + host in `OAUTH_REDIRECT_HOSTS` (port ignored/any). Reject
   `localhost` and any non-loopback host. Unit-test it hard.
8. **Audit**: emit `AuditLogin`-style rows for `oauth.authorized`,
   `oauth.token_issued`, `oauth.revoked` (reuse `models.RecordAudit`).
9. **Tests** (§13).

---

## 7. Local — implementation steps

1. **Extract the loopback helper.** `pkg/services/google_auth.go` already has
   `StartLoopbackServer(ctx) (authURL string, resultCh <-chan LoopbackResult,
   err error)`. Generalize the `127.0.0.1:0` listener into a reusable helper
   (e.g. `loopback.go`) that returns `(redirectURI string, results
   <-chan Callback, err error)` and closes after the first callback. Note: today
   `StartLoopbackServer` also performs the Google token exchange internally
   (`LoopbackResult` carries a Google token), so the extraction must split the
   bare listener/callback (yielding `code` + `state`) from the provider-specific
   exchange. Keep the Google flow and the account flow **separate** in storage,
   events, and config (`ONLINE_INTEGRATION.md` §9).
2. **`pkg/services/online_login.go`** — the sign-in flow:
   - generate `code_verifier` (43–128 base64url), `code_challenge = S256`,
     `state` (32 bytes);
   - start the loopback, build the authorize URL, `runtime.BrowserOpenURL`;
   - wait on the callback (short timeout), **verify `state`**, take `code`;
   - `POST /oauth/token` (form-encoded) via a new `OnlineClient.OAuthToken` call;
   - store tokens, call `Me`, emit `onlineAccountChanged`.
3. **Token store** — the reserved seams go live:
   `yourql_web_refresh_token`, `yourql_web_token_expiry` (named in
   `ONLINE_INTEGRATION.md` §3.1; currently doc-level only — no code constants
   yet, Local adds them). Access token stays under
   `yourql_web_api_token`; profile stays under `yourql_web_account`.
   Implement **single-flight refresh + retry-once-on-401**.
4. **`OnlineClient` additions** (`pkg/services/online_client.go`):
   `OAuthToken(ctx, form url.Values) (*TokenResponse, error)` and
   `OAuthRevoke(ctx, token, hint string) error`. Form-encoded requests; parse
   the RFC 6749 error shape into the existing `OnlineError` taxonomy
   (`invalid_grant` → `OnlineErrUnauthenticated`).
5. **Bindings** (`app_online.go`): un-remove the seams named in
   `ONLINE_INTEGRATION.md` §6 — `SignInOnline() (map[string]any, error)`,
   `CancelOnlineSignIn() error`, and extend `SignOutOnline()` to call
   `OAuthRevoke` first. `OpenOnlineTokenPage()` stays for the paste path.
6. **UI** (`AccountTab.svelte`): a **Sign in** button beside the paste field, a
   "waiting for your browser…" state with **Cancel**, and clear errors. Paste
   remains as "or paste a token".
7. **Tests** (§13).

---

## 8. Token lifecycle

| Token | Value | TTL | Storage (Local) |
|---|---|---|---|
| Access | `yql_<id>_<secret>` | `OAUTH_ACCESS_TTL` (1 h) | `yourql_web_api_token` |
| Refresh | `yqr_<id>_<secret>` | `OAUTH_REFRESH_TTL` (90 d, rolling) | `yourql_web_refresh_token` |
| Expiry hint | RFC 3339 | — | `yourql_web_token_expiry` |

- **Proactive refresh** when `expiry - 60s < now`; **reactive refresh** on the
  first `401`. Both go through the same single-flight guard.
- **Rotation:** each refresh returns a *new* refresh token and revokes the old
  one. A reuse of a rotated refresh is `invalid_grant` (and may revoke the chain).
- **`401` handling:** refresh once; if refresh fails → clear all
  `yourql_web_*` token keys, emit `onlineAccountChanged {connected:false}`, and
  show "Sign in again". Never keep a known-bad token.
- **Sign-out:** `POST /oauth/revoke` (best-effort) then clear locally. Local
  data is untouched.

---

## 9. Security requirements (non-negotiable)

- **PKCE S256 required**; `plain` rejected.
- **`state` verified**; mismatch ⇒ abort and surface an error, never exchange.
- **Loopback listener** bound to `127.0.0.1` only, one-shot, short timeout,
  closed after the first callback; reject requests whose `Host` is not
  loopback.
- **Codes** single-use, ≤ 60 s, hashed at rest, bound to `client_id` +
  `redirect_uri`.
- **No client secret** anywhere in the desktop app.
- **No password** ever touches the app (the browser owns the login form).
- **Redirect allow-list** is loopback-only, exact-host validated (§6.7).
- **Never log** tokens, codes, `code_verifier`, or the `Authorization` header
  (existing redaction rule; add a test that a `yqr_`/`yql_` value never reaches
  `diagnostic_log`).
- **Keychain-first** storage (already implemented; the macOS opt-out stays).
- **Refresh rotation** with reuse detection.

---

## 10. Error taxonomy

**OAuth endpoints** (`/oauth/*`) return **RFC 6749** JSON — `{"error",
"error_description"}` — and HTTP `400` (or `302` with `error=` at authorize).
They do **not** use the app envelope.

**`/api/v1/*`** keeps the frozen envelope `{"error":{"code","message",
"details"}}` (`YOURQL_ONLINE_RECEIVE_SPEC.md` §9).

The Local `OnlineError` taxonomy absorbs both: map OAuth `invalid_grant` /
`invalid_client` → `unauthenticated`; `invalid_request` / `invalid_scope` →
`validation_failed`; transport → `network`.

---

## 11. Configuration

**Online**

| Variable | Default | Purpose |
|---|---|---|
| `OAUTH_ACCESS_TTL` | `1h` | access-token lifetime |
| `OAUTH_REFRESH_TTL` | `2160h` | refresh-token lifetime (rolling) |
| `OAUTH_CLIENT_ID` | `yourql-desktop` | the registered public client |
| `OAUTH_REDIRECT_HOSTS` | `127.0.0.1,[::1]` | allowed loopback hosts |

**Local**

| Setting | Default | Purpose |
|---|---|---|
| `yourql_web_url` | hosted | base URL (already exists) |
| `YOURQL_ONLINE_BASE_URL` | — | dev override (already exists, forced) |
| `online_keychain_enabled` | on | keychain vs `app_settings` (already exists) |

---

## 12. Coexistence with token-paste

- The **same `api_tokens` table** backs both paths, so a token from either flow
  is revocable in the web Account UI and behaves identically on `/api/v1/*`.
- The Account tab presents **Sign in** (primary) and **or paste a token**
  (secondary/advanced, for self-host, CI, headless, and the pre-OAuth case).
- No existing token is invalidated by shipping this.

---

## 13. Testing checklist

**Online**
- [ ] `authorize` rejects: bad `client_id`, non-allow-listed `redirect_uri`,
      `response_type≠code`, `code_challenge_method=plain`, unknown scope.
- [ ] guest → `/login` → returns to `/oauth/authorize` (intended URL).
- [ ] consent `deny` → `error=access_denied` with `state` echoed.
- [ ] token grant: happy path; wrong `code_verifier`; reused code; expired code;
      `redirect_uri` mismatch; `client_id` mismatch.
- [ ] refresh grant: happy path rotates; old refresh reuse ⇒ `invalid_grant`;
      revoked/expired refresh rejected.
- [ ] revoke is idempotent and always `200`; revoked access token fails `/me`.
- [ ] the issued access token authenticates `/api/v1/me` and `/api/v1/vizpages`.
- [ ] redirect validator: `127.0.0.1`/`[::1]` any port pass; `localhost`,
      `evil.com`, `https://127.0.0.1` rejected.

**Local**
- [ ] PKCE challenge matches the §13 vector.
- [ ] `state` mismatch aborts without exchanging.
- [ ] refresh on `401` is single-flight; failed refresh clears state.
- [ ] tokens never appear in `diagnostic_log`; never exported/bundled.
- [ ] Cancel closes the loopback listener.

**Shared vectors**

```
PKCE (RFC 7636 App. B)
  verifier  = dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk
  challenge = E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM   # S256, base64url

Access token (unchanged, reuse api_tokens)
  shape   = yql_<12 base32>_<secret>
  storage = sha256(secret) in token_hash
```

---

## 14. Agreement amendment (R2)

1. **R2** gains a *v2* clause: interactive sign-in is the eventual primary;
   token-paste remains supported as a fallback.
2. **Auth plan §4** — "do not build PKCE / a loopback server" becomes **"not in
   v1; shape agreed in `YOURQL_ONLINE_LOCAL_LOGIN.md`."**
3. **Token table** — `refresh_token` + `expires_at` become **live** (not merely
   reserved) once implemented.
4. **No wire change** to `/api/v1/*`: the OAuth **access token is a `yql_...`**
   token.

---

## 15. Open items

- **O1** — Access-token TTL: 1 h proposed; confirm against desktop publish
  duration (a long upload near expiry should refresh first).
- **O2** — Refresh reuse policy: revoke the whole chain, or just reject? (Proposed:
  reject + revoke the chain.)
- **O3** — Consent: minimal first-party is agreed; confirm no scope-selection UI
  is wanted.
- **O4** — Device flow: document later; not built now.
- **O5** — Self-hosted Online: does it need to register a different `client_id`,
  or is `yourql-desktop` universal? (Proposed: universal; redirect allow-list is
  per-instance.)

# Interactive sign-in for YourQL Local — a suggestion

**Status:** Suggestion (advisory). **Not a v1 requirement and not a blocker — no
action requested right now.**
**Author:** YourQL Local team (`/Users/bflbarlow/Wails/YourQL`).
**Audience:** YourQL Online team (`/Users/bflbarlow/Laravel/YourQL`).
**Contract of record:** `documentation/YOURQL_ONLINE_LOCAL_AGREEMENT.md`.
**Companions:** `documentation/ONLINE_INTEGRATION.md` (Local auth plan),
`documentation/YOURQL_ONLINE_RECEIVE_SPEC.md` (receive spec).
**Online-owned implementation contract:** `documentation/YOURQL_ONLINE_LOCAL_LOGIN.md`
(endpoints, data model, both sides' steps, PKCE test vector).
**Online review:** `documentation/YOURQL_LOCAL_INTERACTIVE_SIGNIN_REVIEW.md`.

> **Read me first:** In `YOURQL_LOCAL_SUGGESTIONS.md` Part 2.2 you asked us to
> **demote PKCE/device flow to "future, optional"** and make the pasted
> `yql_...` token the v1 sign-in story. **We did.** This document is *that
> future*, sketched out now so the seams are in the right place when you have
> bandwidth. It changes nothing about v1.

---

## 1. TL;DR

- **Today (v1, shipped):** the user creates a `yql_...` token on the web, pastes
  it into Settings ▸ Account, and we verify it against `GET /api/v1/me`. This
  works and we intend to **keep it as a fallback** (self-host, CI, headless).
- **This proposal:** a real **"Sign in"** button using **Authorization Code +
  PKCE** with a **loopback redirect** — the standard, browser-based flow for
  native/desktop apps. The browser owns the password form; the app never sees a
  password.
- **Local side is small (~3–4 days)** because the `tokenStore` seam, the
  `OnlineClient`, the error taxonomy, and the Account UI already exist. Sign-in
  only changes *how the token is acquired*, not how it is used.
- **Online side is the real work, and it is hand-rolled Go** (~6–10 days
  including a consent screen and client registry). Online is Go on
  `go.laravel.com`, not PHP Laravel — no Passport/Sanctum/Blade, so there is no
  off-the-shelf PKCE provider to configure.
- **Big simplification:** the OAuth **access token is just a `yql_...` token**
  (an `api_tokens` row minted at code→token exchange), so `/api/v1/*`,
  `/api/v1/me`, scopes, and revocation are **unchanged**.
- **Device flow** is the fallback for machines without a browser.
- Adopting this requires a **small agreement amendment** (your receive spec R2
  and the auth plan §4 currently say *"do not build PKCE, a loopback server…"*).

---

## 2. The problem with token-paste (and why it's still fine for v1)

Token-paste is a perfectly good v1: simple, auditable, works offline, easy to
revoke. Its friction is purely UX:

1. The user has to **leave the app**, find the Account page, create a token,
   copy it, come back, paste it.
2. It's a **long-lived secret on the clipboard** (clipboard history, password
   managers, shoulder-surfing).
3. There's **no refresh** — a 401 means "paste a new one," not "silently renew."
4. It doesn't feel like "logging in," which is what a mainstream user expects.

None of these are reasons to block v1. They're reasons to keep a login-shaped
upgrade on the roadmap.

---

## 3. Proposed mechanism: Authorization Code + PKCE (loopback)

This is the RFC 8252 (OAuth for Native Apps) recommended pattern for desktop
apps. It needs no client secret (a desktop app can't keep one), and it keeps the
password entirely in the browser.

```
YourQL Local                        System browser              YourQL Online
     │  click "Sign in"                   │                          │
     │  start loopback 127.0.0.1:<port>   │                          │
     │  open ────────────────────────────►│                          │
     │  (state, code_challenge=S256)      │  GET /oauth/authorize ──►│
     │                                    │  login + consent ────────│
     │                                    │◄─ redirect 127.0.0.1/callback?code&state
     │◄─ GET /callback?code&state ────────│                          │
     │  verify state (reject if mismatch) │                          │
     │  POST /oauth/token (code+verifier) ──────────────────────────►│
     │◄─ {access_token, refresh_token, expires_in} ──────────────────│
     │  store in keychain; signed in      │                          │
```

Key properties:

- **Loopback** = the app opens a one-shot HTTP listener on
  `http://127.0.0.1:<ephemeral port>/callback`, opens the system browser, and
  waits for the redirect. No custom URL scheme, no second app instance.
- **PKCE (S256)** = the app sends `code_challenge = SHA256(code_verifier)`, then
  redeems the code with the raw verifier. This is what lets a public client skip
  a client secret.
- **`state`** = CSRF protection; the app rejects any callback whose `state`
  doesn't match.
- **No password in the app, ever** — already a hard rule on both sides.

### 3.1 Why not the alternatives

| Option | Verdict |
|---|---|
| **Deep link (`yourql://callback`)** | Works, but **expensive on Wails**: no first-class custom-scheme API — needs `CFBundleURLTypes` in `Info.plist`, a darwin `openURLs:` hook, and single-instance handling (not currently wired). Loopback avoids all of it. |
| **Embedded webview login** | **Rejected.** Rejected on principle (the app must never be able to read the password) and it breaks SSO/2FA flows. |
| **Device Authorization Grant** | **Good fallback**, not the default. Needed only for headless/remote machines. Adds polling and a code-entry screen. |

---

## 4. What YourQL Online would need to add

This is the deciding factor. The app can't log anyone in until Online is an OAuth
provider.

### 4.1 Endpoints

| Endpoint | Purpose | Notes |
|---|---|---|
| `GET /oauth/authorize` | Consent + code issue | Public client; `response_type=code`; `code_challenge` + `code_challenge_method=S256` **required**. Redirects to the validated `redirect_uri`. |
| `POST /oauth/token` | Code→token, and refresh | Grants: `authorization_code` (+ `code_verifier`) and `refresh_token`. Returns `access_token`, `refresh_token`, `expires_in`, `scope`. |
| `POST /oauth/revoke` | Revoke a token | Lets "Sign out" kill the refresh token server-side. |
| `GET /api/v1/me` | *(exists)* profile | Already used by v1 verify; unchanged. |

### 4.2 Configuration Online would own

- **A registered public client** (no secret), e.g. `yourql-desktop`.
- **A redirect-URI allow-list** that permits loopback only: host exactly
  `127.0.0.1` or `[::1]` (never `localhost` resolving elsewhere, never a public
  host), with **only the port wildcarded** (RFC 8252 §7.3). No open redirector.
- **A consent screen** (a Go `html/template`; minimal for a first-party client,
  but it **must show the requested scopes**).
- **Scopes** — the three we already agreed: `vizpages:publish`,
  `vizpages:read`, `account:read`.
- **Refresh-token rotation** and a sensible access-token TTL (e.g. 1 hour access,
  long/rolling refresh).

### 4.3 Online is Go — hand-rolled, and that's the good news

YourQL Online is **Go** (`module app`, `go.laravel.com`; server-rendered
`html/template`, not Blade). There is **no Passport, Sanctum, or Blade** — so
§4.1–4.2 are a hand-rolled Go effort, not configuration.

The saving grace: Online already authenticates its API with `yql_<id>_<secret>`
bearer tokens (`apitokens.Load` + `auth.Via(apitokens.User)` + `RequireScope`).
**The OAuth access token should simply *be* a `yql_...` token**, minted as an
`api_tokens` row at code→token exchange. Then `/api/v1/*`, `/api/v1/me`, the
scope registry, and revocation are **unchanged**, and "sign out" is a token
delete. Keep the three scopes: `vizpages:publish`, `vizpages:read`,
`account:read`.

---

## 5. What YourQL Local would add (so you can see the whole shape)

Small and additive — no change to publishing, bundles, or the keychain:

- **`online_login.go`** — loopback listener, PKCE verifier/challenge, `state`,
  code exchange, token storage.
- **Token lifecycle** — store the **refresh token** + expiry in the existing
  `TokenStore` under the reserved seams `yourql_web_refresh_token` and
  `yourql_web_token_expiry` (both already named in `ONLINE_INTEGRATION.md` §3.1
  as "unused in v1"). Add single-flight refresh + retry-once-on-401.
- **Bindings/UI** — a **Sign in** button beside the paste field, a "waiting for
  your browser…" state, and cancel/error handling. `OpenOnlineTokenPage`
  (`runtime.BrowserOpenURL`) is already the browser-open primitive.
- **Keep token-paste** as a secondary path.

`SignOutOnline` would additionally call `POST /oauth/revoke` and clear the
refresh token.

---

## 6. Impact on the agreement (the one real coordination cost)

The receive spec and auth plan are explicit that v1 is token-paste:

- Receive spec **R2** = user-issued `yql_...` token.
- Auth plan **§4**: *"Do not build PKCE, a loopback server…"* in v1.

Adopting interactive sign-in therefore needs a **short amendment** — the same
mechanism we used for `PROPOSED_AMENDMENT_AGREEMENT_2.5.md`:

1. R2 gains a **v2 (or "future")** clause: *interactive sign-in is the eventual
   primary; token-paste remains supported as a fallback.*
2. Auth plan §4's "do not build" becomes "**not in v1; shape agreed in
   `INTERACTIVE_SIGNIN_SUGGESTION.md`**."
3. New OAuth tables (`oauth_clients`, `oauth_auth_codes`,
   `oauth_refresh_tokens`) are added, and the **access token reuses the existing
   `api_tokens` guard** — so the `/api/v1/*` wire contract is untouched. The
   Local seams `yourql_web_refresh_token` / `yourql_web_token_expiry` become
   **live** once implemented.

No wire-format or publish changes; this is purely an auth-surface addition.

---

## 7. Rough effort

| Piece | Owner | Estimate |
|---|---|---|
| Loopback + PKCE + state + code exchange | Local | ~1–2 days |
| Refresh + expiry + 401 retry | Local | ~0.5–1 day |
| Sign-in UI (button, waiting state, errors, keep paste) | Local | ~0.5–1 day |
| OAuth provider (authorize/token/revoke + PKCE, hand-rolled Go) | Online | ~6–10 days |
| Consent screen + client registry + redirect allow-list | Online | (included above) |
| **Total** | | **Local ~3–4 days; Online ~6–10 days** |

---

## 8. Security requirements (non-negotiable)

- **PKCE S256 required**; reject `plain`.
- **`state` verified**; loopback listener bound to `127.0.0.1` only, one-shot,
  short timeout, closed after the first valid callback.
- **Loopback `Host` must be `127.0.0.1`/`[::1]`** — reject any callback whose
  `Host` header is not loopback.
- **Authorization codes**: single-use, short TTL (≤ 60 s), and **bound to the
  `client_id` and `redirect_uri`** they were issued for.
- **No client secret** in the desktop app.
- **Never log** tokens, codes, or the `Authorization` header (our redaction rule
  applies).
- **Keychain-first storage** (already implemented; the macOS opt-out stays).
- **`401` ⇒ refresh once; a failed refresh ⇒ clear + prompt to sign in again.**

---

## 9. Answers (from the Online team's review)

Resolved in `YOURQL_LOCAL_INTERACTIVE_SIGNIN_REVIEW.md`:

1. **Interactive sign-in at all?** *Eventually yes, but not now.* Token-paste is
   fine for v1 and for headless/CI/self-host forever. Keep the seams.
2. **Passport or hand-rolled?** *Neither — Passport does not exist for Go.*
   Hand-rolled in Go, with the OAuth access token being a `yql_...` token.
3. **TTL / refresh.** *Short access + rolling refresh* (e.g. 1 h access, rolling
   refresh) — **distinct from** the 90-day user-issued API token (R9).
4. **Consent screen.** *Minimal first-party, but scopes must be shown.*
5. **Redirect allow-list.** *Yes — wildcard loopback only*, validated as a
   loopback host (§4.2).
6. **Device flow.** *Document as a fallback; do not build now.*

---

## 10. Recommendation

**Do nothing now.** v1 token-paste stands and is shipped. When you have
bandwidth, the cheapest credible path to "Sign in" is:

> **Hand-rolled Authorization Code + PKCE (loopback) in Go, where the OAuth
> access token is the existing `yql_...` bearer token; minimal consent;
> loopback-only redirects; rotating refresh; token-paste retained.**

The full contract shape — endpoints, the Online data model, both sides'
implementation steps, and the shared PKCE test vector — lives in the
Online-owned `YOURQL_ONLINE_LOCAL_LOGIN.md`. This document remains the
Local-owned advisory suggestion; the door stays open.

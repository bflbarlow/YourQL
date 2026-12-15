# Getting Started

*The first-run landing page — a warm welcome plus the animated walkthrough,
shown once, on the very first launch.*

---

## What it is

When someone opens YourQL for the first time, we don't drop them into an empty
discussion. We show a full-screen **Getting Started** page: a short welcome and
the animated "how it works" walkthrough (download → connect a model → connect a
data source → ask a question → read the schema → run the SQL → get the answer).

It explains the shape of the app before asking the user to use it.

---

## When it appears

| Situation | Shown? |
|---|---|
| The very first time the app is opened | **Yes** |
| Any later launch | No |
| Any launch, when `YOURQL_SHOW_GETTING_STARTED` is set | **Yes, every time** |

The page is dismissed with **Get started** (or `Esc`).

### How "first launch" is remembered

On dismiss, the frontend writes the app setting:

| key | value |
|---|---|
| `getting_started_seen` | `"true"` |

On startup the frontend reads that key. If it is missing or not `"true"`, the
page is shown. The flag lives in the local database, so it survives app
updates and reinstalls of the binary.

### How the testing override works

`YOURQL_SHOW_GETTING_STARTED` (loaded from `.env` at startup) forces the page to
open on **every** launch. It is a developer/testing aid — use it while iterating
on the page, so you don't have to reset the first-run flag each time.

| Value | Meaning |
|---|---|
| unset / empty / anything else | Normal: first launch only |
| `1`, `true`, `yes`, `on`, `always` *(case-insensitive)* | Force open on every launch |

It is currently **enabled** in `.env` for testing. Set it back to empty (or
delete the line) to restore normal behavior.

---

## Testing

**Iterate on the page** (it opens every launch):

```sh
# .env already has: YOURQL_SHOW_GETTING_STARTED=1
wails dev        # or: wails build
```

**Re-test the true first-run path** (clear the flag, remove the override, launch):

```sh
sqlite3 ~/.yourql/yourql.db "DELETE FROM app_settings WHERE key='getting_started_seen';"
# and remove/empty YOURQL_SHOW_GETTING_STARTED in .env
```

The same override is honored in `~/.yourql/.env` too (useful for a
double-clicked `.app`, which starts with `cwd=/` and can't see the repo `.env`).

---

## The walkthrough animation

The animation is the **marketing site's self-contained player**, reused through
a small opt-in config (so the site and the app share one source file):

- Source of truth: `~/websites/yourquerylanguage/walkthrough.js` (+ the animation
  styles at the end of `~/websites/yourquerylanguage/styles.css`).
- Bundled into the app under `frontend/public/getting-started/`:

  | file | role |
  |---|---|
  | `walkthrough.js` | markup + timeline (self-contained) |
  | `styles.css` | design tokens + chapter animations |
  | `index.html` | tiny wrapper: theme detection + a `[data-walkthrough]` mount |

- The component embeds `index.html` in an **iframe**, so the marketing site's
  styles can never leak into the app's UI (and vice-versa).

**Theme.** The walkthrough follows the app's *current* light/dark theme, not the
OS preference. The parent reads the app's resolved theme (the `data-theme`
attribute owned by `lib/theme.js`), bakes it into the iframe URL as
`?theme=light|dark` (so there's no flash on load), and keeps it in sync live via
`onThemeChange` — switching the app's theme while the page is open updates the
walkthrough too.

**To update the animation:** re-copy the two source files into
`frontend/public/getting-started/`:

```sh
cp ~/websites/yourquerylanguage/walkthrough.js  frontend/public/getting-started/
cp ~/websites/yourquerylanguage/styles.css      frontend/public/getting-started/
```

### The app variant

The player is configurable from its mount element, so the marketing site and the
app share **one source file** but render differently:

```html
<!-- App  (frontend/public/getting-started/index.html) -->
<div data-walkthrough data-skip-chapters="1" data-welcome="Welcome" data-fade-in-first></div>

<!-- Marketing site — unchanged defaults -->
<div data-walkthrough></div>
```

| attribute | effect |
|---|---|
| `data-skip-chapters` | Comma-separated chapter numbers to drop. The app drops `1` ("Download and Install") — the user already installed the app to reach this screen. The remaining chapters **renumber themselves** (now Chapter 1–5). |
| `data-welcome` | A big centered word shown over the stage for **3s**, then faded away to begin the walkthrough. |
| `data-fade-in-first` | Ease the opening chapter in — a ~1.2s fade plus a ~0.5s hold — instead of snapping it on the moment the welcome clears. |

With no attributes present the player behaves exactly as before, so the marketing
site is unaffected.

---

## Where it lives in the code

| File | What it does |
|---|---|
| `app.go` | `ShouldShowGettingStarted()` — reads `YOURQL_SHOW_GETTING_STARTED` |
| `frontend/wailsjs/go/main/App.{js,d.ts}` | the binding for that method |
| `frontend/src/components/GettingStarted.svelte` | the full-screen landing page (header, iframe, CTA) |
| `frontend/src/App.svelte` | first-run gating: reads `getting_started_seen`, renders the page, writes the flag on dismiss |
| `frontend/public/getting-started/` | the bundled walkthrough (`index.html`, `walkthrough.js`, `styles.css`) |
| `.env` / `.env.example` | the `YOURQL_SHOW_GETTING_STARTED` testing flag |

> **Note on bindings:** `frontend/wailsjs/...` is normally generated by the Wails
> CLI (`wails generate module`). It was hand-added here because the CLI isn't
> installed in this environment; regenerating it later will produce the same
> `ShouldShowGettingStarted(): Promise<boolean>` entry.

---

## Design notes

- **Plain, warm, one idea.** The page says what YourQL is in a sentence, then
  shows — it doesn't lecture. (Matches the voice in `private/PERSONALITY.md`.)
- **Full-screen, self-contained.** The overlay sits above the app shell
  (`z-index: 1000`) and uses the app's own design tokens for its chrome, so it
  reads as part of the app, not a website bolted on.
- **Never a dead end.** Skip / Esc / Get started all dismiss it, and if the
  first-run check ever fails, the page stays hidden rather than trapping the
  user.

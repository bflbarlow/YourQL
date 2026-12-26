# Changelog

All notable changes to YourQL, newest first. The format is loosely based on
[Keep a Changelog](https://keepachangelog.com/), and versions follow
[Semantic Versioning](https://semver.org/).

Per-version release notes live in [`release-notes/`](release-notes/). The
shipped version is the git tag baked into the binary at build time
(`-ldflags "-X main.appVersion=$(git describe --tags --abbrev=0)"`); see
[`documentation/operations/RELEASE_DEPLOYMENT.md`](documentation/operations/RELEASE_DEPLOYMENT.md).

---

## [Unreleased]

_No unreleased changes yet._

---

## [0.5.0] — 2026-12-25

The **Alpha release** — friendlier lists and filters, tidier Settings, and a
batch of fixes to the updater, dashboards, and long-running conversations.

### Added
- **Tag filter on Discussions.** The Discussions filter row gains an "All
  tags" dropdown (populated from the tags actually in use), matching the
  Dashboards page. It narrows the list, shows as a removable pill, and is
  cleared by `Clear all`; pinned discussions stay visible regardless.
- **Dashboard list filters.** The Dashboards page now has the same "All data
  sources" and "All models" dropdowns as Discussions (alongside the existing
  "All tags"). Selections narrow the list and appear as removable pills in the
  active-filters row; `Clear all` resets them. Pinned dashboards stay visible
  even when they don't match a data-source/model filter, matching Discussions.

### Changed
- **Branding: "Alpha release".** The Getting Started banner badge no longer
  says "Alpha pre-release" — it now reads "Alpha release". (The updater's
  GitHub `prerelease` channel logic is a separate, functional concept and is
  unchanged.)
- **Data source list actions trimmed.** The per-row **Schema** button was
  removed; the row now offers Set as Default, Edit, Test, Archive/Unarchive,
  and Delete. (Schema is still viewable from the detail view's Load Schema.)
- **Discussion list filter row is taller and even.** "All data sources", "All
  models" and the search field are now the same height. The real culprit was
  that WKWebView draws a *native* `<select>` and ignores vertical padding
  (`select` measured 18px vs the search field's 37px). The dropdowns now set
  `appearance: none` with the same padding and text size as the search input,
  plus a drawn chevron in place of the system arrow. (`src/lists.css`, used by
  the Dashboards list, is kept in sync.)
- **New Dashboard pickers match New Discussion.** The dialog's Data source and
  LLM provider selects now use the same label style (14px, medium weight,
  secondary colour, 8px below) and field style (10×12px padding, 6px radius,
  `--bg-input` surface, 14px text, accent focus border) as the New Discussion
  modal's drop-downs.
- **New Dashboard dialog decluttered.** The read-only "Connections" pills are
  gone — they duplicated the Data Source dropdown and took a row of space. The
  dialog now goes straight from the two pickers to the prompt box.
- **Data source detail sections reordered.** A data source's detail view now
  reads Connection Info → Exploration Settings → Custom System Prompt → Business
  Rules, so the exploration controls sit right below the connection fields
  instead of after the prompts.
- **Settings checkboxes and dropdowns are styled.** General and Defaults (and
  the other Settings tabs) now use an accent-filled checkbox with a drawn
  checkmark and a custom chevron on `<select>`s instead of the native OS
  widgets. Both follow the active light/dark theme and palette, keep a visible
  keyboard focus ring, and preserve the full label as the click target. Rows
  have roomier vertical padding (checkbox rows are taller and dropdowns/fields
  are a comfortable height, aligned with each other).
- **`wails dev` no longer pops the Web Inspector on every launch.** Wails compiles
  the dev loop with both `dev` and `devtools`, so the diagnostic auto-open was
  firing each run. Auto-open now requires `devtools` *without* `dev` (an explicit
  `WITH_DEVTOOLS=1` diagnostic build). The dev loop still has the inspector —
  open it on demand via right-click → Inspect Element (dev builds keep the
  default context menu).
- **Mac App Store builds no longer offer the in-app updater.** The store build
  now compiles with a `mas` tag and hides the update controls in About (it shows
  that the App Store delivers updates). The `CheckForUpdate` / `DownloadUpdate` /
  `PerformUpgradeRestart` bindings refuse to run in a store build, so a MAS
  install can never download and install the Developer ID DMG — which the Mac
  App Store prohibits and which would strip the sandbox and store receipt. The
  Developer ID/DMG, Windows, and Linux builds keep the GitHub Releases updater.
- **Roomier Model Configurations / Data Sources cards.** The provider and
  data-source list cards stacked their identity + details and a wrapping row of
  management buttons on one line, which crowded the buttons against the name as
  they accumulated. Each card is now a two-row block: identity and details get
  the full width, and the actions (Set as Default / Edit / Test / Schema /
  Archive / Delete) sit on their own right-aligned row that wraps cleanly on
  narrow windows.

### Fixed
- **Check for Updates no longer 404s.** The updater queried GitHub's
  `/releases/latest`, which only returns the latest *stable* release and returns
  HTTP 404 when a repository has only pre-releases — exactly this project's
  state. It now lists `/releases` and selects the newest applicable release
  itself (drafts ignored; a pre-release is offered only to a build that is
  itself a pre-release, with the newest release overall as a fallback).
- **The "Script error." on dashboards.** Wails injects a document-end user script
  (`window.wails.flags.disableDefaultContextMenu = true;`) into every frame. In a
  dashboard iframe `window.wails` does not exist, so that script threw a TypeError
  which WebKit reported as the opaque "Script error." (even for a same-origin,
  unsandboxed frame). The frame bridge now defines the minimal non-capable
  `window.wails = { flags: {} }` the script assigns into; the throw — and the
  masked error — is gone. The diagnostic instrumentation that tracked this down
  (script-start/error beacons, try/catch script-body wraps, async/native-call
  wrappers, and the devtools standalone probe) has been removed now that the
  cause is fixed; the `window.wails` stub is the only part that ships.

### Added
- **Duplicate a dashboard.** A **Duplicate** action now sits in the dashboard
  settings dialog (just like Duplicate for a discussion). It takes a full copy —
  name, description, artifacts, data source, model, tags, parameters, and the last
  successful run so the copy renders immediately — and opens it. The original is
  left exactly as it was, so you can keep a known-good dashboard while taking the
  copy in a new direction.
- **Archive data sources and model configurations.** Settings → Data Sources and
  Settings → Model Configurations each have a **Show archived** toggle. Archive
  hides an entry from the lists and from the pickers used to start new
  discussions, without deleting it — archived entries keep working for existing
  discussions and dashboards, and can be restored with **Unarchive**. The current
  default cannot be archived (set another as default first).

### Fixed
- **Dashboards no longer crash on mount in the Mac App Store build.** The
  dashboard pane relied on Svelte block machinery (`{#if}`/`{#key}`) and then
  `mount()`, whose compiled code locates an "anchor" node and inserts DOM with
  `anchor.before(...)` — guarded only against `null`. In the sandboxed WKWebView
  the anchor arrived `undefined`, throwing `TypeError: undefined is not an
  object (evaluating 'e.before(t)')` and surfacing only as an opaque "Script
  error.". The pane is now Svelte-internals-free: one static container is filled
  with plain DOM, and the sandboxed frame is built by `vizpageFrame.js` with
  `document.createElement`/`appendChild`, so no anchor ever passes through the
  dashboard render path.
- **Tool results no longer break continuations on stricter providers.** A tool
  that returns no text (for example `render_chart`) used to leave its replayed
  result message without a `content` field, which some OpenAI-compatible
  providers reject with `text content parts must carry a string "text"` (a 400
  that aborted the turn). Tool messages now always carry a non-empty string
  content — `(no output)` when there is nothing else to say.
- **Reasoning models no longer answer with their own thinking.** When a
  reasoning model (GLM, DeepSeek, …) spends its entire output budget on hidden
  reasoning and returns no answer, the discussion loop now retries the round
  once with reasoning disabled, then explains the cause (lower Reasoning effort,
  raise Max Tokens, or pick another model) instead of surfacing a truncated
  chunk of internal reasoning as the reply.
- **The system prompt no longer drops its own instructions.** When the
  column-level schema is too large to fit the prompt budget, YourQL now
  replaces it with the `list_tables`/`describe_table` tools rather than
  truncating the prompt from the tail — which used to cut off the instructions,
  exploration safety rules, and chart guidance that follow the schema.

---

## [0.4.8] — 2026-12-15

The **Dashboards** release.

### Added
- **Dashboards** — build an interactive, shareable dashboard from a discussion
  by describing it in plain English. Charts, tables, and written commentary
  backed by live queries, rendered in a sandboxed, network-free frame.
- **Dashboard exports** — HTML, PNG, CSV, Markdown, and a portable bundle
  (page + SQL + manifest), all via native "Save As…" dialogs.
- **Multiple data sources per dashboard** — one dashboard can draw from more
  than one connection; each query is stored in its own file.
- **Saved dashboard prompt** — the plain-English brief behind a dashboard is
  stored with it and shown on the dashboard page.
- **Reasoning Effort setting** (Settings → Models) for reasoning models
  (GLM, DeepSeek, o-series, …). Defaults to **Auto**.
- **Getting Started** — a first-run welcome page with an animated walkthrough
  of how YourQL works (shown once).
- **YourQL Online (preview)** — the Account page describes Online and shows a
  **Coming Soon** notice; sign-in is not yet available.
- **Send to Benjamin** — the Discussion export menu opens your mail client with
  the whole conversation already in the body, for sharing a chat that misbehaved
  (or worked beautifully).
- **Light / Dark / System on first launch** — the Getting Started page offers
  the theme choice up front; **Light** is the default.

### Changed
- The **Dashboards** list now shares the Discussions list styling.
- Streaming uses an **idle** watchdog instead of a fixed total timeout, so a
  slow-but-progressing model is never cut off while a stalled stream still
  fails fast.
- The dashboard builder retries once on an empty model round, then aborts
  cleanly instead of hanging.
- **Accent colours always stay readable.** The accent is split into an *ink*
  role (text, icons, borders) and a *fill* role (solid buttons behind white
  text). Fills are darkened automatically until white text clears WCAG AA in
  both themes and ink is contrast-adjusted; Settings shows the resulting
  contrast. Your chosen colour is stored unchanged — only the rendered shades
  adapt.
- **Answers read like answers.** The response (summary, or your own prose) comes
  first and the results **table is shown** beneath it; the SQL/CSV toolbar and
  the intermediate exploration steps tuck behind a single **View details**
  expander.
- **Dark mode uses the marketing site's neutral palette** (no blue cast), and
  **code and SQL blocks are readable in light mode** instead of staying dark.
- **Light is the default theme**, with a Light/Dark/System toggle on the
  first-run page.
- **Chat bubbles grow with a wide Discussion** — up to 60% of the pane on a
  large screen, instead of a fixed 800 px.
- **Settings tabs share one layout** — title, one-line description,
  right-aligned action, then the list — and **General** now sits third.
- The sidebar's selected-item highlight is square, matching the rest of the
  chrome.
- Refreshed README screenshots and project documentation for Dashboard/Online.

### Fixed
- Dashboard text containing HTML characters (`<`, `>`, `&`, quotes) now renders
  as text instead of breaking the page.
- Intermittent `SSE stream error: context deadline exceeded` on long streaming
  responses.
- A model returning no output mid-build could stall the dashboard builder.
- **Follow-up questions always get a fresh look at the data.** The one-shot rule
  that stops a model running a second query *within a single answer* leaked into
  the next message, so the model could refuse a new question ("my database
  session closed"). It is now scoped to the current answer: every new message
  starts with a full exploration budget.
- **Getting Started fixes** — the walkthrough's app icon was missing, the
  opening line sat on a stark white block instead of the animation's backdrop,
  and its dark palette was out of date.
- Printing or exporting a conversation no longer clips wide result tables.
- AppImage build: Go toolchain bumped to 1.25.7 (internal).

---

## [0.4.7] — 2026-08-26

A front-end-focused release: a unified design system across both UI modes, a
rebuilt settings experience, and interface fixes.

### Added
- **Live conversation settings** — gear-menu changes apply instantly to the
  open discussion; no close/reopen.
- **Defaults-aware Minimalist mode** — honors saved Discussion Defaults.
- **In-app confirmation dialogs** for all destructive actions (keyboard
  support; no more native `confirm()` popups).

### Changed
- One shared set of UI primitives across Full and Minimalist modes; accent
  theming applied consistently everywhere.
- Accessibility pass: visible focus rings, Escape closes dialogs, focus
  restoration, ARIA live regions, WCAG AA secondary text in both themes.
- Dark-mode correctness for code blocks, charts, and inputs.
- Lucide icons replace emoji glyphs; streaming performance improved (removed a
  document-wide DOM observer).
- Settings architecture rebuilt internally (each tab is its own component).

### Fixed
- Sent messages could fail to appear in conversations with existing history.
- Discussion list could become unresponsive after view navigation.
- Blank screen on launch under certain module-load failures.
- Discussion-setting changes appeared not to stick.
- Assorted CSS-variable and focus-ring issues.

---

## [0.4.0] — 2026-08-09

### Added
- **Advanced Agent Loop Settings** — customize the prompts, tool
  descriptions, and guidance your model receives (Settings → Agent Loop).
- **Discussion Defaults** — set provider, data source, and toggles once for new
  discussions.
- **Cancel in-progress messages**; **streaming responses** with token usage;
  **PDF export** via the native print dialog; **accent-color contrast warning**.

### Changed
- Dark mode applied consistently; UI scale persists across restarts.
- About page shows the real release version and an auto-update check.
- Message context defaults to 5 (cap 15); faster, more reliable summaries via a
  compact digest; configurable exploration safety descriptions.

### Fixed
- API key / database password no longer wiped when editing other fields.
- "Thinking…" no longer appears on all conversations; discussion list refreshes
  after sending; archived conversations show an indicator; null-slice
  serialization fix.

---

## Earlier

- **0.4.0 and before:** see [`release-notes/`](release-notes/) and the Git tags
  (`v0.1.0`, `v0.2.0`, `v0.2.1`, `v0.4.0`, `v0.4.7`).

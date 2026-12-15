# Changelog

All notable changes to YourQL, newest first. The format is loosely based on
[Keep a Changelog](https://keepachangelog.com/), and versions follow
[Semantic Versioning](https://semver.org/).

Per-version release notes live in [`release-notes/`](release-notes/). The
shipped version is the git tag baked into the binary at build time
(`-ldflags "-X main.appVersion=$(git describe --tags --abbrev=0)"`); see
[`documentation/operations/RELEASE_DEPLOYMENT.md`](documentation/operations/RELEASE_DEPLOYMENT.md).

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

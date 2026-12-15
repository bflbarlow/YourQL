# Changelog

All notable changes to YourQL, newest first. The format is loosely based on
[Keep a Changelog](https://keepachangelog.com/), and versions follow
[Semantic Versioning](https://semver.org/).

Per-version release notes live in [`release-notes/`](release-notes/). The
shipped version is the git tag baked into the binary at build time
(`-ldflags "-X main.appVersion=$(git describe --tags --abbrev=0)"`); see
[`documentation/operations/RELEASE_DEPLOYMENT.md`](documentation/operations/RELEASE_DEPLOYMENT.md).

---

## [0.4.8] — 2026-12-13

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

### Changed
- The **Dashboards** list now shares the Discussions list styling.
- Streaming uses an **idle** watchdog instead of a fixed total timeout, so a
  slow-but-progressing model is never cut off while a stalled stream still
  fails fast.
- The dashboard builder retries once on an empty model round, then aborts
  cleanly instead of hanging.
- Refreshed README screenshots and project documentation for Dashboard/Online.

### Fixed
- Dashboard text containing HTML characters (`<`, `>`, `&`, quotes) now renders
  as text instead of breaking the page.
- Intermittent `SSE stream error: context deadline exceeded` on long streaming
  responses.
- A model returning no output mid-build could stall the dashboard builder.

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

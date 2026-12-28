# YourQL — Release & Deployment Guide

> **Version:** 0.5.0  
> **Last updated:** 2026-12-25

> **Note (v0.5.0):** Per `AGENT_READ_FIRST.md` §3.8, `main.go`'s default
> remains `"dev"` — never hardcode a real version there. The shipped version
> comes exclusively from the ldflags injection of the git tag.

This document is a step-by-step checklist for cutting a release. Follow every
step in order. Do not skip verification steps — a broken release is worse than
a delayed one.

---

## 1. Where the Version Lives

There is exactly one place the version number is stored in source code:

| File | Line | What |
|---|---|---|
| `main.go` | `var appVersion = "dev"` | Default for `wails dev`. Overridden at build time by ldflags. |

There is no version string in the frontend. The About page calls
`GetAppVersion()` on mount, which returns this Go variable.

**At build time**, the build scripts inject the git tag via ldflags:
```
wails build -ldflags "-X main.appVersion=$(git describe --tags --abbrev=0)"
```
This means the version in the shipped binary comes from the **git tag**, not
from `main.go`. The `main.go` default is only used during `wails dev`.

---

## 2. Pre-Release Checklist

Run through these before you touch any code or tags.

### 2.1 Fundamental Checks (from AGENT_READ_FIRST.md)

- [ ] **Answer accuracy** — Sent a real question against a real database with a
      real LLM provider and got a correct answer.
- [ ] **Read-only invariant** — No code path allows INSERT, UPDATE, DELETE,
      DROP, ALTER, or any write statement against a data source.
- [ ] **No credential leaks** — Grepped for `slog.*api_key`, `slog.*password`,
      `log.*api_key`, `log.*password`, `fmt.*api_key`, `fmt.*password`. Found
      nothing.
- [ ] **Migration safety** — Any schema changes in `models/database.go` are
      ADD COLUMN only, wrapped in `runMigration()`.
- [ ] **Dark mode** — Opened Settings and a conversation in both light and dark
      themes. Nothing is invisible or unreadable.
- [ ] **Existing data survives** — Launched the new binary against an existing
      `~/.yourql/yourql.db`. Conversations, messages, providers, data sources,
      and skills all load correctly.

### 2.2 Build & Packaging

- [ ] `go build ./...` succeeds with zero errors.
- [ ] `cd frontend && npx vite build` succeeds with zero errors.
- [ ] `wails generate module` succeeds (bindings are up to date).
- [ ] `wails build` succeeds on the development machine.
- [ ] Driver registry count verified: `len(driverRegistry) == 10`.

### 2.3 End-to-End Smoke Test

- [ ] Create a new conversation → type a question → get a correct answer.
- [ ] Send a follow-up message → model references prior context correctly.
- [ ] Click column headers in the results table → sorting works.
- [ ] Click "Show all X rows" → all rows appear.
- [ ] Generate a chart (ask "make a bar chart of...") → chart renders.
- [ ] Edit an existing LLM provider → API key is not wiped.
- [ ] Edit an existing data source → password is not wiped.
- [ ] Open an old conversation → messages load and display correctly.
- [ ] Pin, duplicate, rename, archive, and delete a conversation → all work.
- [ ] Cancel an in-progress message → conversation returns to clean state.

---

## 3. The Release (Step by Step)

### Step 1 — Choose the Version

Decide what the new version is. Follow semver:

| Bump | Example | When |
|---|---|---|
| Patch | `0.5.0` → `0.5.1` | Bug fixes, safety improvements |
| Minor | `0.5.0` → `0.6.0` | New features, new drivers, additive schema |
| Major | `0.x.x` → `1.0.0` | First stable public release |

For this document, we'll use `0.5.0` as the example. Replace with your actual
version.

### Step 2 — Record the Version

The version is **not** stored in source. Leave `main.go`'s default as `"dev"`
(per `AGENT_READ_FIRST.md` §3.8); the real version is injected from the git tag
at build time. So "updating the version" means:

1. Move the `[Unreleased]` section of `CHANGELOG.md` under a new
   `## [<version>] — <date>` heading.
2. Add `release-notes/v<version>.md`.
3. Update the version header at the top of this document and
   `documentation/operations/MSIX_PACKAGING.md`.
4. Tag the release (Step 4) — that tag is the version.

### Step 3 — Update Changelog / Release Notes

Create or update a changelog. At minimum, write the release notes you'll paste
into GitHub Releases. Keep a running `CHANGELOG.md` or write notes now — don't
try to reconstruct them from git commits later.

Template:
```markdown
## What's New in v0.5.0

### 🐛 Fixed
- ...

### ✨ Added
- ...

### 🔧 Changed
- ...
```

### Step 4 — Commit and Tag

```bash
git add main.go
# Add any other files you changed (README, this doc, changelog)
git commit -m "Release v0.5.0"
git tag v0.5.0
```

The tag **must** start with `v` (e.g., `v0.5.0`). The build scripts use
`git describe --tags --abbrev=0` which looks for the most recent `v*` tag.

### Step 5 — Push

```bash
git push origin main
git push origin v0.5.0
```

### Build order — read this before building anything

Every `wails build ... -clean` **deletes the entire `build/bin` directory**
before it builds. So the moment you run a *second* `-clean` build, the artifacts
from the first (DMG, `.app`, `.pkg`, `.exe`, AppImage) are gone — including a
DMG you already paid an Apple notarization round-trip for.

**Rule: after each platform build, immediately copy its artifact out of
`build/bin` into a staging directory** (e.g. `~/Desktop/yourql-v0.5.0/`), and
assemble checksums and uploads from the staging dir. Suggested order:

1. **macOS Developer ID** — `wails build ... darwin/universal -clean` →
   `scripts/sign-notarize-macos.sh` → copy `YourQL-0.5.0-darwin-universal.dmg`
   out. Notarization is the long pole (Apple-side, ~5–15 min); kick it off first.
2. **macOS App Store** — `scripts/build-mas.sh` → copy `YourQL-MAS.pkg` out.
3. **Windows** — `wails build ... windows/amd64 -nsis -clean` → copy
   `YourQL-amd64-installer.exe` out.
4. **Linux** — `./scripts/build-appimage.sh` (no `-clean`) → copy the AppImage
   out. (The Dockerfile must keep its
   `-tags "desktop,production,webkit2_41,minicore_disabled"` and stay on the
   `ubuntu:22.04` base — see the Step 8 gotcha.)

(You *can* drop `-clean` and let each build overwrite in place, but stale files
then linger in `build/bin` and can be uploaded by mistake — prefer the staging
directory.)

### Step 6 — Build for macOS

Run on a Mac. This produces the `.app` bundle and packages it as a `.dmg`.

```bash
# Build the universal binary.
# -tags minicore_disabled: see "Snowflake minicore" below — required on macOS.
wails build -platform darwin/universal -clean -tags minicore_disabled \
    -ldflags "-X main.appVersion=$(git describe --tags --abbrev=0)"

# Create the DMG
hdiutil create -volname "YourQL" \
    -srcfolder build/bin/YourQL.app \
    -ov -format UDZO \
    build/bin/YourQL-0.5.0-darwin-universal.dmg
```

**If you have an Apple Developer account (signing + notarization):**

Signing is scripted. One-time setup:

```bash
# 1. Install your "Developer ID Application" certificate in the login keychain.
# 2. Store notarization credentials once (app-specific password):
xcrun notarytool store-credentials yourql-notary \
    --apple-id "<apple-id>" --team-id "<TeamID>" \
    --password "<app-specific-password>"
```

Then, per release (the script signs the `.app`, notarizes + staples it, builds
the DMG, then signs, notarizes + staples the DMG):

```bash
wails build -platform darwin/universal -clean -tags minicore_disabled \
    -ldflags "-X main.appVersion=$(git describe --tags --abbrev=0)"

scripts/sign-notarize-macos.sh          # add --check to only report readiness
```

**Optional — the styled DMG.** If `create-dmg` is installed
(`brew install create-dmg`), the script builds a polished disk image: a
background with a drag-to-Applications arrow, fixed icon positions, a hidden
`.app` extension, and a volume icon. It is a **convenience only, never a build
dependency** — when `create-dmg` is absent the script falls back to a plain
`hdiutil` DMG, and the sign → notarize → staple → Gatekeeper steps are identical
either way. The background lives at `build/darwin/dmg-background.png`
(regenerate with `swift scripts/make-dmg-background.swift`).

**Snowflake minicore (`-tags minicore_disabled`) — required on macOS.**
The gosnowflake driver embeds a native library (`libsf_mini_core_*.dylib`) into
the binary via `go:embed` and, at runtime, writes it to a temp dir and
`dlopen()`s it. That runtime-extracted copy is **unsigned**, so Gatekeeper /
App Review blocks launch with:

> Apple could not verify "libsf_mini_core_darwin_arm64.dylib" is free of malware…

Building with `-tags minicore_disabled` excludes the embed entirely (the
gosnowflake provider file is guarded by `//go:build !minicore_disabled`); the
driver transparently falls back to its pure-Go path. minicore is only a
performance/telemetry extra, so functionality is unaffected. Verify the dylib is
gone before shipping: `strings build/bin/YourQL.app/Contents/MacOS/YourQL | grep -c libsf_mini_core` must be `0`.

The script signs with the hardened runtime and
`build/darwin/entitlements.plist` (WKWebView needs the JIT entitlement), and
**does not** use the deprecated `codesign --deep`. It aborts if notarization is
not `Accepted`, and finishes with an `spctl` assessment.

**Verifying:** `spctl -a -vvv build/bin/YourQL.app` should print `accepted`, and
`xcrun stapler validate` should pass for both the `.app` and the `.dmg`.
(Note: `stapler` requires full Xcode; with CLT-only, use `spctl` and check the
staple via `xcrun notarytool history`.)

**What is one-time vs. per-release:**

| Item | Scope |
|---|---|
| Developer ID Application certificate (7666LKBGG8) | One-time; valid ~5 years. Renews appear in keychain as a new identity — update `SIGN_IDENTITY` in the script if the name changes. |
| notarytool profile `yourql-notary` | One-time, until the app-specific password is revoked/rotated. |
| `build/darwin/entitlements.plist` | Only changes when app capabilities change. |
| **Notarization submission** | **Every release, and every binary change.** Notarization is per-artifact: any change to the code, the ldflags-injected version, entitlements, or frontend assets produces a new binary that Apple must re-approve. There is no way to reuse a previous staple. |

**Rule of thumb:** if `build/bin/YourQL.app/Contents/MacOS/YourQL` changed at all,
the DMG must be re-signed, re-notarized, and re-stapled — i.e., rerun
`scripts/sign-notarize-macos.sh` after every build. Notarization takes ~5–15 min
(Apple-side); the script polls until `Accepted` and aborts otherwise.

**Gotcha — version string:** the app's displayed version comes **only** from the
`-ldflags "-X main.appVersion=$(git describe --tags --abbrev=0)"` injection at
build time. A plain `wails build` ships a binary with no version. Always use the
ldflags form, and verify with `strings .../YourQL | grep <version>` before
notarizing — notarizing a mis-versioned binary burns a submission.

**If you don't have an Apple Developer account:** The unsigned (ad-hoc) DMG will
trigger Gatekeeper. On macOS 15+ the old right-click → Open bypass was removed;
users must open **System Settings → Privacy & Security → Open Anyway**, or run:

```bash
xattr -dr com.apple.quarantine /Applications/YourQL.app
```

Document whichever applies in the release notes.

### Step 6b — Mac App Store track (separate distribution)

The MAS version is a **different track** from the Developer ID DMG above. It is
NOT distributed as a DMG: Apple delivers it via App Store Connect, and Apple's
review replaces notarization/Gatekeeper entirely.

**Two tracks, side by side:**

| | Developer ID (current) | Mac App Store |
|---|---|---|
| Cert | Developer ID Application | Apple Distribution |
| Entitlements | `build/darwin/entitlements.plist` (hardened-runtime relaxations, **not sandboxed**) | `build/darwin/entitlements.store.plist` (**sandboxed** + network.client + files.user-selected) |
| Artifact | `.dmg` (notarized + stapled) | `.pkg` (uploaded via Transporter/altool) |
| Gate check | Apple notarization (~5–15 min) | App Store review (1–3 days, per release) |
| Updates | in-app `CheckForUpdate` (GitHub Releases API) | Mac App Store (in-app updater must be disabled) |
| Bundle ID | `com.wails.yourql` | same ID — one App Store Connect record serves both |

**One-time setup:**
1. App Store Connect → My Apps → **+** → New App → set bundle ID `com.wails.yourql`.
2. "Apple Distribution" certificate installed in login keychain (done — identity `E5C3041E...`).
3. **Mac App Store provisioning profile** for `com.wails.yourql`
   (developer.apple.com → Profiles → **+** → *Mac App Store*), downloaded to
   `~/Library/Developer/Xcode/UserData/Provisioning Profiles/` (or pass
   `MAS_PROFILE=<path>`). Note: on macOS profiles live under Xcode's developer
   library, not the iOS `~/Library/MobileDevice/Provisioning Profiles/` folder
   (the script checks both). Unlike the Developer ID track, the MAS submission
   build MUST embed this at `Contents/embedded.provisionprofile` — Apple
   re-signs and strips it from the installed app, so it is absent on shipping
   copies but required to upload. `scripts/build-mas.sh` embeds it automatically
   (and fails preflight without it).
4. App-specific password for uploads (same one used for notarytool works).

**Sandboxing consequences (the real work, not packaging):**
- `~/.yourql/yourql.db` resolves inside the app sandbox container
  (`~/Library/Containers/com.wails.yourql/Data/...`). Existing users do **not**
  automatically keep their database, so the app ships a **one-time import flow**
  (implemented): on the first sandboxed launch it offers to copy an existing
  `yourql.db` into the container via a native open panel
  (`pkg/services/mas_migration.go`, `NeedsDatabaseImport` /
  `PickAndImportDatabase` / `SkipDatabaseImport`). Choosing "Start fresh" writes
  a marker (`.mas_db_import_offered`) so the prompt is not shown again; the user
  can still switch databases later via Settings. The import **replaces** the
  freshly-created empty container database (startup auto-creates + migrates it
  before the prompt appears).
- **File data sources (CSV/Excel) need a picker + bookmarks.** A typed path is
  useless under the sandbox (`open …: operation not permitted`): the app may
  only read a file the user granted via NSOpenPanel, and only for the life of
  the process unless the grant is persisted. So the CSV/Excel file field has a
  **Browse…** button (`App.PickDataFile`) that opens the panel and captures an
  **app-scoped security-scoped bookmark** (entitlement
  `com.apple.security.files.bookmarks.app-scope`), stored in the
  `data_sources.file_bookmark` column via its own queries
  (`pkg/services/file_access.go`, `security_scoped_darwin.go`). The file
  drivers replay it through `WithFileReadAccess` before every open. Data
  sources imported from the Developer ID build carry unusable absolute paths —
  the user must re-pick each file once with Browse….
- User-picked database files work via `com.apple.security.files.user-selected.read-write`
  (NSOpenPanel grants access). The database import copies the file into the
  container so it survives across launches without a bookmark.
- **Home directory: use `$HOME`, not `os/user`.** The sandbox redirects
  `$HOME` (and `NSHomeDirectory()`) into the container, but `getpwuid` — which
  `os/user.Current()` uses — still reports the real, sandbox-unwritable home.
  Using `os/user` gave `unable to open database file (14)`. `models.HomeDir()`
  reads `os.UserHomeDir()` (i.e. `$HOME`) first for exactly this reason; keep
  new path code on it. (`ps eww` misleadingly shows the un-rewritten `HOME`,
  because the sandbox interposes `getenv` rather than mutating `environ`.)
- WKWebView needs `com.apple.security.network.client` (already in the store plist).
- `CheckForUpdate`/`DownloadUpdate` (app.go) must be no-ops or hidden in MAS
  builds — the store handles updates. Gate on a build flag or runtime sandbox check.

**Per-release:**
```bash
scripts/build-mas.sh           # preflight + build + sandbox-sign + .pkg
scripts/build-mas.sh --check  # readiness only
pkgutil --check-signature build/bin/YourQL-MAS.pkg   # verify installer signature
```

`build-mas.sh` also builds with `-tags minicore_disabled` (see Step 6) and stamps
a unique `CFBundleVersion` (`git rev-list --count HEAD`, override with
`BUILD_NUMBER=…`). App Store Connect rejects a build number it has already
processed, and `CFBundleShortVersionString` stays fixed between re-submissions,
so the build number must change on every upload.

**Upload:** use **Transporter** (or Xcode's *Distribute App* flow) with
`build/bin/YourQL-MAS.pkg`. `xcrun altool` is legacy/deprecated and is prone to
App Store Connect authentication problems — prefer Transporter.

### Step 7 — Build for Windows

Can be done on macOS (cross-compile) or Windows.

```bash
wails build -platform windows/amd64 -nsis -clean \
    -ldflags "-X main.appVersion=$(git describe --tags --abbrev=0)"
```

Output: `build/bin/YourQL-amd64-installer.exe`

Optional signing:
```cmd
signtool sign /fd SHA256 /f codesign.pfx /p <password> ^
    /tr http://timestamp.digicert.com ^
    build\bin\YourQL-amd64-installer.exe
```

### Step 7b — Build the MSIX package (Windows / GitHub Actions)

Wails v2 does **not** produce MSIX (there is no `-msix` flag). MSIX requires
Windows SDK tooling (`makeappx.exe`, `signtool.exe`) and a **mandatory
signature**, so it is built via GitHub Actions on a `windows-latest` runner.

The full procedure — manifest, script, workflow triggers, secrets, and the
pitfalls that must not regress — lives in
[`MSIX_PACKAGING.md`](MSIX_PACKAGING.md). Quick summary:

- `packaging/msix/AppxManifest.xml` — Desktop Bridge (`runFullTrust`) manifest
- `scripts/build-msix.ps1` — packages `YourQL.exe`, generates tile icons from
  `build/appicon.png`, stamps version/publisher, signs the output
- `.github/workflows/build-msix.yml` — builds and signs on every `v*` tag push

**Trigger it** (the tag must point at a commit on `main` that contains the
workflow, otherwise the tag push is ignored):

```bash
git checkout main
git tag -f -a v0.5.0 -m "YourQL v0.5.0"
git push origin --delete v0.5.0
git push origin v0.5.0
```

**Signing:** MSIX must be signed. Without the `MSIX_CERT_BASE64` /
`MSIX_CERT_PASSWORD` secrets and `MSIX_PUBLISHER` variable, the workflow
still succeeds but produces a **self-signed** package (sideloading/dev only).
For public distribution set those repo secrets/vars to your EV/Authenticode
certificate and matching `CN=` publisher.

Output: `scripts/YourQL-0.5.0-x64.msix` (SHA256 printed by the workflow's
"Compute SHA256" step). Add it to `checksums.txt` and upload alongside the
other artifacts.

**Note — the workflow also creates the GitHub Release.** Its final step uses
`softprops/action-gh-release`, which *creates* the release if one does not exist
(and attaches the MSIX). It defaults to a normal, non-pre-release — see Step 10
to set the pre-release flag and add the rest of the artifacts.

### Step 8 — Build for Linux

Uses Docker for a reproducible AppImage. Run from the repo root on any machine
with Docker installed.

```bash
./scripts/build-appimage.sh
```

Output: `build/bin/YourQL-v0.5.0-x86_64.AppImage` (the filename is stamped from
`git describe --tags --abbrev=0`).

The script builds a `linux/amd64` image from `Dockerfile.appimage` and extracts
the AppImage. **The Docker daemon must be running** — on macOS start Docker
Desktop first (`open -a Docker`) and wait until `docker info` succeeds, or the
build fails with "failed to connect to the docker API". The version is injected
via ldflags automatically.

> **The AppImage ships the app only — GTK3 and WebKitGTK come from the system.**
> WebKitGTK is a multi-process, version-locked system component whose helper
> executables (`WebKitNetworkProcess`, `WebKitWebProcess`, `WebKitGPUProcess`)
> are launched from a hardcoded absolute path
> (`/usr/lib/<triplet>/webkit2gtk-4.1/`) and cannot be relocated into an AppDir.
> Bundling the library without the helpers makes the app abort with **"Unable
> to spawn a new child process"** on any machine that lacks the package. So the
> build uses `appimagetool` (packages the AppDir only) rather than
> `linuxdeploy` (copies the whole library stack), and `scripts/AppDir/AppRun`
> asks the dynamic loader (`ldd`) which libraries are missing and prints a
> distro-tailored install hint. Runtime requirements:
> `libgtk-3-0` + `libwebkit2gtk-4.1-0` (Debian/Ubuntu) / `webkit2gtk-4.1`
> (Arch).

> **Gotcha — build tags are mandatory in `Dockerfile.appimage`.** Wails selects
> its real app only when one of the `dev`/`production`/`bindings` tags is set.
> A bare `go build` compiles `wails/v2/internal/app/app_default_unix.go` (the
> stub) instead — the binary builds cleanly but exits at startup with
> **"Wails applications will not build without the correct build tags."** The
> image must build with `-tags "desktop,production,webkit2_41,minicore_disabled"`
> (`production` for the real app; `webkit2_41` for `libwebkit2gtk-4.1-dev`;
> `minicore_disabled` to skip Snowflake's init-time `dlopen`). The base image
> must stay on `ubuntu:22.04` — see the glibc-floor gotcha below.
> This is already set in `Dockerfile.appimage` — keep it there.

### Step 9 — Generate Checksums

Run from the staging dir. **Watch the exact filenames** — only the DMG, AppImage,
and MSIX embed the version; the Windows installer does **not**
(`YourQL-amd64-installer.exe`), and the AppImage keeps the leading `v`:

```bash
cd ~/Desktop/yourql-v0.5.0
shasum -a 256 \
    YourQL-0.5.0-darwin-universal.dmg \
    YourQL-amd64-installer.exe \
    YourQL-v0.5.0-x86_64.AppImage \
    YourQL-0.5.0-x64.msix \
    > checksums.txt
```

The MSIX hash is also printed by the workflow's "Compute SHA256" step; download
the attached asset (`gh release download v0.5.0 --pattern '*.msix'`) so the file
is present and hashed from the same bytes you publish.

### Step 10 — Create (or update) the GitHub Release

The MSIX workflow (Step 7b) already **creates the release and attaches the MSIX**
when you push the tag, so a release for `v0.5.0` likely exists by now. Use
`gh release edit` / `gh release upload` rather than creating a duplicate in the
web UI.

**Keep the notes short** and put a downloads table near the top: the asset list
renders *below* the release body, so a long body pushes the download links far
down the page.

```bash
cd ~/Desktop/yourql-v0.5.0    # staging dir with all artifacts + checksums.txt
gh release edit v0.5.0 --title "YourQL v0.5.0" \
    --notes-file release-notes/v0.5.0.md --prerelease
gh release upload v0.5.0 \
    YourQL-0.5.0-darwin-universal.dmg \
    YourQL-amd64-installer.exe \
    YourQL-v0.5.0-x86_64.AppImage \
    checksums.txt --clobber
```

- `--prerelease` matches this project's convention (every release so far is an
  alpha pre-release); drop it only for a genuinely stable release. If you skip
  `--prerelease`, the workflow-created release stays a normal (non-pre) release.
- Large uploads occasionally time out (`HTTP 408`) — just re-run the upload;
  `--clobber` makes it safe to repeat.
- Verify: `gh release view v0.5.0 --json assets --jq '.assets[].name'` should
  list all **five** files (dmg, exe, AppImage, msix, checksums.txt).

### Step 10b — Update the Homebrew cask

The macOS DMG is also distributed through the Homebrew tap
(`bflbarlow/homebrew-tap`). Point the cask at the DMG you just released:

```bash
scripts/update-homebrew-cask.sh            # version from the latest git tag
```

It hashes `build/bin/YourQL-<ver>-darwin-universal.dmg`, rewrites `version` +
`sha256` in `Casks/yourql.rb`, and commits + pushes the tap. See
`PACKAGE_DISTRIBUTION.md` §4.5 for options (`DMG=`, `TAP_DIR=`, `PUSH=0`).

After pushing, sanity-check that Homebrew accepts the new artifact:

```bash
HOMEBREW_NO_AUTO_UPDATE=1 brew fetch --cask bflbarlow/tap/yourql   # verifies the sha256
```

> Skip this step only if you did not publish a DMG for this release.

### Step 11 — Verify the Release

Download each artifact from the GitHub Releases page and test on a clean
machine (or VM):

**macOS:**
- [ ] Download the DMG, mount it, drag `.app` to `/Applications`.
- [ ] Launch the app. Signed/notarized builds open with no prompt; otherwise use System Settings → Privacy & Security → Open Anyway (right-click → Open was removed in macOS 15).
- [ ] About page shows `Version v0.5.0`.
- [ ] Create a conversation, send a message, get a response.
- [ ] (Optional) `brew trust bflbarlow/tap && brew install --cask bflbarlow/tap/yourql` installs the same version.

**Windows:**
- [ ] Download and run the installer.
- [ ] Start Menu shortcut works.
- [ ] About page shows `Version v0.5.0`.
- [ ] Create a conversation, send a message, get a response.

**Linux:**
- [ ] Download the AppImage, `chmod +x`, run it.
- [ ] It opens the UI — it must **not** print
      `Wails applications will not build without the correct build tags.`
      (if it does, see "If Something Goes Wrong"). It needs the system
      `libgtk-3-0` + `libwebkit2gtk-4.1-0`; `AppRun` prints install
      instructions if they are missing.
- [ ] About page shows `Version v0.5.0`.
- [ ] Create a conversation, send a message, get a response.

---

## 4. If Something Goes Wrong

### Wrong version shows in the About page

The ldflags didn't take effect. Rebuild and verify:
```bash
wails build -ldflags "-X main.appVersion=v0.5.0"
```
Then check the binary:
```bash
strings build/bin/YourQL.app/Contents/MacOS/YourQL | grep "0.5.0"
```

### AppImage exits with "Wails applications will not build without the correct build tags."

The Linux binary was compiled **without a Wails build tag**, so Wails linked its
no-op stub (`wails/v2/internal/app/app_default_unix.go`, constraint
`!dev && !production && !bindings`) instead of `app_production.go`. The build
succeeds but the binary aborts at startup. It happens when
`Dockerfile.appimage` uses a bare `go build`.

Fix: build with `-tags "desktop,production,webkit2_41,minicore_disabled"`
(`production` selects the real app; `webkit2_41` matches
`libwebkit2gtk-4.1-dev`). Rebuild and re-upload the AppImage. To confirm a
binary isn't the stub:
```bash
strings build/bin/YourQL | grep -c "will not build without the correct build tags"   # expect 0
```

### AppImage fails on older distros with "version `GLIBC_2.38' not found"

The dynamic loader resolves versioned `GLIBC_*` symbols against the **target**
system's glibc, so the effective glibc floor of the release is whatever the
binary was compiled against. Building on `ubuntu:24.04` (glibc 2.39) raised
that floor to `GLIBC_2.38`, which aborts at load on Ubuntu 22.04 (2.35),
Debian 12 (2.36) and RHEL 9 (2.34).

`Dockerfile.appimage` is pinned to `ubuntu:22.04` (glibc 2.35). It still ships
`libwebkit2gtk-4.1-dev`, so the `webkit2_41` ABI is unchanged, but the maximum
required symbol drops to `GLIBC_2.34`. Confirm after a build:
```bash
# max required symbol of the main binary — expect 2.34
objdump -T squashfs-root/usr/bin/yourql | grep -o 'GLIBC_[0-9.]*' | sort -V | tail -1
```
Do **not** move the base forward (e.g. to 24.04) without re-checking this — it
silently raises the floor and breaks older-but-supported distros.

### AppImage aborts with "Unable to spawn a new child process (WebKitNetworkProcess)"

WebKitGTK launches its helper executables from a hardcoded absolute path
(`/usr/lib/<triplet>/webkit2gtk-4.1/`) and the library must match those helpers
exactly — it cannot be bundled in an AppDir. This appears when the AppImage
bundles `libwebkit2gtk-4.1.so.0` but not the helpers (i.e. the build used
`linuxdeploy` / `linuxdeploy-plugin-gtk`).

Fix: do **not** bundle WebKitGTK (or GTK3). `Dockerfile.appimage` uses
`appimagetool` and ships the app only, relying on the system packages
(`libgtk-3-0`, `libwebkit2gtk-4.1-0`), with an `AppRun` check that prints the
install command if they are missing. Confirm no WebKit lib is bundled:
```bash
./YourQL-*.AppImage --appimage-extract
find squashfs-root -name 'libwebkit2gtk*' -o -name 'libgtk-3*'   # expect no output
```

### Critical bug discovered after release

1. Edit the GitHub Release to add a warning at the top of the release notes.
2. Direct users to download the previous version.
3. Cut a patch release (`v0.5.1`) with the fix.
4. `~/.yourql/yourql.db` uses only additive migrations, so the old binary can
   still read the database — it ignores any new columns.

### Forgot to tag before building

The ldflags fall back to the `main.go` default (`"dev"`). This is wrong — the
binary will show the old version. Rebuild with the correct tag:
```bash
git tag v0.5.0
wails build -ldflags "-X main.appVersion=v0.5.0" ...
```

---

## 5. Quick Reference Card

```bash
# === CUT A RELEASE (example: v0.5.0) ===

# 1. Do NOT touch main.go (stays "dev"); move [Unreleased] to a
#    ## [0.5.0] heading, add release-notes/v0.5.0.md, bump the doc headers
# 2. Write release notes

# 3. Commit and tag (annotated tag)
git add -A
git commit -m "Release v0.5.0"
git tag -a v0.5.0 -m "YourQL v0.5.0"
git push origin main
git push origin v0.5.0

# 4. Build all platforms
# macOS (on a Mac)
wails build -platform darwin/universal -clean \
    -ldflags "-X main.appVersion=$(git describe --tags --abbrev=0)"
scripts/sign-notarize-macos.sh   # signs, notarizes + staples the .app and builds/signs/notarizes the .dmg

# Windows (cross-compile from Mac or on Windows)
wails build -platform windows/amd64 -nsis -clean \
    -ldflags "-X main.appVersion=$(git describe --tags --abbrev=0)"

# Linux (any machine with Docker)
./scripts/build-appimage.sh

# 5. Checksums (from the staging dir — mind the exact names)
cd ~/Desktop/yourql-v0.5.0
shasum -a 256 \
    YourQL-0.5.0-darwin-universal.dmg \
    YourQL-amd64-installer.exe \
    YourQL-v0.5.0-x86_64.AppImage \
    YourQL-0.5.0-x64.msix > checksums.txt
cd -

# 6. Create/update the GitHub Release and upload the five files
#    (the MSIX workflow may have created it already)
gh release edit v0.5.0 --title "YourQL v0.5.0" --notes-file release-notes/v0.5.0.md --prerelease
gh release upload v0.5.0 ~/Desktop/yourql-v0.5.0/* --clobber
# 7. Download each artifact and verify on a clean machine
```

---

## 6. CI Automation (Optional)

For teams or frequent releases, the above steps can be automated with GitHub
Actions. A workflow triggered on `v*` tags can build all three platforms,
generate checksums, and draft the release. See the `scripts/build-linux.sh`
pattern — each platform build takes ~10 minutes on GitHub's runners.

If you set up CI, the manual steps become:
1. Update version in `main.go`
2. Write release notes
3. `git commit`, `git tag`, `git push`
4. Wait for CI to finish
5. Download and verify artifacts
6. Publish the draft release
# YourQL — Package Distribution Guide

> **Version:** 0.5.0  
> **Last updated:** 2026-12-25

> **Scope (v0.5.0):** this document describes **all** planned distribution
> channels, but only **Homebrew is in scope right now**. The apt and pacman
> sections are recorded so the design decisions and pitfalls are not
> rediscovered later — they are **not yet implemented**.

This document records how YourQL is distributed through OS package managers.
It is the companion to `RELEASE_DEPLOYMENT.md` (which covers the GitHub
Release itself).

---

## 1. Purpose & Scope

YourQL is currently delivered as direct downloads attached to a GitHub Release:

| Asset | Platform |
|---|---|
| `YourQL-<ver>-darwin-universal.dmg` | macOS (Developer ID signed + notarized) |
| `YourQL-amd64-installer.exe` | Windows (NSIS) |
| `YourQL-<ver>-x64.msix` | Windows (Store/App Installer) |
| `YourQL-v<ver>-x86_64.AppImage` | Linux (uses system GTK3 + WebKitGTK) |

Package managers add *discoverability*, *dependency handling* and *updates*.
This guide covers three:

| Channel | Format | Status |
|---|---|---|
| **Homebrew** (macOS) | Cask → notarized DMG | **In scope** |
| **apt** (Debian/Ubuntu) | `.deb` | Planned |
| **pacman** (Arch) | `PKGBUILD` → AUR | Planned |
| AppImage | direct download | Existing fallback |

---

## 2. Constraints That Shape Every Channel

### 2.1 License — the decisive constraint

YourQL is licensed under the **Business Source License 1.1** (`LICENSE`):

- **Change Date:** 2029-07-27 → **Change License:** Apache-2.0
- **Additional Use Grant:** production use free of charge, *provided you do not
  offer it as a hosted or managed database/query service to third parties*.

BSL is **source-available, not OSI-open**. Consequences:

- ❌ **Ineligible for the *official* Debian/Ubuntu, Fedora or Arch archives** —
  those require a DFSG-free / OSI-approved license. Do not attempt them.
- ✅ **Allowed in third-party repos** — AUR hosts non-free packages
  (`google-chrome`, `spotify`), Homebrew casks host proprietary apps, and a
  self-hosted apt repo can carry anything.
- ⚠️ **The license must be included in every copy.** Every package and the app
  bundle must ship `LICENSE` (e.g. `/usr/share/doc/yourql/copyright`,
  `/usr/share/licenses/yourql/LICENSE`).

### 2.2 Runtime — Linux needs system WebKitGTK

The Linux build is a Wails app whose webview backend is the **system**
GTK3 + WebKitGTK (WebKitGTK cannot be bundled — see `RELEASE_DEPLOYMENT.md`).
So native packages should **declare the dependency** and let the package
manager pull it, rather than shipping the AppImage:

- Debian/Ubuntu: `Depends: libgtk-3-0, libwebkit2gtk-4.1-0`
- Arch: `depends=('gtk3' 'webkit2gtk-4.1')`

Minimum Linux targets: **Ubuntu 22.04+, Debian 12+, Fedora 39+, Arch (rolling)**.

### 2.3 macOS — already cask-ready

The macOS app is signed with a **Developer ID Application** certificate and
**notarized + stapled** by `scripts/sign-notarize-macos.sh` (notarytool profile
`yourql-notary`). That is exactly what a Homebrew Cask needs — no additional
signing work is required.

---

## 3. Versioning & Artifact Conventions

Everything derives from the **git tag**, which is `v<semver>` (e.g. `v0.5.0`).

| Tool | Version form | Notes |
|---|---|---|
| git tag | `v0.5.0` | leading `v` |
| Homebrew cask | `version "0.5.0"` | no leading `v`; URL re-adds it as `v#{version}` |
| `.deb` | `0.5.0-1` | Debian revision suffix `-1` |
| pacman | `pkgver=0.5.0` `pkgrel=1` | no leading `v` |

Release-asset **filename** quirks to remember: the DMG/`.exe`/MSIX do **not**
carry the leading `v`, but the AppImage does.

---

## 4. Homebrew (macOS) — IN SCOPE

### 4.1 Why a Cask, not a Formula

Homebrew accepts software as a **formula** or a **cask**:

- **Formula** — open-source command-line software and libraries that Homebrew
  builds from source.
- **Cask** — native macOS applications and proprietary or supported
  **binary-only** software.

YourQL is a GUI app distributed under the (non-OSS) BSL as a signed binary
`.app` → **Cask**. Casks may target macOS, Linux or both, but only supported
artifact types are available on each OS; our Linux users go through
apt/pacman (§5, §6), not Homebrew.

### 4.2 Before you start: policy & pre-flight

- Read the acceptance policy first: **Acceptable Casks** and the **Package
  Acceptance Policy** (plus **Versioned Casks** if ever packaging a non-current
  release).
- **Search open and closed pull requests** in `homebrew/cask` before starting —
  a previous rejection can point at an unresolved licensing, security,
  maintenance or distribution problem.
- `homebrew/homebrew-cask` has a **notability threshold** (roughly
  225 stars/watchers/forks, or an equivalent notable source) that an alpha will
  not clear → we **self-host a tap** for now (§4.3).
- Use the vendor's **canonical homepage** and an **immutable release source**;
  verify the download with SHA-256 since the URL is versioned.

### 4.3 The tap repository

Because the official tap's notability bar is not yet met, we self-host a **tap**:

- Repository: **`bflbarlow/homebrew-tap`** (public)
- Layout: `Casks/yourql.rb`
- Users then install with the fully-qualified name
  `brew install --cask bflbarlow/tap/yourql`.

### 4.4 The cask file (`Casks/yourql.rb`)

`brew create --cask <URL>` generates a starting template — it is **not** a
finished package; review every field and remove unused boilerplate. Use the
**Cask Cookbook** as the authoritative reference for token rules, required
stanzas, artifact selection and uninstall/zap behaviour — do **not** copy a
whole cask from a general documentation page (versions, checksums, URLs and
vendor packaging drift).

```ruby
cask "yourql" do
  version "0.5.0"
  sha256 "a92f3e07e56b5658176ee763f90eeb1aeb24116668a29d0387949ce559f8c627"

  url "https://github.com/bflbarlow/YourQL/releases/download/v#{version}/YourQL-#{version}-darwin-universal.dmg"
  name "YourQL"
  desc "Natural-language database queries"
  homepage "https://github.com/bflbarlow/YourQL"

  depends_on :macos

  app "YourQL.app"

  # Optional — only trashes user data on an explicit `brew uninstall --zap`.
  # YourQL keeps its databases under ~/.yourql.
  # zap trash: [
  #   "~/.yourql",
  #   "~/Library/Application Support/YourQL",
  # ]
end
```

Notes:

- `version` has **no** leading `v`; the URL template re-adds it (`v#{version}`).
- `sha256` is the **DMG** hash from `checksums.txt` — the URL is versioned, so
  the checksum must be pinned.
- Do **not** use the `url` stanza's `verified:` parameter — it is **deprecated**;
  Homebrew now verifies the download URL against the `homepage` by default.
- `depends_on :macos` is **required** for a macOS-only cask (the
  `Homebrew/OSDependsOn` style rule); `brew style --cask` auto-fixes it. Do
  **not** pin a minimum (e.g. `depends_on macos: :big_sur`) — a version at or
  below Homebrew's own floor is flagged as *redundant*. Our binary declares
  `minos 11.0`, below Homebrew's floor, so `:macos` is correct.
- `desc` must not start with the app name or end with a period.
- Declare **only required dependencies**, and avoid scripts or permissions
  broader than the install needs (ours needs none).
- **Do not add a `zap` stanza until you are comfortable that
  `brew uninstall --zap` deletes `~/.yourql/yourql.db`** (a user's entire
  history). Plain `brew uninstall` never touches it. (A `zap` stanza is
  mandatory only for casks that run an installer; ours does not.)

### 4.5 Publishing a new version

Run the cask bumper after the DMG is built/signed (and after the GitHub Release
exists, per `RELEASE_DEPLOYMENT.md`):

```bash
# version inferred from the latest git tag; DMG from the repo convention
scripts/update-homebrew-cask.sh

# or explicitly:
scripts/update-homebrew-cask.sh 0.6.0
DMG=path/to/YourQL-0.6.0-darwin-universal.dmg TAP_DIR=~/Wails/homebrew-tap \
  scripts/update-homebrew-cask.sh 0.6.0
```

It hashes the DMG, rewrites `version` + `sha256` in `Casks/yourql.rb`, then (by
default) commits and pushes the tap. It is idempotent (re-running is a no-op).
The manual equivalent is to edit those two lines and push.

### 4.6 User install

```bash
brew trust bflbarlow/tap                      # third-party taps must be trusted first
brew install --cask bflbarlow/tap/yourql      # resolves to yourql
```

Homebrew requires `brew trust <tap>` for non-official taps before it will load
their casks.

Upgrade with `brew upgrade --cask yourql`; remove with
`brew uninstall --cask yourql` (data in `~/.yourql` is preserved).

> Because installs are managed by Homebrew, the **in-app updater must stay out
> of the way** — see §7.

### 4.7 Validating

Use the current reference commands. For a cask:

```bash
# from a checkout of the tap (fully-qualified, since it is a custom tap)
brew trust bflbarlow/tap
HOMEBREW_NO_INSTALL_FROM_API=1 brew install --cask bflbarlow/tap/yourql
brew uninstall --cask bflbarlow/tap/yourql
brew style --fix --cask bflbarlow/tap/yourql   # DSL/style (needs no compiler)
brew audit --cask bflbarlow/tap/yourql         # correctness/style for the tap (clean)
# needs current Command Line Tools + network; reports upstream submission gates:
brew audit --new --online --cask bflbarlow/tap/yourql

# (homebrew/* contributions only) the repo's full typecheck/style/test suite:
brew lgtm --online

# macOS trust check
spctl -a -vvv /Applications/YourQL.app    # "accepted, source=Notarized Developer ID"
```

**Inspect the installed files and the user-facing output, not just the exit
status** — confirm `/Applications/YourQL.app` launches and `brew uninstall`
removes it cleanly without touching `~/.yourql`.

> **Expected `--new --online` failures for a self-hosted tap.** The online audit
> enforces Homebrew's *upstream submission* gates: the release must not be a
> GitHub pre-release, and the repo must clear the notability bar (≥75 stars /
> ≥30 forks / ≥30 watchers). A tap not destined for `homebrew/homebrew-cask`
> will report both — they are acceptance gates, not cask defects. Use
> `brew audit --cask <tap>/<name>` (no `--new`/`--online`) as the gate for a
> custom tap; it passes cleanly.

### 4.8 Submitting upstream to `homebrew/homebrew-cask`

Once YourQL clears the notability bar (§4.2), contribute the cask to the
official tap.

**Version bump of an existing cask** — one command does the fork, commit and
push:

```bash
brew bump-cask-pr yourql --version 0.6.0
```

**New cask (or manual control)** — follow the pull-request flow, creating the
branch from the latest default branch:

1. Fork `Homebrew/homebrew-cask` on GitHub.
2. Tap a local clone and add your fork as a remote:

   ```bash
   brew tap --force homebrew/cask
   cd "$(brew --repository homebrew/cask)"
   git remote add <YOUR_USERNAME> https://github.com/<YOUR_USERNAME>/homebrew-cask.git
   ```

3. Create a branch from the latest default branch:

   ```bash
   git checkout main
   brew update
   git checkout -b <YOUR_BRANCH_NAME> origin/HEAD
   ```

4. Add the cask (`brew edit yourql` or an editor), following the Cask Cookbook.
5. Test (§4.7): `HOMEBREW_NO_INSTALL_FROM_API=1 brew install --cask <CASK>`,
   `brew uninstall --cask <CASK>`, then `brew lgtm --online`.
6. Commit — **one squashed commit per cask**; message `<NAME> <VERSION>
   (new cask)` (a plain version bump uses `<NAME> <VERSION>`).
7. Push and open the PR; complete every checklist item the PR template shows:

   ```bash
   git push --set-upstream <YOUR_USERNAME> <YOUR_BRANCH_NAME>
   ```

8. Address feedback on the same branch, squash again
   (`git rebase --interactive origin/HEAD`) and `git push --force`. Keep the
   discussion in the PR. The PR may show as **“Closed” rather than “Merged”**
   (Homebrew's merge style) — you still get author credit in the merged commit.

Proprietary/BSL casks are accepted (e.g. Chrome, Spotify); the gate is
popularity, not license.

### 4.9 AI/LLM disclosure (Responsible AI Usage)

Any issue or PR we open must follow Homebrew's **Responsible AI Usage** rules:

- **You are responsible for the output** — a PR with your name on it is your
  work regardless of how much an AI wrote. Review, run and test all
  AI-generated content *before* asking maintainers to review it.
- **Every commit must have a human author** or a `Co-authored-by:` human
  co-author. Commits attributed **only** to an AI tool are rejected (an AI tool
  may be credited only *alongside* a human).
- **Disclose** in the PR/issue that AI/LLM was used and which tool/model.
- **Answer maintainer questions and pull-request review comments yourself,
  without AI.**
- Run `brew lgtm` on every change and read `git diff` to keep the change small
  and intentional.
- If you are unwilling or unable to meet these requirements, **close the PR**.
- Optional: on a 3rd-or-later PR, ask the assistant to record recurring
  Homebrew conventions in an `AGENTS.md`.

---

## 5. apt (Debian/Ubuntu) — PLANNED

> **Not implemented.** Recorded here so the design is settled before work starts.

### 5.1 What to build

A **native `.deb`** (not the AppImage), so dependencies are declared. Use
`nfpm` (a single Go tool, **dev-only** — it is not a dependency of the shipped
app) to emit `.deb` (and later `.rpm`) from one spec:

```yaml
# nfpm.yaml
name: yourql
arch: amd64
version: 0.5.0            # tag v0.5.0 → strip the leading v
license: BSL-1.1
depends:
  - libgtk-3-0
  - libwebkit2gtk-4.1-0
contents:
  - { src: build/bin/YourQL, dst: /usr/bin/yourql, file_info: { mode: 0755 } }
  - { src: scripts/AppDir/usr/share/applications/yourql.desktop, dst: /usr/share/applications/yourql.desktop }
  - { src: scripts/AppDir/usr/share/icons/hicolor/256x256/apps/yourql.png, dst: /usr/share/icons/hicolor/256x256/apps/yourql.png }
  - { src: LICENSE, dst: /usr/share/doc/yourql/copyright }
```

Build on **Ubuntu 22.04** to preserve the glibc 2.34/2.35 floor.

### 5.2 Where the repo is hosted

Official Debian/Ubuntu archives are **out of scope** (BSL, §2.1). Two workable
options:

| Option | Description | Trade-off |
|---|---|---|
| **A. GitHub Pages** | CI runs `reprepro`/`aptly` over a `gh-pages` branch; static signed repo | Free, no third party; you own GPG + bandwidth (~50 MB/deb) |
| **B. Cloudsmith / Packagecloud** | Push the `.deb`; vendor hosts a signed apt repo | Zero-ops; third-party dependency; free public tier |

### 5.3 User install

```bash
curl -fsSL https://<apt-host>/yourql.gpg | sudo gpg --dearmor -o /usr/share/keyrings/yourql.gpg
echo "deb [signed-by=/usr/share/keyrings/yourql.gpg] https://<apt-host> stable main" \
  | sudo tee /etc/apt/sources.list.d/yourql.list
sudo apt update && sudo apt install yourql
```

### 5.4 Signing & tests

- Repo metadata (`Release`/`InRelease`) **GPG-signed** with a dedicated key;
  ship the public key as above.
- Test on Ubuntu 22.04 + 24.04 and Debian 12: `sudo apt install ./yourql_*.deb`,
  launch under Xvfb, confirm `libwebkit2gtk-4.1-0` is pulled in.
- Lint with `lintian`.

---

## 6. pacman (Arch / AUR) — PLANNED

> **Not implemented.** Recorded here so the design is settled before work starts.

### 6.1 The AUR package

Publish **`yourql-bin`** — a *binary* PKGBUILD that downloads our released
Linux tarball. This avoids shipping a Go + node + Wails toolchain in
`makedepends`.

AUR allows non-free licenses; declare it. BSL permits redistribution (the
license grants the right to copy and redistribute).

```bash
# PKGBUILD (yourql-bin)
pkgname=yourql-bin
pkgver=0.5.0
pkgrel=1
pkgdesc='Natural-language database queries'
arch=('x86_64')
url='https://github.com/bflbarlow/YourQL'
license=('custom:BSL-1.1')
depends=('gtk3' 'webkit2gtk-4.1')
provides=('yourql')
conflicts=('yourql')
source=("$url/releases/download/v$pkgver/yourql-$pkgver-linux-amd64.tar.gz")
sha256sums=('...')

package() {
  install -Dm755 "$srcdir/yourql"                 "$pkgdir/usr/bin/yourql"
  install -Dm644 "$srcdir/yourql.desktop"         "$pkgdir/usr/share/applications/yourql.desktop"
  install -Dm644 "$srcdir/yourql.png"             "$pkgdir/usr/share/icons/hicolor/256x256/apps/yourql.png"
  install -Dm644 "$srcdir/LICENSE"                "$pkgdir/usr/share/licenses/yourql/LICENSE"
}
```

This requires a new release asset: **`yourql-<ver>-linux-amd64.tar.gz`**
(binary + `.desktop` + icon + `LICENSE`).

### 6.2 Publishing

```bash
git clone ssh://aur@aur.archlinux.org/yourql-bin.git
cp PKGBUILD yourql-bin/ && cd yourql-bin
makepkg --printsrcinfo > .SRCINFO     # .SRCINFO is mandatory
git add PKGBUILD .SRCINFO && git commit -m "Update to 0.5.0" && git push
```

### 6.3 Tests

In an Arch container/VM: `makepkg -si` (builds and installs), then
`namcap PKGBUILD` and `pacman -Ql yourql-bin`.

---

## 7. In-App Updater Interaction

YourQL's in-app update check reads GitHub Releases. A package-managed install
must not also self-update — the two would fight over the same bundle (and a
`/usr`-owned path may not even be writable).

**Homebrew — DONE.** `services.IsHomebrewManaged()` detects a cask install by
the presence of `<prefix>/Caskroom/yourql` (the running bundle's own path
cannot reveal this, since Homebrew copies it to `/Applications` or a custom
`--appdir`). It is exposed to the UI as `IsHomebrewManaged`; when true the About
panel still *checks* for updates but replaces the **Download & Install** button
with:

> This copy is managed by Homebrew — update it from a terminal:
> `brew upgrade --cask yourql`

App Store builds return `false` (the App Store owns updates, and the updater is
hidden entirely).

**Still to do for apt/pacman (out of current scope):** the equivalent detection
for distro packages (e.g. `/usr/bin` ownership, or a `packaged` build tag) plus
the same UI treatment. AppImage and the DMG keep the current self-update
behaviour.

---

## 8. CI Automation

A new workflow, `.github/workflows/release-packages.yml`, triggered on
`release: published` / tag push. **Only the `publish-tap` job is in scope now.**

| Job | Runner | Scope | Does |
|---|---|---|---|
| `macos` | `macos-14` | later (exists as manual script today) | sign + notarize → DMG + sha256 |
| `publish-tap` | `ubuntu-latest` | **in scope** | compute DMG sha256, rewrite cask in `bflbarlow/homebrew-tap`, commit |
| `linux-deb` | `ubuntu-22.04` | planned | build → `nfpm package` → upload `.deb`/tarball |
| `publish-apt` | `ubuntu-latest` | planned | `reprepro`/Cloudsmith push |
| `publish-aur` | `ubuntu-latest` | planned | `KSXGitHub/github-actions-deploy-aur` bump |

Secrets:

| Secret | Used by |
|---|---|
| `TAP_GITHUB_TOKEN` (PAT) | `publish-tap` |
| `MACOS_CERT_P12_BASE64`, `MACOS_CERT_PASSWORD`, `APPLE_ID`, `APPLE_TEAM_ID`, `APPLE_APP_PASSWORD` | `macos` |
| `APT_GPG_PRIVATE_KEY`, `APT_GPG_PASSPHRASE` (or `CLOUDSMITH_API_KEY`) | `publish-apt` |
| `AUR_SSH_PRIVATE_KEY` | `publish-aur` |

---

## 9. Test & Lint Matrix

| Channel | Environment | Checks |
|---|---|---|
| Homebrew | clean macOS | `brew audit --new --cask`, `brew lgtm --online`, install/uninstall, `spctl -a -vvv` shows *Notarized Developer ID* |
| apt | Ubuntu 22.04/24.04, Debian 12 | `apt install ./yourql_*.deb`, `lintian`, launch under Xvfb, deps pulled |
| pacman | Arch container/VM | `makepkg -si`, `namcap`, `pacman -Ql` |
| all | — | `/usr/bin/yourql` + `.desktop` + icon present; `LICENSE` shipped |

---

## 10. Rollout Phases

1. **Phase 1 — Homebrew (in scope).** Create `bflbarlow/homebrew-tap`, add
   `Casks/yourql.rb`, validate, document install. No external review.
2. **Phase 2 — apt.** Decide hosting (Pages vs Cloudsmith); add `nfpm.yaml`,
   the `linux-deb` job and the signed repo.
3. **Phase 3 — pacman/AUR.** Add the Linux tarball asset + `yourql-bin`.
4. **Phase 4 (later).** Once notable, PR the cask to `homebrew/homebrew-cask`
   following §4.8 (and the AI-disclosure rules in §4.9); optionally a **Fedora
   COPR** for `dnf`.
5. **Explicitly out of scope:** official Debian/Ubuntu/Arch archives (BSL).

---

## 11. Decisions & Open Questions

- [ ] **apt hosting:** self-hosted GitHub Pages (`reprepro`) vs Cloudsmith.
- [ ] **AUR style:** `yourql-bin` (binary, recommended) vs `yourql` (source).
- [ ] **Updater detection** (§7) — must land before apt/pacman.
- [ ] **`zap` stanza** in the cask — will `brew uninstall --zap` deleting
      `~/.yourql` surprise users? Default: omit.
- [ ] Whether these channels track **stable tags only** (no pre-releases).
- [ ] **AI disclosure** (§4.9) prepared for any upstream Homebrew PR/issue.

#!/usr/bin/env bash
#
# update-homebrew-cask.sh -- publish a new YourQL version to the Homebrew tap.
#
# Rewrites the version + sha256 in the tap's Casks/yourql.rb to match a freshly
# built macOS DMG, then commits and pushes. Run it as the final release step,
# AFTER the DMG has been built / signed / notarized.
#
# Usage:
#   scripts/update-homebrew-cask.sh                 # version from latest git tag
#   scripts/update-homebrew-cask.sh 0.6.0           # explicit version
#   DMG=path/to/YourQL-0.6.0-darwin-universal.dmg \
#     scripts/update-homebrew-cask.sh 0.6.0
#   TAP_DIR=/path/to/homebrew-tap scripts/update-homebrew-cask.sh
#
# Environment:
#   DMG       macOS DMG to hash
#             (default: build/bin/YourQL-<version>-darwin-universal.dmg)
#   TAP_DIR   homebrew-tap checkout (auto-detected if unset)
#   PUSH=0    commit but do not push (default: push)
#
# Requires: bash, shasum, git, sed. macOS.

set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$REPO_ROOT"

log() { printf '  %s\n' "$*"; }
die() { printf 'error: %s\n' "$*" >&2; exit 1; }

# --- version ---------------------------------------------------------------
VERSION="${1:-}"
if [[ -z "$VERSION" ]]; then
  VERSION="$(git describe --tags --abbrev=0 2>/dev/null || true)"
fi
[[ -n "$VERSION" ]] || die "no version given and no git tag found (pass it: scripts/update-homebrew-cask.sh 0.6.0)"
VERSION="${VERSION#v}"   # the cask and the DMG filename drop the leading v

# --- DMG -------------------------------------------------------------------
DMG="${DMG:-build/bin/YourQL-${VERSION}-darwin-universal.dmg}"
[[ -f "$DMG" ]] || die "DMG not found: $DMG (build/sign it first, or set DMG=...)"

# --- tap checkout ----------------------------------------------------------
if [[ -z "${TAP_DIR:-}" ]]; then
  for cand in "$HOME/Wails/homebrew-tap" "$HOME/homebrew-tap" "$REPO_ROOT/../homebrew-tap"; do
    if [[ -d "$cand/Casks" ]]; then TAP_DIR="$cand"; break; fi
  done
fi
[[ -n "${TAP_DIR:-}" && -d "${TAP_DIR}/Casks" ]] || die "homebrew-tap checkout not found (set TAP_DIR=/path/to/homebrew-tap)"

CASK="$TAP_DIR/Casks/yourql.rb"
[[ -f "$CASK" ]] || die "cask file not found: $CASK"

# --- hash ------------------------------------------------------------------
SHA="$(shasum -a 256 "$DMG" | awk '{print $1}')"
[[ -n "$SHA" ]] || die "failed to hash $DMG"

log "version: ${VERSION}"
log "dmg:     ${DMG}"
log "sha256:  ${SHA}"
log "cask:    ${CASK}"

# --- rewrite the cask in place (portable; no sed -i) -----------------------
tmp="$(mktemp)"
sed -E \
  -e "s/^([[:space:]]*version )\"[^\"]*\"/\1\"${VERSION}\"/" \
  -e "s/^([[:space:]]*sha256 )\"[^\"]*\"/\1\"${SHA}\"/" \
  "$CASK" > "$tmp"
mv "$tmp" "$CASK"

grep -q "version \"${VERSION}\"" "$CASK" || die "version not updated in $CASK"
grep -q "sha256 \"${SHA}\"" "$CASK"     || die "sha256 not updated in $CASK"

# --- commit + push ---------------------------------------------------------
(
  cd "$TAP_DIR"
  if git diff --quiet -- Casks/yourql.rb; then
    log "cask already at ${VERSION} -- nothing to commit"
    exit 0
  fi
  git add Casks/yourql.rb
  git commit -q -m "yourql ${VERSION}"
  log "committed: yourql ${VERSION}"
  if [[ "${PUSH:-1}" != "0" ]]; then
    git push
    log "pushed"
  else
    log "PUSH=0 -- not pushing"
  fi
)

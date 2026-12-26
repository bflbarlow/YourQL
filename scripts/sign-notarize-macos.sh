#!/usr/bin/env bash
#
# Sign, package, notarize and staple YourQL for macOS distribution.
#
#   scripts/sign-notarize-macos.sh            # full sign -> DMG -> notarize -> staple
#   scripts/sign-notarize-macos.sh --check    # readiness report only (safe while waiting on approval)
#
# Prerequisites:
#   * An Apple Developer "Developer ID Application" certificate in the login keychain.
#   * A stored notarytool keychain profile (one-time):
#       xcrun notarytool store-credentials yourql-notary \
#           --apple-id "<apple-id>" --team-id "<TEAMID>" --password "<app-specific-password>"
#   * The app already built:  wails build -platform darwin/universal
#
# Environment (all optional):
#   SIGN_IDENTITY   "Developer ID Application: Name (TEAMID)"  (auto-detected if unset)
#   NOTARY_PROFILE  notarytool keychain profile                (default: yourql-notary)
#   APP_VERSION     version used in the DMG filename           (default: git tag, else Info.plist)
#   APP_PATH        path to the .app                           (default: build/bin/YourQL.app)
#   PLATFORM        filename suffix                            (default: darwin-universal)
#   DMG_OUT         output DMG path                            (default: build/bin/YourQL-<ver>-<platform>.dmg)
#
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

APP_PATH="${APP_PATH:-build/bin/YourQL.app}"
ENTITLEMENTS="${ENTITLEMENTS:-build/darwin/entitlements.plist}"
NOTARY_PROFILE="${NOTARY_PROFILE:-yourql-notary}"
DMG_BG="${DMG_BG:-build/darwin/dmg-background.png}"  # optional; see make-dmg-background.swift

log()  { printf '\033[1;34m==>\033[0m %s\n' "$*"; }
warn() { printf '\033[1;33m!!\033[0m %s\n' "$*" >&2; }
die()  { printf '\033[1;31mxx\033[0m %s\n' "$*" >&2; exit 1; }

find_identity() {
  security find-identity -v -p codesigning 2>/dev/null \
    | grep -o '"Developer ID Application: [^"]*"' | head -1 | tr -d '"' || true
}

resolve_identity() {
  if [[ -n "${SIGN_IDENTITY:-}" ]]; then echo "$SIGN_IDENTITY"; return; fi
  local id; id="$(find_identity)"
  [[ -n "$id" ]] || die "No 'Developer ID Application' identity found. Install the cert (or set SIGN_IDENTITY)."
  echo "$id"
}

preflight() {
  log "Preflight checks"
  local missing=0
  for tool in codesign xcrun hdiutil ditto spctl security; do
    if command -v "$tool" >/dev/null 2>&1; then log "  found $tool"; else warn "  MISSING $tool"; missing=1; fi
  done

  local id; id="$(find_identity)"
  if [[ -n "$id" ]]; then
    log "  codesigning identity: $id"
  else
    warn "  no 'Developer ID Application' identity yet (expected until Apple approval)"
  fi

  if xcrun notarytool history --keychain-profile "$NOTARY_PROFILE" >/dev/null 2>&1; then
    log "  notarytool profile '$NOTARY_PROFILE' is usable"
  else
    warn "  notarytool profile '$NOTARY_PROFILE' not found. Create it with:"
    warn "    xcrun notarytool store-credentials $NOTARY_PROFILE --apple-id <id> --team-id <TEAMID> --password <app-specific-pw>"
  fi

  if [[ -f "$ENTITLEMENTS" ]]; then log "  entitlements: $ENTITLEMENTS"; else warn "  MISSING entitlements: $ENTITLEMENTS"; missing=1; fi
  [[ "$missing" == 0 ]] || die "preflight found problems (see above)"
  log "Preflight OK."
}

if [[ "${1:-}" == "--check" || "${1:-}" == "--preflight" ]]; then
  preflight
  exit 0
fi

[[ -d "$APP_PATH" ]]   || die "app not found: $APP_PATH  (run: wails build -platform darwin/universal)"
[[ -f "$ENTITLEMENTS" ]] || die "entitlements not found: $ENTITLEMENTS"

IDENTITY="$(resolve_identity)"

APP_VERSION="${APP_VERSION:-$(git describe --tags --abbrev=0 2>/dev/null || true)}"
if [[ -z "$APP_VERSION" ]]; then
  APP_VERSION="$(/usr/libexec/PlistBuddy -c 'Print :CFBundleShortVersionString' "$APP_PATH/Contents/Info.plist" 2>/dev/null || echo 0.0.0)"
fi
PLATFORM="${PLATFORM:-darwin-universal}"
DMG_OUT="${DMG_OUT:-build/bin/YourQL-${APP_VERSION#v}-${PLATFORM}.dmg}"

# --- 1. sign the .app (inside-out; no deprecated --deep) ---------------------
log "Signing app: $APP_PATH"
if [[ -d "$APP_PATH/Contents/Frameworks" ]]; then
  while IFS= read -r -d '' f; do
    codesign --force --options runtime --timestamp --sign "$IDENTITY" "$f"
  done < <(find "$APP_PATH/Contents/Frameworks" -depth -type f -perm -111 -print0)
fi
codesign --force --options runtime --timestamp \
  --entitlements "$ENTITLEMENTS" --sign "$IDENTITY" "$APP_PATH"
codesign --verify --strict --verbose=2 "$APP_PATH"

# --- 2. notarize + staple the app (so first launch works offline) ------------
log "Notarizing app"
APP_ZIP="$(mktemp -d)/YourQL.zip"
ditto -c -k --keepParent "$APP_PATH" "$APP_ZIP"
if ! SUBMIT_OUT="$(xcrun notarytool submit "$APP_ZIP" --keychain-profile "$NOTARY_PROFILE" --wait 2>&1)"; then
  printf '%s\n' "$SUBMIT_OUT"; rm -f "$APP_ZIP"; die "notarization submission failed"
fi
printf '%s\n' "$SUBMIT_OUT"
grep -qi "status: Accepted" <<<"$SUBMIT_OUT" || { rm -f "$APP_ZIP"; die "app notarization was not Accepted"; }
rm -f "$APP_ZIP"
xcrun stapler staple "$APP_PATH"
xcrun stapler validate "$APP_PATH"

# --- 3. build the DMG (styled if create-dmg is available) --------------------
# create-dmg is OPTIONAL developer tooling (a brew formula), used only here in
# the release script on your machine. It is NOT compiled into, shipped with, or
# required to build YourQL, and this script falls back to plain `hdiutil` when
# it is absent -- so the release process never depends on it.
log "Building DMG: $DMG_OUT"
mkdir -p "$(dirname "$DMG_OUT")"
rm -f "$DMG_OUT"
if command -v create-dmg >/dev/null 2>&1; then
  log "  using create-dmg (styled drag-to-Applications window)"
  bg_args=()
  [[ -f "$DMG_BG" ]] && bg_args=(--background "$DMG_BG")
  # create-dmg exits non-zero in some benign cases (e.g. it cannot set the
  # volume icon); the artifact, not the exit code, is the source of truth.
  create-dmg \
    --volname "YourQL" \
    ${bg_args[@]+"${bg_args[@]}"} \
    --window-pos 200 140 \
    --window-size 660 420 \
    --icon-size 128 \
    --icon "YourQL.app" 165 200 \
    --hide-extension "YourQL.app" \
    --app-drop-link 495 200 \
    "$DMG_OUT" "$APP_PATH" || true
  [[ -f "$DMG_OUT" ]] || die "create-dmg produced no DMG"
else
  warn "create-dmg not found -- building a plain DMG (no background/icon layout)."
  warn "  optional, for the nicer window:  brew install create-dmg"
  STAGE="$(mktemp -d)"
  cp -R "$APP_PATH" "$STAGE/"
  ln -s /Applications "$STAGE/Applications"
  hdiutil create -volname "YourQL" -srcfolder "$STAGE" -ov -format UDZO "$DMG_OUT"
  rm -rf "$STAGE"
fi

# --- 4. sign, notarize, staple the DMG ---------------------------------------
log "Signing DMG"
codesign --force --timestamp --sign "$IDENTITY" "$DMG_OUT"
log "Notarizing DMG"
if ! SUBMIT_OUT="$(xcrun notarytool submit "$DMG_OUT" --keychain-profile "$NOTARY_PROFILE" --wait 2>&1)"; then
  printf '%s\n' "$SUBMIT_OUT"; die "DMG notarization submission failed"
fi
printf '%s\n' "$SUBMIT_OUT"
grep -qi "status: Accepted" <<<"$SUBMIT_OUT" || die "DMG notarization was not Accepted"
xcrun stapler staple "$DMG_OUT"
xcrun stapler validate "$DMG_OUT"

# --- 5. Gatekeeper assessment ------------------------------------------------
log "Gatekeeper assessment:"
spctl -a -vvv -t exec "$APP_PATH" || die "spctl rejected the app"
log "Done: $DMG_OUT"

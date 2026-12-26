#!/usr/bin/env bash
# Build a Mac App Store (MAS) build of YourQL.
#
# MAS is a SEPARATE distribution track from the Developer ID / notarized DMG:
#   - sandboxed app (build/darwin/entitlements.store.plist)
#   - signed with "Apple Distribution" (NOT Developer ID Application)
#   - shipped as a .pkg uploaded via Transporter to App Store Connect
#   - no DMG, no notarization, no stapling — Apple review replaces Gatekeeper
#
# One-time prerequisites (see documentation/operations/RELEASE_DEPLOYMENT.md):
#   1. App ID + App Store record created in App Store Connect (bundle ID below).
#   2. "Apple Distribution" certificate installed in the login keychain.
#   3. A "Mac App Store" provisioning profile for the bundle ID, installed to
#      ~/Library/Developer/Xcode/UserData/Provisioning Profiles/ (or pass
#      MAS_PROFILE=<path>). Apple strips it from installed copies, but it MUST be
#      embedded at Contents/embedded.provisionprofile in the build we upload.
#   4. App-specific password stored for altool/Transporter upload.
#
# Usage:
#   scripts/build-mas.sh            # full build
#   scripts/build-mas.sh --check    # preflight only

set -euo pipefail
cd "$(dirname "$0")/.."

BUNDLE_ID="com.wails.yourql"   # TODO: must match the App Store Connect record
DIST_IDENTITY="${DIST_IDENTITY:-Apple Distribution}"
INSTALLER_IDENTITY="${INSTALLER_IDENTITY:-}"   # auto-detected below if empty
STORE_ENTITLEMENTS="build/darwin/entitlements.store.plist"
APP_PATH="build/bin/YourQL.app"
MAS_PROFILE="${MAS_PROFILE:-}"
# macOS provisioning profiles live in Xcode's developer library; the iOS
# MobileDevice directory is also searched for good measure.
PROFILE_DIRS=(
  "$HOME/Library/Developer/Xcode/UserData/Provisioning Profiles"
  "$HOME/Library/MobileDevice/Provisioning Profiles"
)
PKG_OUT="build/bin/YourQL-MAS.pkg"
VERSION="$(git describe --tags --abbrev=0 2>/dev/null | sed 's/^v//')"

log()  { printf '\033[1;34m==>\033[0m %s\n' "$*"; }
warn() { printf '\033[1;33m!!\033[0m %s\n' "$*"; }
die()  { printf '\033[1;31mxx\033[0m %s\n' "$*" >&2; exit 1; }

CHECK_ONLY=0
[[ "${1:-}" == "--check" ]] && CHECK_ONLY=1

log "Preflight checks"
security find-identity -v -p codesigning | grep -q "$DIST_IDENTITY" \
  || die "no '$DIST_IDENTITY' identity in keychain (enroll in App Store distribution, install cert)"
# The .pkg needs an INSTALLER identity — a separate cert from the app-signing
# "Apple Distribution" one. productbuild rejects an application identity with:
#   "An installer signing identity ... is required for signing flat-style products."
if [[ -z "$INSTALLER_IDENTITY" ]]; then
  INSTALLER_IDENTITY="$(security find-identity -v -p basic 2>/dev/null \
    | sed -n 's/.*"\(3rd Party Mac Developer Installer: [^"]*\)".*/\1/p' | head -1)"
fi
[[ -n "$INSTALLER_IDENTITY" ]] || die "no installer identity — create a '3rd Party Mac Developer Installer' (a.k.a. Mac Installer Distribution) certificate at developer.apple.com and install it (or set INSTALLER_IDENTITY=<name>)"
[[ -f "$STORE_ENTITLEMENTS" ]] || die "missing $STORE_ENTITLEMENTS"
command -v productbuild >/dev/null || die "productbuild not found"
command -v xcrun >/dev/null || die "xcrun not found"
log "  bundle id: $BUNDLE_ID  version: ${VERSION:-unknown}"
log "  app identity:       $DIST_IDENTITY"
log "  installer identity: $INSTALLER_IDENTITY"
log "  entitlements: sandbox + network.client + files.user-selected + bookmarks.app-scope + application-identifier"

# Locate the Mac App Store provisioning profile: MAS_PROFILE wins, else the
# latest profile in the standard directories whose embedded plist names BUNDLE_ID.
if [[ -z "$MAS_PROFILE" ]]; then
  for dir in "${PROFILE_DIRS[@]}"; do
    [[ -d "$dir" ]] || continue
    while IFS= read -r p; do
      if security cms -D -i "$p" 2>/dev/null | grep -q "$BUNDLE_ID"; then MAS_PROFILE="$p"; fi
    done < <(find "$dir" -name '*.provisionprofile' -print 2>/dev/null)
  done
fi
if [[ -n "$MAS_PROFILE" && -f "$MAS_PROFILE" ]]; then
  log "  provisioning profile: $MAS_PROFILE"
else
  warn "no Mac App Store provisioning profile found for $BUNDLE_ID"
  warn "  create one at developer.apple.com → Profiles → + → Mac App Store,"
  warn "  download it to \"${PROFILE_DIRS[0]}\", or set MAS_PROFILE=<path>"
  die "cannot build a MAS submission without a provisioning profile"
fi
[[ $CHECK_ONLY -eq 1 ]] && { log "Preflight OK."; exit 0; }

# 1. Build the app. Wails self-signs ad-hoc; we re-sign below.
#
#    -tags minicore_disabled is REQUIRED for the store build: gosnowflake embeds
#    its native "minicore" library (libsf_mini_core_*.dylib) into the binary and
#    writes it to a temp dir + dlopen()s it at runtime as an UNSIGNED dylib.
#    Gatekeeper then blocks launch with "Apple could not verify
#    libsf_mini_core_darwin_arm64.dylib is free of malware ...". Disabling
#    minicore excludes the go:embed (its provider file is //go:build
#    !minicore_disabled); gosnowflake falls back to its pure-Go path. minicore is
#    only an acceleration/telemetry extra, so functionality is unaffected.
#    Diagnostic builds may additionally pass WITH_DEVTOOLS=1 to compile with the
#    `devtools` build tag (enables the WKWebView Web Inspector and auto-opens it
#    on launch — see main.go / inspector_*.go). Never use it for a shipped build.
#
#    -tags mas marks this as a Mac App Store build (services.IsAppStoreBuild).
#    App Store guidelines forbid self-updating from outside the store, so MAS
#    builds hide the in-app updater and its bindings refuse to run; updates
#    arrive through the App Store.
BUILD_TAGS="minicore_disabled mas"
if [[ "${WITH_DEVTOOLS:-0}" == "1" ]]; then
  BUILD_TAGS="$BUILD_TAGS devtools"
  log "WARNING: WITH_DEVTOOLS=1 — building with the Web Inspector enabled (diagnostic only)"
fi
log "Building universal app (-tags $BUILD_TAGS)"
wails build -platform darwin/universal -clean -tags "$BUILD_TAGS" \
  -ldflags "-X main.appVersion=$VERSION"

# 1b. Stamp a unique CFBundleVersion. App Store Connect rejects a build number it
#     has already processed, and the tag-derived version does not change between
#     re-submissions. Default to the git commit count (monotonic + unique) unless
#     BUILD_NUMBER is provided. CFBundleShortVersionString is left as wails set it.
if [[ -z "${BUILD_NUMBER:-}" ]]; then
  BASE="$(git rev-list --count HEAD 2>/dev/null || echo 0)"
  if [[ -n "$(git status --porcelain 2>/dev/null)" ]]; then
    # Uncommitted changes: the commit count does not advance between local
    # iterations, so App Store Connect would reject the re-upload as a
    # duplicate build. Append a time component (still monotonic, still a valid
    # up-to-3-component CFBundleVersion) to keep each build unique.
    BUILD_NUMBER="$BASE.$(date +%s)"
  else
    BUILD_NUMBER="$BASE"
  fi
fi
log "Stamping CFBundleVersion=$BUILD_NUMBER"
/usr/libexec/PlistBuddy -c "Set :CFBundleVersion $BUILD_NUMBER" "$APP_PATH/Contents/Info.plist" \
  || die "failed to set CFBundleVersion in Info.plist"

# Guard: the embedded minicore dylib must be gone from the compiled binary.
if strings "$APP_PATH/Contents/MacOS/YourQL" | grep -q 'libsf_mini_core'; then
  die "embedded minicore library still in binary — Gatekeeper will reject it at launch (expected -tags minicore_disabled)"
fi

# 2. Embed the Mac App Store provisioning profile, THEN re-sign. The profile
#    must be inside the bundle BEFORE signing so codesign seals it (this is what
#    Xcode does automatically; Apple removes it again when it re-signs the
#    installed app).
log "Embedding provisioning profile"
cp "$MAS_PROFILE" "$APP_PATH/Contents/embedded.provisionprofile"
# A profile downloaded from a browser carries com.apple.quarantine; App Store
# Connect rejects any quarantined file inside the bundle (error 91109). Strip
# all extended attributes from the whole bundle before signing.
xattr -cr "$APP_PATH"
if xattr -r "$APP_PATH" 2>/dev/null | grep -q quarantine; then
  die "com.apple.quarantine still present after xattr -cr"
fi

# 3. Re-sign the app with the distribution identity + sandbox entitlements.
#    NOTE: sandbox requires these entitlements to be embedded; the store plist
#    deliberately omits the JIT/dyld relaxations (sandbox is stricter anyway).
log "Signing app (sandbox + $DIST_IDENTITY)"
codesign --force --options runtime --timestamp \
  --entitlements "$STORE_ENTITLEMENTS" --sign "$DIST_IDENTITY" "$APP_PATH"
codesign --verify --deep --strict --verbose=2 "$APP_PATH" 2>&1 | tail -1
[[ -f "$APP_PATH/Contents/embedded.provisionprofile" ]] || die "provisioning profile missing from bundle"
# codesign does not add quarantine, but assert the invariant the store checks.
xattr -r "$APP_PATH" 2>/dev/null | grep -q quarantine && die "quarantine attribute present in signed bundle"

# 4. Wrap in a distribution .pkg, signed inline with the INSTALLER identity
#    (productbuild --sign produces a signed flat package in one step).
log "Building pkg: $PKG_OUT"
rm -f "$PKG_OUT"
productbuild --component "$APP_PATH" /Applications --sign "$INSTALLER_IDENTITY" "$PKG_OUT"

# 5. Validate + upload.
log "Validating pkg"
pkgutil --check-signature "$PKG_OUT" || die "pkg signature invalid"

log "Verify signature:  pkgutil --check-signature $PKG_OUT"
log "Upload:            use Transporter (preferred) or Xcode's upload flow with $PKG_OUT"
log "                   (altool is legacy/deprecated for App Store Connect uploads)"
log "Done: $PKG_OUT"
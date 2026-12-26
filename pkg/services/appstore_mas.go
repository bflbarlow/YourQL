//go:build mas

package services

// IsAppStoreBuild reports whether this binary was compiled for Mac App Store
// distribution (build tag `mas`, passed by scripts/build-mas.sh).
//
// App Store builds must not offer the GitHub Releases self-updater: the Mac App
// Store guidelines forbid downloading and installing code from outside the
// store, and doing so would replace the sandboxed store build with the
// Developer ID DMG build. The App Store updates MAS installs itself, so the
// update UI is hidden entirely (see App.svelte) and the updater bindings refuse
// to run.
const IsAppStoreBuild = true

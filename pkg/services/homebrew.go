package services

import (
	"os"
	"path/filepath"
	"runtime"
)

// IsHomebrewManaged reports whether this copy of YourQL was installed by
// Homebrew as a cask.
//
// Homebrew records every installed cask under <prefix>/Caskroom/<token>. The
// macOS cask copies the app bundle to /Applications (or a custom --appdir), so
// the running app's own path cannot reveal how it was installed — the Caskroom
// marker is the reliable signal.
//
// When true, the in-app self-updater must defer to Homebrew: replacing the
// bundle behind Homebrew's back desynchronises its metadata, and the next
// `brew upgrade` (or `brew uninstall`) would clobber the result.
func IsHomebrewManaged() bool {
	if runtime.GOOS != "darwin" {
		return false
	}

	// Standard Homebrew prefixes: Apple Silicon and Intel respectively. A
	// HOMEBREW_PREFIX set in the environment (e.g. when launched from a shell
	// with a custom prefix) is honoured as well.
	prefixes := []string{"/opt/homebrew", "/usr/local"}
	if p := os.Getenv("HOMEBREW_PREFIX"); p != "" {
		prefixes = append([]string{p}, prefixes...)
	}

	for _, p := range prefixes {
		if info, err := os.Stat(filepath.Join(p, "Caskroom", "yourql")); err == nil && info.IsDir() {
			return true
		}
	}
	return false
}

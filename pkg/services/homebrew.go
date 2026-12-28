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
	return isHomebrewManagedIn(homebrewPrefixes())
}

// homebrewPrefixes returns the candidate Homebrew prefixes to inspect, in
// priority order. A HOMEBREW_PREFIX from the environment (e.g. when launched
// from a shell with a custom prefix) is honoured first; GUI launches normally
// see only the two standard locations.
func homebrewPrefixes() []string {
	prefixes := []string{"/opt/homebrew", "/usr/local"} // Apple Silicon, Intel
	if p := os.Getenv("HOMEBREW_PREFIX"); p != "" {
		prefixes = append([]string{p}, prefixes...)
	}
	return prefixes
}

// isHomebrewManagedIn reports whether any of the given prefixes holds a
// Caskroom entry for the "yourql" cask. Split out so it can be tested without
// touching the real Homebrew prefixes.
func isHomebrewManagedIn(prefixes []string) bool {
	for _, p := range prefixes {
		if info, err := os.Stat(filepath.Join(p, "Caskroom", "yourql")); err == nil && info.IsDir() {
			return true
		}
	}
	return false
}

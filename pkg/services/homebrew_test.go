package services

import (
	"os"
	"path/filepath"
	"testing"
)

func TestIsHomebrewManagedIn(t *testing.T) {
	prefix := t.TempDir()

	// No Caskroom marker yet.
	if isHomebrewManagedIn([]string{prefix}) {
		t.Fatal("expected false with no Caskroom marker")
	}

	// Marker for our cask present.
	if err := os.MkdirAll(filepath.Join(prefix, "Caskroom", "yourql"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !isHomebrewManagedIn([]string{prefix}) {
		t.Fatal("expected true with Caskroom/yourql present")
	}

	// A different cask must not match.
	if err := os.RemoveAll(filepath.Join(prefix, "Caskroom", "yourql")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(prefix, "Caskroom", "other"), 0o755); err != nil {
		t.Fatal(err)
	}
	if isHomebrewManagedIn([]string{prefix}) {
		t.Fatal("expected false for a different cask")
	}
}

func TestIsHomebrewManagedIn_matchesAnyPrefix(t *testing.T) {
	empty := t.TempDir()
	hit := t.TempDir()
	if err := os.MkdirAll(filepath.Join(hit, "Caskroom", "yourql"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !isHomebrewManagedIn([]string{empty, hit}) {
		t.Fatal("expected true when a later prefix holds the marker")
	}
}

func TestHomebrewPrefixesHonoursEnv(t *testing.T) {
	t.Setenv("HOMEBREW_PREFIX", "/custom/prefix")
	got := homebrewPrefixes()
	if len(got) == 0 || got[0] != "/custom/prefix" {
		t.Fatalf("expected HOMEBREW_PREFIX to be first, got %v", got)
	}
}

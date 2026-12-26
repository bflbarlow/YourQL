package services

import (
	"os"
	"path/filepath"
	"testing"
)

func TestIsSandboxedHome(t *testing.T) {
	cases := []struct {
		home string
		want bool
	}{
		{"/Users/alice", false},
		{"/Users/alice/Library/Containers/com.wails.yourql/Data", true},
		{"", false},
	}
	for _, c := range cases {
		if got := isSandboxedHome(c.home); got != c.want {
			t.Errorf("isSandboxedHome(%q) = %v, want %v", c.home, got, c.want)
		}
	}
}

// writeSQLite creates a minimal file whose first 16 bytes are the SQLite
// header so validation passes, plus some payload.
func writeSQLite(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(sqliteMagic+"payload-data"), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestImportDatabaseToRejectsNonSQLite(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "notadb.db")
	if err := os.WriteFile(src, []byte("this is plainly not a database file"), 0600); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(dir, "yourql.db")
	if err := importDatabaseTo(src, dst); err == nil {
		t.Fatal("expected error for non-SQLite source, got nil")
	}
	if _, err := os.Stat(dst); err == nil {
		t.Fatal("destination should not have been created")
	}
}

func TestImportDatabaseToCopiesValidSQLite(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "old.db")
	writeSQLite(t, src)
	dst := filepath.Join(dir, "container", "yourql.db")

	if err := importDatabaseTo(src, dst); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	got, err := os.ReadFile(dst)
	if err != nil {
		t.Fatalf("imported database missing: %v", err)
	}
	want, _ := os.ReadFile(src)
	if string(got) != string(want) {
		t.Fatal("imported content differs from source")
	}
}

// The import is only offered on first launch, when the app has already
// auto-created + migrated an empty container database. Importing must REPLACE
// that placeholder rather than refuse (otherwise the feature could never work).
func TestImportDatabaseToReplacesExisting(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "old.db")
	writeSQLite(t, src)
	dst := filepath.Join(dir, "yourql.db")
	if err := os.WriteFile(dst, []byte(sqliteMagic+"freshly-migrated-empty"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := importDatabaseTo(src, dst); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	got, err := os.ReadFile(dst)
	if err != nil {
		t.Fatalf("read destination: %v", err)
	}
	want, _ := os.ReadFile(src)
	if string(got) != string(want) {
		t.Fatal("destination was not replaced with the imported database")
	}
}

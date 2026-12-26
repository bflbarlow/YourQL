package services

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"YourQL/pkg/models"
)

// Mac App Store (sandboxed) database import.
//
// A sandboxed MAS build cannot read the real ~/.yourql/yourql.db — its home
// directory is redirected into ~/Library/Containers/<bundle-id>/Data, so it
// starts with an empty container. This gives the user a one-time, user-driven
// path back to data they created with the Developer ID build: they pick the
// file in an open panel (granted by files.user-selected.read-write) and we
// COPY it into the container's default location. Copying — rather than
// pointing at the original — means the imported database lives inside the
// sandbox and keeps working across launches without security-scoped bookmarks.
//
// The flow is offered once, guarded by a marker file inside the container.

// sandboxMarkerName lives next to the default database (inside the container
// on a sandboxed build) and records that the import was offered + resolved.
const sandboxMarkerName = ".mas_db_import_offered"

// sqliteMagic is the 16-byte header every SQLite database file starts with.
const sqliteMagic = "SQLite format 3\x00"

// IsSandboxed reports whether the process is running under the macOS App
// Sandbox. The sandbox redirects $HOME to
// ~/Library/Containers/<bundle-id>/Data, so that substring is the reliable
// signal (a Developer ID build keeps the real home).
func IsSandboxed() bool {
	return isSandboxedHome(homeDir())
}

func isSandboxedHome(home string) bool {
	return strings.Contains(filepath.ToSlash(home), "/Library/Containers/")
}

// homeDir delegates to models.HomeDir, which prefers $HOME so that under the
// macOS App Sandbox it resolves to the app container (where the sandbox
// actually lets us read/write) rather than the real home getpwuid reports.
func homeDir() string {
	return models.HomeDir()
}

// migrationMarkerPath returns the marker file path, or "" if the home
// directory cannot be determined.
func migrationMarkerPath() string {
	dir := filepath.Dir(models.DefaultDBPath())
	if dir == "" || dir == "." {
		return ""
	}
	return filepath.Join(dir, sandboxMarkerName)
}

// NeedsDatabaseImport reports whether the first-launch "import an existing
// database" prompt should be shown: only on a sandboxed build, and only until
// the user has resolved it once (imported or chose to start fresh).
func NeedsDatabaseImport() bool {
	if !IsSandboxed() {
		return false
	}
	marker := migrationMarkerPath()
	if marker == "" {
		return false
	}
	if _, err := os.Stat(marker); err == nil {
		return false // already offered
	}
	return true
}

// SkipDatabaseImport records that the user chose to start fresh, so the prompt
// is not shown again. Safe to call more than once.
func SkipDatabaseImport() error {
	return writeMigrationMarker()
}

func writeMigrationMarker() error {
	marker := migrationMarkerPath()
	if marker == "" {
		return fmt.Errorf("could not determine marker location")
	}
	if err := os.MkdirAll(filepath.Dir(marker), 0755); err != nil {
		return fmt.Errorf("failed to create data directory: %w", err)
	}
	if err := os.WriteFile(marker, []byte("offered\n"), 0600); err != nil {
		return fmt.Errorf("failed to write import marker: %w", err)
	}
	return nil
}

// ImportDatabaseFrom copies an existing SQLite file that the user selected
// into the container's default database path, then marks the import as done.
// It refuses anything that is not a SQLite database.
//
// It REPLACES any database already at the default path. That is safe because
// this is only ever offered on first launch (NeedsDatabaseImport): the app has
// already auto-created and migrated an empty container database by then, so
// replacing it is the whole point of the import. After first use the prompt is
// never shown again.
//
// The caller should restart the app afterwards so the newly imported database
// is opened (the current process already has a handle on the old file).
func ImportDatabaseFrom(srcPath string) error {
	if err := importDatabaseTo(srcPath, models.DefaultDBPath()); err != nil {
		return err
	}
	return writeMigrationMarker()
}

// importDatabaseTo copies a validated SQLite file from srcPath to dstPath
// (used directly by tests). It does not touch the marker file.
func importDatabaseTo(srcPath, dstPath string) error {
	if srcPath == "" {
		return fmt.Errorf("no source file selected")
	}
	src, err := os.Open(srcPath)
	if err != nil {
		return fmt.Errorf("failed to open selected file: %w", err)
	}
	defer src.Close()

	// Reject non-SQLite files up front with a clear message.
	header := make([]byte, len(sqliteMagic))
	if _, err := io.ReadFull(src, header); err != nil {
		return fmt.Errorf("selected file is too small to be a database: %w", err)
	}
	if string(header) != sqliteMagic {
		return fmt.Errorf("selected file is not a SQLite database")
	}
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("failed to read selected file: %w", err)
	}

	if sameFilePath(srcPath, dstPath) {
		// Already the container database (or a path pointing at it) — nothing
		// to copy.
		return nil
	}

	if err := os.MkdirAll(filepath.Dir(dstPath), 0755); err != nil {
		return fmt.Errorf("failed to create data directory: %w", err)
	}

	// Copy to a temp file first, then rename, so a partial copy never replaces
	// a good database.
	tmpPath := dstPath + ".importing"
	dst, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if err != nil {
		return fmt.Errorf("failed to create import file: %w", err)
	}
	if _, err := io.Copy(dst, src); err != nil {
		dst.Close()
		os.Remove(tmpPath)
		return fmt.Errorf("failed to copy database: %w", err)
	}
	if err := dst.Close(); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("failed to finish writing database: %w", err)
	}
	if err := os.Rename(tmpPath, dstPath); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("failed to place imported database: %w", err)
	}

	// The old WAL/SHM sidecars (if any) do not belong to the imported file.
	os.Remove(dstPath + "-wal")
	os.Remove(dstPath + "-shm")

	return nil
}

// sameFilePath reports whether two paths refer to the same file.
func sameFilePath(a, b string) bool {
	absA, errA := filepath.Abs(a)
	absB, errB := filepath.Abs(b)
	if errA != nil || errB != nil {
		return a == b
	}
	return absA == absB
}

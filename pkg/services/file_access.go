package services

import (
	"database/sql"
	"errors"
	"fmt"
	"sync"

	"YourQL/pkg/models"
)

// pickedBookmarks caches a bookmark captured the moment the user chose a file
// in an open panel (while the sandbox grant is live), keyed by path, so it can
// be attached when the data source is saved.
var (
	pickedMu        sync.Mutex
	pickedBookmarks = map[string][]byte{}
)

// RememberPickedFileBookmark caches a bookmark for a just-picked file.
func RememberPickedFileBookmark(path string, bookmark []byte) {
	if path == "" || len(bookmark) == 0 {
		return
	}
	pickedMu.Lock()
	defer pickedMu.Unlock()
	pickedBookmarks[path] = bookmark
}

func takePickedFileBookmark(path string) []byte {
	pickedMu.Lock()
	defer pickedMu.Unlock()
	bm := pickedBookmarks[path]
	delete(pickedBookmarks, path)
	return bm
}

// AttachFileAccess persists a bookmark captured for path (if any) onto the data
// source. No-op when not sandboxed, when path was not freshly picked, or when
// the data source is not file-backed — so ordinary edits never clobber an
// existing bookmark.
func AttachFileAccess(id uint, path string) error {
	if !IsSandboxed() {
		return nil
	}
	bm := takePickedFileBookmark(path)
	if len(bm) == 0 {
		return nil
	}
	return SetDataSourceFileBookmark(id, bm)
}

// File-access plumbing for file-backed data sources (CSV / Excel).
//
// On a non-sandboxed build a stored absolute path just works. Under the macOS
// App Sandbox it does not: the app may only read files the user explicitly
// granted via an NSOpenPanel, and only for the lifetime of the process unless
// the grant is captured as a security-scoped bookmark. These helpers persist
// and replay that grant.

// SetDataSourceFileBookmark stores an app-scoped security-scoped bookmark for a
// file data source.
func SetDataSourceFileBookmark(id uint, bookmark []byte) error {
	if models.DB == nil {
		return fmt.Errorf("database not connected")
	}
	if _, err := models.DB.Exec("UPDATE data_sources SET file_bookmark = ? WHERE id = ?", bookmark, id); err != nil {
		return fmt.Errorf("failed to store file bookmark: %w", err)
	}
	return nil
}

// GetDataSourceFileBookmark returns the stored bookmark, or nil if none.
func GetDataSourceFileBookmark(id uint) ([]byte, error) {
	if models.DB == nil {
		return nil, fmt.Errorf("database not connected")
	}
	var b []byte
	err := models.DB.QueryRow("SELECT file_bookmark FROM data_sources WHERE id = ?", id).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read file bookmark: %w", err)
	}
	return b, nil
}

// WithFileReadAccess runs fn with a path the process is permitted to read.
// Under the sandbox it replays the data source's stored bookmark (holding
// security-scoped access for the duration of fn); elsewhere the stored path is
// used directly. A data source that has just been chosen in a panel this
// session is readable even without a stored bookmark yet.
func WithFileReadAccess(conn *models.DataSource, fn func(path string) error) error {
	path := filePathStr(conn)
	if !IsSandboxed() {
		return fn(path)
	}
	if conn.ID != 0 {
		if bookmark, err := GetDataSourceFileBookmark(conn.ID); err == nil && len(bookmark) > 0 {
			if resolved, stop, serr := StartFileAccess(bookmark); serr == nil {
				defer stop()
				if resolved != "" {
					path = resolved
				}
				return fn(path)
			}
		}
	}
	if err := fn(path); err != nil {
		return fmt.Errorf("%w (this Mac App Store build needs the file re-selected: Settings → Databases → Browse…, then Save)", err)
	}
	return nil
}

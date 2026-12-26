package services

import (
	"crypto/sha256"
	"database/sql"
	"fmt"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"YourQL/pkg/models"
	"YourQL/pkg/vizpages"
)

// Limits for authored assets (HDVB §8.7-aligned: a dashboard may carry a small
// set of images/fonts/GeoJSON, not an arbitrary file store).
const (
	maxAssetFileBytes  = 10 << 20 // 10 MiB per file
	maxAssetTotalBytes = 25 << 20 // 25 MiB per dashboard
	maxAssetCount      = 100
	maxAssetNameLength = 200
)

// assetNameOK is the allowed asset-name alphabet: a safe relative path. Names
// are restricted so they need no URL-encoding in an `assets/<name>` reference.
var assetNameOK = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)

// sanitizeAssetName normalizes a user-supplied file name to a bundle-relative
// path under assets/. It strips any `assets/` prefix and rejects anything that
// could escape the directory or needs escaping in a reference.
func sanitizeAssetName(raw string) (string, error) {
	name := strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	name = strings.TrimPrefix(name, "assets/")
	name = strings.TrimPrefix(name, "./")
	name = strings.TrimPrefix(name, "/")
	if name == "" {
		return "", fmt.Errorf("asset name is empty")
	}
	if len(name) > maxAssetNameLength {
		return "", fmt.Errorf("asset name is longer than %d characters", maxAssetNameLength)
	}
	if !assetNameOK.MatchString(name) {
		return "", fmt.Errorf("asset name %q may only contain letters, digits, '.', '_', '-' and '/'", name)
	}
	for _, seg := range strings.Split(name, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return "", fmt.Errorf("asset name %q contains an empty or relative path segment", name)
		}
	}
	return path.Clean(name), nil
}

// inferMediaType guesses a media type from the extension, falling back to content
// sniffing. Parameters (e.g. charset) are dropped.
func inferMediaType(name string, content []byte) string {
	if mt := mime.TypeByExtension(strings.ToLower(path.Ext(name))); mt != "" {
		if i := strings.IndexByte(mt, ';'); i >= 0 {
			mt = mt[:i]
		}
		if mt = strings.TrimSpace(mt); mt != "" {
			return mt
		}
	}
	return strings.TrimSpace(strings.SplitN(http.DetectContentType(content), ";", 2)[0])
}

// ListVizPageUserAssets returns the metadata of a dashboard's authored assets
// (no content) ordered by name.
func ListVizPageUserAssets(vizPageID int64) ([]*models.VizPageUserAsset, error) {
	rows, err := models.DB.Query(
		`SELECT id, viz_page_id, name, media_type, sha256, size_bytes, created_at
		 FROM viz_page_user_assets WHERE viz_page_id = ? ORDER BY name`, vizPageID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*models.VizPageUserAsset
	for rows.Next() {
		a := &models.VizPageUserAsset{}
		if err := rows.Scan(&a.ID, &a.VizPageID, &a.Name, &a.MediaType, &a.SHA256, &a.SizeBytes, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// getVizPageUserAsset loads one asset's metadata by (page, name).
func getVizPageUserAsset(vizPageID int64, name string) (*models.VizPageUserAsset, error) {
	a := &models.VizPageUserAsset{}
	err := models.DB.QueryRow(
		`SELECT id, viz_page_id, name, media_type, sha256, size_bytes, created_at
		 FROM viz_page_user_assets WHERE viz_page_id = ? AND name = ?`, vizPageID, name).
		Scan(&a.ID, &a.VizPageID, &a.Name, &a.MediaType, &a.SHA256, &a.SizeBytes, &a.CreatedAt)
	if err != nil {
		return nil, err
	}
	return a, nil
}

// AddVizPageUserAsset validates and stores (or replaces) one asset under
// assets/<name>. It enforces the per-file, per-dashboard, and count limits.
func AddVizPageUserAsset(vizPageID int64, name, mediaType string, content []byte) (*models.VizPageUserAsset, error) {
	if vizPageID <= 0 {
		return nil, fmt.Errorf("invalid dashboard id")
	}
	clean, err := sanitizeAssetName(name)
	if err != nil {
		return nil, err
	}
	if len(content) == 0 {
		return nil, fmt.Errorf("asset %q is empty", clean)
	}
	if len(content) > maxAssetFileBytes {
		return nil, fmt.Errorf("asset %q is larger than %d MiB", clean, maxAssetFileBytes>>20)
	}

	// A replacement of an existing name does not consume a new slot.
	var existingID int64
	err = models.DB.QueryRow(
		`SELECT id FROM viz_page_user_assets WHERE viz_page_id = ? AND name = ?`, vizPageID, clean).Scan(&existingID)
	if err != nil && err != sql.ErrNoRows {
		return nil, err
	}
	if existingID == 0 {
		var count, total int
		if err := models.DB.QueryRow(
			`SELECT COUNT(*), COALESCE(SUM(size_bytes), 0) FROM viz_page_user_assets WHERE viz_page_id = ?`, vizPageID).
			Scan(&count, &total); err != nil {
			return nil, err
		}
		if count >= maxAssetCount {
			return nil, fmt.Errorf("a dashboard may have at most %d assets", maxAssetCount)
		}
		if total+len(content) > maxAssetTotalBytes {
			return nil, fmt.Errorf("assets would exceed the %d MiB per-dashboard limit", maxAssetTotalBytes>>20)
		}
	}

	if mediaType == "" {
		mediaType = inferMediaType(clean, content)
	}
	sum := sha256.Sum256(content)
	sha := fmt.Sprintf("%x", sum[:])
	if _, err = models.DB.Exec(
		`INSERT INTO viz_page_user_assets (viz_page_id, name, media_type, sha256, size_bytes, content, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
		 ON CONFLICT(viz_page_id, name) DO UPDATE SET
		   media_type = excluded.media_type, sha256 = excluded.sha256,
		   size_bytes = excluded.size_bytes, content = excluded.content, created_at = CURRENT_TIMESTAMP`,
		vizPageID, clean, mediaType, sha, len(content), content); err != nil {
		return nil, err
	}
	return getVizPageUserAsset(vizPageID, clean)
}

// DeleteVizPageUserAsset removes one asset from a dashboard.
func DeleteVizPageUserAsset(vizPageID, id int64) error {
	_, err := models.DB.Exec(
		`DELETE FROM viz_page_user_assets WHERE id = ? AND viz_page_id = ?`, id, vizPageID)
	return err
}

// LoadVizPageUserAssets returns a dashboard's assets WITH content, for the run
// and export pipelines. It returns nil (not an error) when the page has none.
func LoadVizPageUserAssets(vizPageID int64) ([]vizpages.UserAsset, error) {
	if vizPageID <= 0 {
		return nil, nil
	}
	rows, err := models.DB.Query(
		`SELECT name, media_type, content FROM viz_page_user_assets WHERE viz_page_id = ? ORDER BY name`, vizPageID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []vizpages.UserAsset
	for rows.Next() {
		var ua vizpages.UserAsset
		if err := rows.Scan(&ua.Name, &ua.MediaType, &ua.Content); err != nil {
			return nil, err
		}
		out = append(out, ua)
	}
	return out, rows.Err()
}

// VizPageAssetAddResult reports the outcome of an upload batch: the assets that
// were added, any per-file problems, and the dashboard's full asset list after
// the batch (so the caller can render the new state in one round trip).
type VizPageAssetAddResult struct {
	Added    []*models.VizPageUserAsset `json:"added"`
	Problems []string                   `json:"problems"`
	Assets   []*models.VizPageUserAsset `json:"assets"`
}

// AddVizPageUserAssetsFromPathsAndList adds files from disk and returns the
// full post-batch asset list.
func AddVizPageUserAssetsFromPathsAndList(vizPageID int64, paths []string) (VizPageAssetAddResult, error) {
	added, problems, err := AddVizPageUserAssetsFromPaths(vizPageID, paths)
	if err != nil {
		return VizPageAssetAddResult{}, err
	}
	list, err := ListVizPageUserAssets(vizPageID)
	if err != nil {
		return VizPageAssetAddResult{}, err
	}
	return VizPageAssetAddResult{Added: added, Problems: problems, Assets: list}, nil
}

// AddVizPageUserAssetsFromPaths reads files from disk and stores them as assets,
// using each file's base name. It returns the added assets and a per-file list
// of failures (a bad file does not abort the batch).
func AddVizPageUserAssetsFromPaths(vizPageID int64, paths []string) ([]*models.VizPageUserAsset, []string, error) {
	var added []*models.VizPageUserAsset
	var problems []string
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", filepath.Base(p), err))
			continue
		}
		a, err := AddVizPageUserAsset(vizPageID, filepath.Base(p), "", data)
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", filepath.Base(p), err))
			continue
		}
		added = append(added, a)
	}
	return added, problems, nil
}

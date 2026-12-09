package services

import (
	"crypto/sha256"
	"crypto/sha512"
	"database/sql"
	"embed"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"YourQL/pkg/models"
	"YourQL/pkg/vizpages"
)

//go:embed vizpage_vendor/*.js
var vendoredAssets embed.FS

// LibraryEntry is one curated asset-registry entry.
type LibraryEntry struct {
	ID        string `json:"id"`
	Version   string `json:"version"`
	Global    string `json:"global"`
	JSURL     string `json:"js_url"`
	CSSURL    string `json:"css_url,omitempty"`
	Integrity string `json:"integrity,omitempty"`
	License   string `json:"license"`
	Vendored  bool   `json:"vendored"`
}

// vizPageRegistry is the curated allowlist. The list is data, not code —
// adding a library is an entry here plus a vendored/cached copy and an SRI
// hash. A viz page never names a URL directly.
var vizPageRegistry = []LibraryEntry{
	{ID: "chart.js", Version: "4.5.1", Global: "Chart", License: "MIT", Vendored: true,
		JSURL:     "https://cdn.jsdelivr.net/npm/chart.js@4.5.1/dist/chart.umd.min.js",
		Integrity: "sha384-jb8JQMbMoBUzgWatfe6COACi2ljcDdZQ2OxczGA3bGNeWe+6DChMTBJemed7ZnvJ"},
	{ID: "d3", Version: "7.9.0", Global: "d3", License: "ISC", Vendored: true,
		JSURL:     "https://cdn.jsdelivr.net/npm/d3@7.9.0/dist/d3.min.js",
		Integrity: "sha384-CjloA8y00+1SDAUkjs099PVfnY2KmDC2BZnws9kh8D/lX1s46w6EPhpXdqMfjK6i"},
	{ID: "echarts", Version: "5.5.1", Global: "echarts", License: "Apache-2.0",
		JSURL: "https://cdn.jsdelivr.net/npm/echarts@5.5.1/dist/echarts.min.js"},
	{ID: "vega", Version: "5.30.0", Global: "vega", License: "BSD-3-Clause",
		JSURL: "https://cdn.jsdelivr.net/npm/vega@5.30.0/build/vega.min.js"},
	{ID: "vega-lite", Version: "5.21.0", Global: "vegaLite", License: "BSD-3-Clause",
		JSURL: "https://cdn.jsdelivr.net/npm/vega-lite@5.21.0/build/vega-lite.min.js"},
	{ID: "plotly", Version: "2.35.2", Global: "Plotly", License: "MIT",
		JSURL: "https://cdn.jsdelivr.net/npm/plotly.js-dist-min@2.35.2/plotly.min.js"},
	{ID: "apexcharts", Version: "4.0.0", Global: "ApexCharts", License: "MIT",
		JSURL: "https://cdn.jsdelivr.net/npm/apexcharts@4.0.0/dist/apexcharts.min.js"},
	{ID: "chartist", Version: "1.3.0", Global: "Chartist", License: "MIT",
		JSURL: "https://cdn.jsdelivr.net/npm/chartist@1.3.0/dist/chartist.min.js"},
	{ID: "observable-plot", Version: "0.6.16", Global: "Plot", License: "ISC",
		JSURL: "https://cdn.jsdelivr.net/npm/@observablehq/plot@0.6.16/dist/plot.umd.min.js"},
}

// VizPageRegistry returns a copy of the curated registry.
func VizPageRegistry() []LibraryEntry {
	out := make([]LibraryEntry, len(vizPageRegistry))
	copy(out, vizPageRegistry)
	return out
}

// VizPageRegistryIDs returns the allowed library ids.
func VizPageRegistryIDs() []string {
	ids := make([]string, 0, len(vizPageRegistry))
	for _, e := range vizPageRegistry {
		ids = append(ids, e.ID)
	}
	return ids
}

// VizPageRegistryAllowlist returns a set for validation.
func VizPageRegistryAllowlist() map[string]bool {
	m := make(map[string]bool, len(vizPageRegistry))
	for _, e := range vizPageRegistry {
		m[e.ID] = true
	}
	return m
}

// VizPageRegistryVersions returns a map of registry id -> pinned version, used
// by repair to pin/validate declared library versions.
func VizPageRegistryVersions() map[string]string {
	m := make(map[string]string, len(vizPageRegistry))
	for _, e := range vizPageRegistry {
		m[e.ID] = e.Version
	}
	return m
}

// VizPageRegistryRefs returns the registry as LibraryRefs for builder prompts.
func VizPageRegistryRefs() []vizpages.LibraryRef {
	refs := make([]vizpages.LibraryRef, 0, len(vizPageRegistry))
	for _, e := range vizPageRegistry {
		refs = append(refs, vizpages.LibraryRef{ID: e.ID, Version: e.Version, Global: e.Global})
	}
	return refs
}

func lookupLibrary(id string) (LibraryEntry, bool) {
	for _, e := range vizPageRegistry {
		if e.ID == id {
			return e, true
		}
	}
	return LibraryEntry{}, false
}

// vizPageAssetResolver resolves declared libraries to inlinable assets.
type vizPageAssetResolver struct{}

// NewVizPageAssetResolver returns the default asset resolver.
func NewVizPageAssetResolver() vizpages.AssetResolver { return &vizPageAssetResolver{} }

func (r *vizPageAssetResolver) Resolve(libs []vizpages.LibraryRef) ([]vizpages.ResolvedAsset, error) {
	assets := make([]vizpages.ResolvedAsset, 0, len(libs))
	for _, lib := range libs {
		entry, ok := lookupLibrary(lib.ID)
		if !ok {
			return nil, fmt.Errorf("asset_unavailable: unknown library id %q", lib.ID)
		}
		version := lib.Version
		if version == "" {
			version = entry.Version
		}
		content, integrity, err := resolveLibraryContent(entry, version, "js")
		if err != nil {
			return nil, err
		}
		assets = append(assets, vizpages.ResolvedAsset{
			LibraryID: entry.ID,
			Version:   version,
			Kind:      "js",
			Global:    firstNonEmpty(lib.Global, entry.Global),
			Integrity: integrity,
			License:   entry.License,
			Content:   content,
		})
	}
	return assets, nil
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// resolveLibraryContent returns the library file bytes, checking the vendored
// copy, then the DB cache, then (if network is permitted) fetching and caching.
func resolveLibraryContent(entry LibraryEntry, version, kind string) (string, string, error) {
	// 1. Vendored copy (only when the requested version matches the vendored one).
	if entry.Vendored && version == entry.Version {
		if data, err := vendoredAssets.ReadFile(vendoredPath(entry.ID, version)); err == nil {
			return string(data), entry.Integrity, nil
		}
	}

	// 2. DB cache.
	if cached, integrity, ok := loadCachedAsset(entry.ID, version, kind); ok {
		return cached, integrity, nil
	}

	// 3. On-disk cache (~/.yourql/vizpage-assets/<id>/<version>/<kind>.js).
	if data, err := os.ReadFile(diskAssetPath(entry.ID, version, kind)); err == nil {
		integrity := entry.Integrity
		storeCachedAsset(entry.ID, version, kind, string(data), integrity, entry.License, entry.JSURL)
		return string(data), integrity, nil
	}

	// 4. Fetch (network).
	if !assetFetchAllowed() {
		return "", "", fmt.Errorf("asset_unavailable: library %q (%s) is not cached and network fetching is disabled", entry.ID, version)
	}
	url := entry.JSURL
	if kind == "css" {
		url = entry.CSSURL
	}
	if url == "" {
		return "", "", fmt.Errorf("asset_unavailable: no URL for library %q (%s)", entry.ID, version)
	}
	data, err := fetchURL(url)
	if err != nil {
		return "", "", fmt.Errorf("asset_unavailable: failed to fetch %q: %w", entry.ID, err)
	}
	if entry.Integrity != "" {
		if err := verifySRI(data, entry.Integrity); err != nil {
			return "", "", fmt.Errorf("asset_unavailable: integrity check failed for %q: %w", entry.ID, err)
		}
	}
	// Cache to DB and disk (best effort).
	storeCachedAsset(entry.ID, version, kind, string(data), entry.Integrity, entry.License, url)
	_ = os.MkdirAll(filepath.Dir(diskAssetPath(entry.ID, version, kind)), 0755)
	_ = os.WriteFile(diskAssetPath(entry.ID, version, kind), data, 0644)
	return string(data), entry.Integrity, nil
}

func vendoredPath(id, version string) string {
	switch id {
	case "chart.js":
		return "vizpage_vendor/chart.js.4.5.1.js"
	case "d3":
		return "vizpage_vendor/d3.7.9.0.js"
	}
	return "vizpage_vendor/" + id + "." + version + ".js"
}

func diskAssetPath(id, version, kind string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	ext := "js"
	if kind == "css" {
		ext = "css"
	}
	return filepath.Join(home, ".yourql", "vizpage-assets", id, version, "asset."+ext)
}

func assetFetchAllowed() bool {
	if v, err := GetAppSetting("vizpage_assets_offline"); err == nil && v == "1" {
		return false
	}
	return true
}

func fetchURL(url string) ([]byte, error) {
	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 20<<20))
}

// verifySRI checks data against an SRI string like "sha384-<base64>".
func verifySRI(data []byte, integrity string) error {
	parts := strings.SplitN(strings.TrimSpace(integrity), "-", 2)
	if len(parts) != 2 {
		return fmt.Errorf("malformed integrity string")
	}
	algo, want := parts[0], parts[1]
	var got string
	switch algo {
	case "sha384":
		sum := sha512.Sum384(data)
		got = base64.StdEncoding.EncodeToString(sum[:])
	case "sha256":
		sum := sha256.Sum256(data)
		got = base64.StdEncoding.EncodeToString(sum[:])
	default:
		return fmt.Errorf("unsupported integrity algorithm %q", algo)
	}
	if got != want {
		return fmt.Errorf("hash mismatch")
	}
	return nil
}

func loadCachedAsset(id, version, kind string) (string, string, bool) {
	if models.DB == nil {
		return "", "", false
	}
	var content []byte
	var integrity string
	err := models.DB.QueryRow(
		"SELECT content, integrity FROM viz_page_assets WHERE library_id = ? AND version = ? AND kind = ?",
		id, version, kind,
	).Scan(&content, &integrity)
	if err != nil {
		if err != sql.ErrNoRows {
			return "", "", false
		}
		return "", "", false
	}
	return string(content), integrity, true
}

func storeCachedAsset(id, version, kind, content, integrity, license, sourceURL string) {
	if models.DB == nil {
		return
	}
	sum := sha256.Sum256([]byte(content))
	sha := fmt.Sprintf("%x", sum[:])
	_, _ = models.DB.Exec(
		`INSERT INTO viz_page_assets (library_id, version, kind, sha256, integrity, license, source_url, content, fetched_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
		 ON CONFLICT(library_id, version, kind) DO UPDATE SET content = excluded.content, integrity = excluded.integrity, sha256 = excluded.sha256, fetched_at = CURRENT_TIMESTAMP`,
		id, version, kind, sha, integrity, license, sourceURL, []byte(content),
	)
}

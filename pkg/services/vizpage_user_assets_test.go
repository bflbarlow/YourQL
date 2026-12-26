package services

import (
	"database/sql"
	"testing"

	"YourQL/pkg/models"
)

// newUserAssetTestDB installs a fresh in-memory SQLite database carrying only
// viz_page_user_assets (the table the asset store touches).
func newUserAssetTestDB(t *testing.T) (*sql.DB, func()) {
	t.Helper()
	prev := models.DB
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`CREATE TABLE viz_page_user_assets (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		viz_page_id INTEGER NOT NULL,
		name TEXT NOT NULL,
		media_type TEXT NOT NULL DEFAULT '',
		sha256 TEXT NOT NULL,
		size_bytes INTEGER NOT NULL DEFAULT 0,
		content BLOB NOT NULL,
		created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		UNIQUE (viz_page_id, name)
	)`); err != nil {
		t.Fatalf("create table: %v", err)
	}
	models.DB = db
	return db, func() {
		models.DB = prev
		db.Close()
	}
}

func TestVizPageUserAssetLifecycle(t *testing.T) {
	_, cleanup := newUserAssetTestDB(t)
	defer cleanup()

	a, err := AddVizPageUserAsset(1, "assets/world.geo.json", "application/geo+json", []byte(`{"type":"FeatureCollection"}`))
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	if a.Name != "world.geo.json" {
		t.Fatalf("name = %q (assets/ prefix should be stripped)", a.Name)
	}
	if a.SHA256 == "" || a.SizeBytes == 0 || a.MediaType != "application/geo+json" {
		t.Fatalf("metadata missing: %+v", a)
	}

	// Re-adding the same name replaces it — still one row.
	if _, err := AddVizPageUserAsset(1, "world.geo.json", "", []byte(`{}`)); err != nil {
		t.Fatalf("replace: %v", err)
	}
	list, err := ListVizPageUserAssets(1)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("want 1 asset after replace, got %d", len(list))
	}

	loaded, err := LoadVizPageUserAssets(1)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(loaded) != 1 || string(loaded[0].Content) != "{}" {
		t.Fatalf("loaded = %+v", loaded)
	}

	// Assets are scoped per dashboard.
	other, err := ListVizPageUserAssets(2)
	if err != nil {
		t.Fatalf("list other: %v", err)
	}
	if len(other) != 0 {
		t.Fatalf("page 2 should have no assets, got %d", len(other))
	}

	if err := DeleteVizPageUserAsset(1, a.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	list, _ = ListVizPageUserAssets(1)
	if len(list) != 0 {
		t.Fatalf("delete left %d asset(s)", len(list))
	}
}

func TestSanitizeAssetName(t *testing.T) {
	good := map[string]string{
		"logo.svg":        "logo.svg",
		"assets/logo.svg": "logo.svg",
		"./a/b.png":       "a/b.png",
	}
	for in, want := range good {
		got, err := sanitizeAssetName(in)
		if err != nil || got != want {
			t.Fatalf("sanitize(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "../x", "a/../../b", "a b.png", "c:\\x", "a//b"} {
		if _, err := sanitizeAssetName(bad); err == nil {
			t.Fatalf("sanitize(%q) was accepted, want an error", bad)
		}
	}
}

func TestInferMediaType(t *testing.T) {
	if mt := inferMediaType("logo.svg", []byte("<svg/>")); mt != "image/svg+xml" {
		t.Fatalf("svg mt = %q", mt)
	}
	if mt := inferMediaType("logo.png", []byte("\x89PNG\r\n")); mt != "image/png" {
		t.Fatalf("png mt = %q", mt)
	}
	if mt := inferMediaType("weird", []byte("<svg/>")); mt == "" {
		t.Fatal("sniffed media type should not be empty")
	}
}

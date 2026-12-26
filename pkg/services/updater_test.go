package services

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/Masterminds/semver/v3"
)

// Updater verification suite (TECH_REVIEW_20260824.md F-4 / P3). These lock
// in the AGENT_READ_FIRST.md §3.8 rules: no download without a checksum, no
// staged artifact unless SHA256 matches exactly.

func withTestDownloadDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	old := downloadDir
	downloadDir = dir
	t.Cleanup(func() { downloadDir = old })
	return dir
}

func sha256hex(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func TestDownloadUpdate_RefusesEmptyChecksum(t *testing.T) {
	withTestDownloadDir(t)

	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.Write([]byte("payload"))
	}))
	defer srv.Close()

	if err := DownloadUpdate(srv.URL+"/yourql", ""); err == nil {
		t.Fatal("empty checksum must be refused")
	}
	if called {
		t.Error("refusal must happen before any network call")
	}
}

func TestDownloadUpdate_RefusesChecksumMismatch(t *testing.T) {
	dir := withTestDownloadDir(t)

	payload := []byte("fake binary payload v1")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(payload)
	}))
	defer srv.Close()

	err := DownloadUpdate(srv.URL+"/yourql", sha256hex([]byte("tampered payload")))
	if err == nil {
		t.Fatal("checksum mismatch must be refused")
	}

	// Nothing runnable/staged may remain after a failed verification.
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if filepath.Ext(e.Name()) != ".download" {
			t.Errorf("staged artifact %q must not survive failed verification", e.Name())
		}
	}
}

func TestDownloadUpdate_AcceptsMatchingChecksum(t *testing.T) {
	dir := withTestDownloadDir(t)

	payload := []byte("#!/bin/sh\necho yourql\n")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(payload)
	}))
	defer srv.Close()

	if err := DownloadUpdate(srv.URL+"/yourql", sha256hex(payload)); err != nil {
		t.Fatalf("matching checksum should stage the update: %v", err)
	}
	staged := filepath.Join(dir, "yourql")
	got, err := os.ReadFile(staged)
	if err != nil {
		t.Fatalf("staged artifact missing: %v", err)
	}
	if string(got) != string(payload) {
		t.Error("staged artifact content differs from downloaded payload")
	}
}

func TestDownloadUpdate_RefusesHTTPErrorStatus(t *testing.T) {
	withTestDownloadDir(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "not found", http.StatusNotFound)
	}))
	defer srv.Close()

	if err := DownloadUpdate(srv.URL+"/yourql", sha256hex([]byte("anything"))); err == nil {
		t.Fatal("HTTP error status must be refused")
	}
}

// ---------------------------------------------------------------------------
// Release selection (the /releases/latest 404 fix)
// ---------------------------------------------------------------------------

func rel(tag string, draft, prerelease bool) ghRelease {
	return ghRelease{TagName: tag, Draft: draft, Prerelease: prerelease}
}

func TestSelectLatestRelease_AllPrereleasesCurrentPrerelease(t *testing.T) {
	// The real repository state: only pre-releases. A pre-release build must
	// see the newest one instead of the 404 from /releases/latest.
	rels := []ghRelease{
		rel("v0.4.0", false, true),
		rel("v0.4.8", false, true),
		rel("v0.4.7", false, true),
	}
	got := selectLatestRelease(rels, semver.MustParse("0.4.7-1"))
	if got == nil || got.TagName != "v0.4.8" {
		t.Fatalf("want v0.4.8, got %+v", got)
	}
}

func TestSelectLatestRelease_OnlyPrereleasesFallbackForStableBuild(t *testing.T) {
	// A build whose version has no pre-release suffix still gets a candidate
	// when the repo has no stable release at all (fallback), so a beta user is
	// not stuck with "no releases found".
	rels := []ghRelease{
		rel("v0.4.7", false, true),
		rel("v0.4.8", false, true),
	}
	got := selectLatestRelease(rels, semver.MustParse("0.4.5"))
	if got == nil || got.TagName != "v0.4.8" {
		t.Fatalf("want v0.4.8 (fallback), got %+v", got)
	}
}

func TestSelectLatestRelease_StableBuildPrefersStable(t *testing.T) {
	// With a stable release present, a stable build must not be offered a
	// higher-numbered pre-release.
	rels := []ghRelease{
		rel("v0.4.0", false, false),
		rel("v0.5.0-rc1", false, true),
	}
	got := selectLatestRelease(rels, semver.MustParse("0.3.0"))
	if got == nil || got.TagName != "v0.4.0" {
		t.Fatalf("want v0.4.0, got %+v", got)
	}
}

func TestSelectLatestRelease_PrereleaseBuildTakesHighest(t *testing.T) {
	// A pre-release build is offered later pre-releases.
	rels := []ghRelease{
		rel("v0.4.0", false, false),
		rel("v0.5.0-rc1", false, true),
	}
	got := selectLatestRelease(rels, semver.MustParse("0.4.8-1"))
	if got == nil || got.TagName != "v0.5.0-rc1" {
		t.Fatalf("want v0.5.0-rc1, got %+v", got)
	}
}

func TestSelectLatestRelease_IgnoresDraftsAndBadTags(t *testing.T) {
	rels := []ghRelease{
		rel("v9.9.9", true, false),   // draft
		rel("nightly", false, false), // unparseable
		rel("v0.4.8", false, true),
	}
	got := selectLatestRelease(rels, semver.MustParse("0.4.0-1"))
	if got == nil || got.TagName != "v0.4.8" {
		t.Fatalf("want v0.4.8, got %+v", got)
	}
}

func TestSelectLatestRelease_NoneAvailable(t *testing.T) {
	rels := []ghRelease{rel("v1.0.0", true, false), rel("not-a-version", false, false)}
	if got := selectLatestRelease(rels, semver.MustParse("0.1.0")); got != nil {
		t.Fatalf("want nil, got %+v", got)
	}
}

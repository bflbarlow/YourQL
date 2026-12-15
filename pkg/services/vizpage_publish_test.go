package services

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"YourQL/pkg/models"
)

// publishTestPage creates and runs a viz page, returning it.
func publishTestPage(t *testing.T) int64 {
	t.Helper()
	dsID := setupVizPageTestDB(t)
	vp, err := CreateVizPage(VizPageInput{YAMLText: vizPageYAML(dsID), SQLText: vizPageSQL, HTMLText: vizPageHTML})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := RefreshVizPage(vp.ID, map[string]string{"start_month": "2025-01"}, "manual", "light"); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	return vp.ID
}

func TestPublishVizPageSnapshot(t *testing.T) {
	id := publishTestPage(t)
	store := useFakeTokenStore(t)
	store.Set(SettingOnlineToken, "yql_test")

	var gotIdem string
	var zipBytes []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotIdem = r.Header.Get("Idempotency-Key")
		if err := r.ParseMultipartForm(64 << 20); err != nil {
			t.Errorf("parse multipart: %v", err)
		}
		f, _, err := r.FormFile("bundle")
		if err != nil {
			t.Errorf("form file: %v", err)
		} else {
			zipBytes, _ = io.ReadAll(f)
		}
		w.WriteHeader(http.StatusCreated)
		// Canonical pageDTO shape (SEND_VIZ_PAGES_ONLINE.md §9). bundle_hash is
		// omitted here so the client's fallback to the local hash is exercised.
		io.WriteString(w, `{"remote_id":"vp_1","remote_url":"https://viz.example/p/abc","status":"published"}`)
	}))
	defer srv.Close()
	if err := SetOnlineBaseURL(srv.URL); err != nil {
		t.Fatalf("base url: %v", err)
	}

	pub, err := PublishVizPage(context.Background(), id, PublishOptions{Consent: true})
	if err != nil {
		t.Fatalf("publish: %v", err)
	}
	if pub.Status != "created" || pub.RemoteID != "vp_1" || pub.RemoteURL != "https://viz.example/p/abc" || !pub.DataUploaded {
		t.Fatalf("pub = %+v", pub)
	}
	if gotIdem == "" || gotIdem != pub.BundleHash {
		t.Fatalf("Idempotency-Key = %q, bundle_hash = %q", gotIdem, pub.BundleHash)
	}

	// A snapshot bundle must carry the DATA-FREE shell + data.json (receive spec
	// R3/§7.1 + RBS §6.2). The shell is a pure function of the bundle so a
	// refresh rewrites data.json only; the payload must not be baked in.
	members := bundleMembers(t, zipBytes)
	doc, ok := findMember(members, "/document.html")
	if !ok {
		t.Fatal("snapshot bundle is missing document.html")
	}
	if _, ok := findMember(members, "/data.json"); !ok {
		t.Fatal("snapshot bundle is missing data.json")
	}
	if strings.Contains(doc, "__yourqlApply({") {
		t.Fatal("published document.html must be data-free (baked payload found)")
	}
	if !strings.Contains(doc, `getElementById("report-payload")`) {
		t.Fatal("published shell must include the #report-payload read path")
	}

	rec, err := GetLatestVizPagePublication(id)
	if err != nil || rec == nil {
		t.Fatalf("publication: rec=%+v err=%v", rec, err)
	}
	if rec.RemoteID != "vp_1" || rec.Status != "published" || rec.RemoteURL != "https://viz.example/p/abc" {
		t.Fatalf("publication = %+v", rec)
	}
}

func TestPublishVizPageRequiresConsent(t *testing.T) {
	id := publishTestPage(t)
	store := useFakeTokenStore(t)
	store.Set(SettingOnlineToken, "yql_test")

	_, err := PublishVizPage(context.Background(), id, PublishOptions{Consent: false})
	if err == nil || !strings.Contains(err.Error(), "consent") {
		t.Fatalf("err = %v, want consent error", err)
	}
}

func TestPublishVizPageNotConnected(t *testing.T) {
	id := publishTestPage(t)
	useFakeTokenStore(t) // no token

	_, err := PublishVizPage(context.Background(), id, PublishOptions{Consent: true})
	if err != ErrNotConnected {
		t.Fatalf("err = %v, want ErrNotConnected", err)
	}
}

func TestPublishVizPageStaleRun(t *testing.T) {
	id := publishTestPage(t)
	store := useFakeTokenStore(t)
	store.Set(SettingOnlineToken, "yql_test")

	// Simulate an edit after the last run: artifacts no longer match the run.
	if _, err := models.DB.Exec(`UPDATE viz_pages SET bundle_hash = ? WHERE id = ?`, "sha256:stale-after-edit", id); err != nil {
		t.Fatalf("bump hash: %v", err)
	}
	_, err := PublishVizPage(context.Background(), id, PublishOptions{Consent: true})
	if err != ErrNoCurrentRun {
		t.Fatalf("err = %v, want ErrNoCurrentRun", err)
	}
}

func TestPublishVizPageFailureRecorded(t *testing.T) {
	id := publishTestPage(t)
	store := useFakeTokenStore(t)
	store.Set(SettingOnlineToken, "yql_test")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		io.WriteString(w, `{"error":{"code":"bundle_mismatch","message":"hash mismatch"}}`)
	}))
	defer srv.Close()
	if err := SetOnlineBaseURL(srv.URL); err != nil {
		t.Fatalf("base url: %v", err)
	}

	_, err := PublishVizPage(context.Background(), id, PublishOptions{Consent: true})
	if !IsOnlineCode(err, OnlineErrBundleMismatch) {
		t.Fatalf("err = %v, want bundle_mismatch", err)
	}
	rec, gerr := GetLatestVizPagePublication(id)
	if gerr != nil || rec == nil || rec.Status != "failed" {
		t.Fatalf("publication = %+v err=%v", rec, gerr)
	}
}

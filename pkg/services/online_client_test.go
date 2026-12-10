package services

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestOnlineClientMe(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/me" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer yql_test" {
			t.Errorf("auth = %q", got)
		}
		if !strings.HasPrefix(r.Header.Get("User-Agent"), "YourQL/") {
			t.Errorf("user-agent = %q", r.Header.Get("User-Agent"))
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":"u1","email":"a@b.c","name":"A","organization":{"id":"o1","name":"Org","slug":"org"},"role":"owner","scopes":["vizpages:publish"]}`)
	}))
	defer srv.Close()

	c := NewOnlineClient(srv.URL, "yql_test")
	acct, err := c.Me(context.Background())
	if err != nil {
		t.Fatalf("me: %v", err)
	}
	if acct.Email != "a@b.c" || acct.Organization.Slug != "org" || len(acct.Scopes) != 1 {
		t.Fatalf("acct = %+v", acct)
	}
}

func TestOnlineClientMeTolerantOfNumericIDs(t *testing.T) {
	// YourQL Online returns integer PKs; the client must not choke on them.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":1,"email":"a@b.c","name":"A","organization":{"id":7,"name":"Org","slug":"org"},"role":"owner","scopes":["vizpages:publish"]}`)
	}))
	defer srv.Close()

	acct, err := NewOnlineClient(srv.URL, "yql_test").Me(context.Background())
	if err != nil {
		t.Fatalf("me: %v", err)
	}
	if acct.Email != "a@b.c" || acct.Organization.Slug != "org" || string(acct.Organization.ID) != "7" {
		t.Fatalf("acct = %+v", acct)
	}
}

func TestOnlineClientUnauthenticated(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"error":{"code":"unauthenticated","message":"bad token"}}`)
	}))
	defer srv.Close()

	_, err := NewOnlineClient(srv.URL, "yql_bad").Me(context.Background())
	if err == nil {
		t.Fatal("expected error")
	}
	if !IsOnlineCode(err, OnlineErrUnauthenticated) {
		t.Fatalf("err = %v, want unauthenticated", err)
	}
}

func TestOnlineClientForbidden(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		io.WriteString(w, `{"error":{"code":"forbidden","message":"missing scope"}}`)
	}))
	defer srv.Close()

	_, err := NewOnlineClient(srv.URL, "yql_test").Me(context.Background())
	if !IsOnlineCode(err, OnlineErrForbidden) {
		t.Fatalf("err = %v, want forbidden", err)
	}
}

func TestOnlineClientPublishBundle(t *testing.T) {
	var gotIdem string
	var gotField []byte
	var gotFilename string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/vizpages" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		gotIdem = r.Header.Get("Idempotency-Key")
		if err := r.ParseMultipartForm(64 << 20); err != nil {
			t.Errorf("parse multipart: %v", err)
		}
		f, hdr, err := r.FormFile("bundle")
		if err != nil {
			t.Errorf("form file: %v", err)
		} else {
			gotFilename = hdr.Filename
			gotField, _ = io.ReadAll(f)
		}
		w.WriteHeader(http.StatusCreated)
		// Canonical pageDTO shape (SEND_VIZ_PAGES_ONLINE.md §9).
		io.WriteString(w, `{"remote_id":"vp_1","remote_url":"https://viz.example/p/abc","status":"published","bundle_hash":"sha256:x"}`)
	}))
	defer srv.Close()

	res, err := NewOnlineClient(srv.URL, "yql_test").PublishBundle(context.Background(), "sha256:abc", "revenue.zip", "", []byte("ZIPDATA"))
	if err != nil {
		t.Fatalf("publish: %v", err)
	}
	if res.RemoteID != "vp_1" || res.RemoteURL != "https://viz.example/p/abc" || res.Status != "created" {
		t.Fatalf("res = %+v", res)
	}
	if gotIdem != "sha256:abc" {
		t.Fatalf("Idempotency-Key = %q", gotIdem)
	}
	if gotFilename != "revenue.zip" || string(gotField) != "ZIPDATA" {
		t.Fatalf("field filename=%q data=%q", gotFilename, gotField)
	}
}

func TestOnlineClientPublishBundleSendsOrganization(t *testing.T) {
	var gotOrg string
	var orgPresent bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(64 << 20); err != nil {
			t.Errorf("parse multipart: %v", err)
		}
		_, orgPresent = r.MultipartForm.Value["organization_id"]
		gotOrg = r.FormValue("organization_id")
		w.WriteHeader(http.StatusCreated)
		io.WriteString(w, `{"remote_id":"vp_1","remote_url":"https://viz.example/p/globex/abc"}`)
	}))
	defer srv.Close()

	// A named org is sent verbatim as the opaque organization_id field (R12).
	if _, err := NewOnlineClient(srv.URL, "yql_test").PublishBundle(context.Background(), "sha256:abc", "r.zip", "org_7", []byte("x")); err != nil {
		t.Fatalf("publish: %v", err)
	}
	if !orgPresent || gotOrg != "org_7" {
		t.Fatalf("organization_id present=%v value=%q, want org_7", orgPresent, gotOrg)
	}

	// An empty org omits the field entirely, preserving the active-org fallback.
	gotOrg, orgPresent = "", false
	if _, err := NewOnlineClient(srv.URL, "yql_test").PublishBundle(context.Background(), "sha256:abc", "r.zip", "", []byte("x")); err != nil {
		t.Fatalf("publish (no org): %v", err)
	}
	if orgPresent || gotOrg != "" {
		t.Fatalf("organization_id present=%v value=%q, want omitted", orgPresent, gotOrg)
	}
}

func TestOnlineClientMeOrganizations(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":"u1","email":"a@b.c","name":"A","organization":{"id":"o1","name":"Acme","slug":"acme","publisher":true},"organizations":[{"id":"o1","name":"Acme","slug":"acme","role":"admin","is_personal":false,"publisher":true},{"id":"o2","name":"Personal","slug":"personal-x","role":"admin","is_personal":true,"publisher":true}],"role":"admin","scopes":["vizpages:publish"]}`)
	}))
	defer srv.Close()

	acct, err := NewOnlineClient(srv.URL, "yql_test").Me(context.Background())
	if err != nil {
		t.Fatalf("me: %v", err)
	}
	if len(acct.Organizations) != 2 {
		t.Fatalf("organizations = %d, want 2", len(acct.Organizations))
	}
	if !acct.Organization.Publisher {
		t.Fatalf("active org publisher = false, want true")
	}
	if org := acct.Organizations[1]; org.ID != "o2" || !org.IsPersonal || !org.Publisher || org.Role != "admin" {
		t.Fatalf("org[1] = %+v", org)
	}
}

func TestOnlineClientPublishBundleNoOp200(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		io.WriteString(w, `{"remote_id":"vp_1","remote_url":"https://viz.example/p/abc","status":"published"}`)
	}))
	defer srv.Close()

	res, err := NewOnlineClient(srv.URL, "yql_test").PublishBundle(context.Background(), "sha256:abc", "r.zip", "", []byte("x"))
	if err != nil {
		t.Fatalf("publish: %v", err)
	}
	if res.Status != "updated" {
		t.Fatalf("status = %q, want updated", res.Status)
	}
}

// TestOnlineClientPublishBundleLegacyShape covers the tolerant id/url fallback
// for early-draft responses.
func TestOnlineClientPublishBundleLegacyShape(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		io.WriteString(w, `{"id":"vp_9","url":"https://viz.example/p/legacy"}`)
	}))
	defer srv.Close()

	res, err := NewOnlineClient(srv.URL, "yql_test").PublishBundle(context.Background(), "sha256:abc", "r.zip", "", []byte("x"))
	if err != nil {
		t.Fatalf("publish: %v", err)
	}
	if res.RemoteID != "vp_9" || res.RemoteURL != "https://viz.example/p/legacy" {
		t.Fatalf("res = %+v", res)
	}
}

// TestOnlineClientPublishBundleNoID guards against the old `%v`-on-nil bug that
// yielded the literal "<nil>" remote id.
func TestOnlineClientPublishBundleNoID(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		io.WriteString(w, `{"remote_url":"https://viz.example/p/x"}`)
	}))
	defer srv.Close()

	res, err := NewOnlineClient(srv.URL, "yql_test").PublishBundle(context.Background(), "sha256:abc", "r.zip", "", []byte("x"))
	if err != nil {
		t.Fatalf("publish: %v", err)
	}
	if res.RemoteID != "" {
		t.Fatalf("remote_id = %q, want empty (must not be the literal <nil>)", res.RemoteID)
	}
}

func TestOnlineClientRetriesTransient(t *testing.T) {
	old := llmBaseBackoff
	llmBaseBackoff = time.Millisecond
	defer func() { llmBaseBackoff = old }()

	var attempts int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&attempts, 1) < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			io.WriteString(w, `{"error":{"code":"server_error","message":"try later"}}`)
			return
		}
		w.WriteHeader(http.StatusOK)
		io.WriteString(w, `{"id":"u1","email":"a@b.c"}`)
	}))
	defer srv.Close()

	acct, err := NewOnlineClient(srv.URL, "yql_test").Me(context.Background())
	if err != nil {
		t.Fatalf("me: %v", err)
	}
	if acct.Email != "a@b.c" || atomic.LoadInt32(&attempts) != 3 {
		t.Fatalf("attempts=%d acct=%+v", attempts, acct)
	}
}

func TestOnlineClientDoesNotRetry4xx(t *testing.T) {
	var attempts int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&attempts, 1)
		w.WriteHeader(http.StatusConflict)
		io.WriteString(w, `{"error":{"code":"bundle_mismatch","message":"hash mismatch"}}`)
	}))
	defer srv.Close()

	_, err := NewOnlineClient(srv.URL, "yql_test").PublishBundle(context.Background(), "sha256:abc", "r.zip", "", []byte("x"))
	if !IsOnlineCode(err, OnlineErrBundleMismatch) {
		t.Fatalf("err = %v, want bundle_mismatch", err)
	}
	if atomic.LoadInt32(&attempts) != 1 {
		t.Fatalf("attempts = %d, want 1 (4xx must not retry)", attempts)
	}
}

func TestParseOnlineError(t *testing.T) {
	e := parseOnlineError(409, []byte(`{"error":{"code":"bundle_mismatch","message":"hash mismatch"}}`))
	if e.Code != OnlineErrBundleMismatch || e.Message != "hash mismatch" {
		t.Fatalf("e = %+v", e)
	}
	e2 := parseOnlineError(500, []byte("boom"))
	if e2.Code != OnlineErrServer || e2.Message != "boom" {
		t.Fatalf("e2 = %+v", e2)
	}
	e3 := parseOnlineError(422, []byte(`{"error":{"code":"bundle_incomplete","message":"missing document.html","details":{"member":"document.html"}}}`))
	if e3.Code != OnlineErrBundleIncomplete || e3.Details["member"] != "document.html" {
		t.Fatalf("e3 = %+v", e3)
	}
}

func TestValidateBaseURL(t *testing.T) {
	cases := []struct {
		in      string
		wantErr bool
	}{
		{"https://yourql.app", false},
		{"http://localhost:8745", false},
		{"http://127.0.0.1:3000", false},
		{"http://evil.example.com", true},
		{"ftp://yourql.app", true},
		{"", false},
		{"not a url", true},
	}
	for _, c := range cases {
		err := ValidateBaseURL(c.in)
		if (err != nil) != c.wantErr {
			t.Errorf("ValidateBaseURL(%q) err=%v wantErr=%v", c.in, err, c.wantErr)
		}
	}
}

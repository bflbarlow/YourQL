package services

import (
	"database/sql"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"YourQL/pkg/models"
)

// newDiagTestDB installs a fresh in-memory SQLite database (with the
// diagnostic_log table) as models.DB and enables the logger. The returned
// cleanup restores the previous state.
func newDiagTestDB(t *testing.T) (*sql.DB, func()) {
	t.Helper()
	prev := models.DB

	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`CREATE TABLE diagnostic_log (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		created_at TEXT NOT NULL DEFAULT '',
		category TEXT NOT NULL DEFAULT '',
		direction TEXT NOT NULL DEFAULT '',
		summary TEXT NOT NULL DEFAULT '',
		payload TEXT NOT NULL DEFAULT '',
		duration_ms INTEGER NOT NULL DEFAULT 0,
		error TEXT NOT NULL DEFAULT '',
		conversation_id INTEGER NOT NULL DEFAULT 0
	)`); err != nil {
		t.Fatalf("create table: %v", err)
	}
	models.DB = db
	diagEnabled.Store(true)
	ensureDiagWriter()

	return db, func() {
		diagEnabled.Store(false)
		models.DB = prev
		db.Close()
	}
}

func waitForDiagCount(t *testing.T, db *sql.DB, want int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		var n int
		if err := db.QueryRow("SELECT COUNT(*) FROM diagnostic_log").Scan(&n); err == nil && n >= want {
			return
		}
		if time.Now().After(deadline) {
			var n int
			_ = db.QueryRow("SELECT COUNT(*) FROM diagnostic_log").Scan(&n)
			t.Fatalf("timed out waiting for %d diagnostic rows (have %d)", want, n)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestDiagnosticLogRoundTrip(t *testing.T) {
	_, cleanup := newDiagTestDB(t)
	defer cleanup()

	DiagnosticLog(DiagCategoryLLM, "request", "POST /chat", `{"model":"x"}`, 12, "", 7)
	waitForDiagCount(t, models.DB, 1)

	dump, count, err := DiagnosticLogDump()
	if err != nil {
		t.Fatalf("dump: %v", err)
	}
	if count != 1 {
		t.Fatalf("expected 1 record, got %d", count)
	}
	if !strings.Contains(dump, "POST /chat") || !strings.Contains(dump, `{\"model\":\"x\"}`) {
		t.Fatalf("dump missing content: %s", dump)
	}

	if err := ClearDiagnosticLog(); err != nil {
		t.Fatalf("clear: %v", err)
	}
	if n, _ := DiagnosticLogCount(); n != 0 {
		t.Fatalf("expected 0 after clear, got %d", n)
	}
}

func TestDiagnosticLoggingDisabledIsNoop(t *testing.T) {
	prev := models.DB
	defer func() { models.DB = prev; diagEnabled.Store(false) }()
	models.DB = nil
	diagEnabled.Store(false)
	// Must not panic, block, or write anything.
	DiagnosticLog(DiagCategoryApp, "event", "summary", "payload", 0, "", 0)
}

func TestDiagTransportCapturesRequestAndResponse(t *testing.T) {
	_, cleanup := newDiagTestDB(t)
	defer cleanup()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	client := &http.Client{Transport: newDiagTransport(nil)}
	resp, err := client.Post(srv.URL, "application/json", strings.NewReader(`{"hello":"world"}`))
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	_, _ = io.ReadAll(resp.Body)
	resp.Body.Close()

	waitForDiagCount(t, models.DB, 2) // request + response

	dump, _, err := DiagnosticLogDump()
	if err != nil {
		t.Fatalf("dump: %v", err)
	}
	if !strings.Contains(dump, `{\"hello\":\"world\"}`) {
		t.Fatalf("request body not captured: %s", dump)
	}
	if !strings.Contains(dump, `{\"ok\":true}`) {
		t.Fatalf("response body not captured: %s", dump)
	}
}

func TestTruncateForDiag(t *testing.T) {
	if got := truncateForDiag("abc", 10); got != "abc" {
		t.Fatalf("short string changed: %q", got)
	}
	got := truncateForDiag("abcdef", 3)
	if !strings.HasPrefix(got, "abc") || !strings.Contains(got, "truncated") {
		t.Fatalf("unexpected truncation: %q", got)
	}
}

func TestRedactCredentialsForDiag(t *testing.T) {
	cases := []struct {
		name, in, secret string
	}{
		{"openai key", `{"api_key":"sk-proj-abcdefghijklmnop1234"}`, "sk-proj-abcdefghijklmnop1234"},
		{"yourql access token", `Authorization: Bearer yql_7f3k9qz2abcd_9m2secret`, "yql_7f3k9qz2abcd_9m2secret"},
		{"yourql refresh token", `refresh_token=yqr_2p8xq1zzzzzz_4n7secret`, "yqr_2p8xq1zzzzzz_4n7secret"},
		{"bearer header", `Authorization: Bearer abcdefghijklmnop`, "abcdefghijklmnop"},
		{"url query key", `https://api.example.com/v1?key=SUPERSECRET&model=x`, "SUPERSECRET"},
		{"google api key", `{"key":"AIzaSyA1234567890abcdefghijklmnopqrstu"}`, "AIzaSyA1234567890abcdefghijklmnopqrstu"},
		{"json password", `{"password":"hunter2xyz"}`, "hunter2xyz"},
	}
	for _, c := range cases {
		got := redactCredentialsForDiag(c.in)
		if strings.Contains(got, c.secret) {
			t.Errorf("%s: secret leaked: %q", c.name, got)
		}
		if !strings.Contains(got, "[REDACTED]") {
			t.Errorf("%s: expected [REDACTED], got %q", c.name, got)
		}
	}
}

func TestRedactPreservesOrdinaryData(t *testing.T) {
	// Ordinary data whose keys merely *contain* credential-ish substrings must
	// survive intact — the redactor matches exact key names, not substrings.
	in := `{"token_count":5,"monkey":"banana","hockey":"puck"}`
	got := redactCredentialsForDiag(in)
	for _, want := range []string{`"token_count":5`, `"monkey":"banana"`, `"hockey":"puck"`} {
		if !strings.Contains(got, want) {
			t.Errorf("ordinary data was altered: want %q in %q", want, got)
		}
	}
}

func TestRedactOAuthFormSecrets(t *testing.T) {
	// The OAuth token request body carries the authorization code and the PKCE
	// verifier as bare values (no yql_/yqr_ prefix), so the redactor must match
	// the form parameter names (YOURQL_ONLINE_LOCAL_LOGIN.md §9).
	in := "grant_type=authorization_code&code=ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789abc&code_verifier=dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk&client_id=yourql-desktop"
	got := redactCredentialsForDiag(in)
	if strings.Contains(got, "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789abc") {
		t.Errorf("authorization code leaked: %q", got)
	}
	if strings.Contains(got, "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk") {
		t.Errorf("code_verifier leaked: %q", got)
	}
	if !strings.Contains(got, "client_id=yourql-desktop") {
		t.Errorf("a non-secret form field was redacted: %q", got)
	}
}

func TestDiagTransportRedactsSecrets(t *testing.T) {
	_, cleanup := newDiagTestDB(t)
	defer cleanup()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	req, err := http.NewRequest("POST", srv.URL+"/v1/chat?key=URLSECRET", strings.NewReader(`{"prompt":"hi","api_key":"BODYSECRET123456"}`))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer HEADERSECRET12345")

	client := &http.Client{Transport: newDiagTransport(nil)}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("do: %v", err)
	}
	_, _ = io.ReadAll(resp.Body)
	resp.Body.Close()

	waitForDiagCount(t, models.DB, 2) // request + response

	dump, _, err := DiagnosticLogDump()
	if err != nil {
		t.Fatalf("dump: %v", err)
	}
	for _, secret := range []string{"URLSECRET", "BODYSECRET123456", "HEADERSECRET12345"} {
		if strings.Contains(dump, secret) {
			t.Errorf("secret %q leaked into diagnostic log: %s", secret, dump)
		}
	}
}

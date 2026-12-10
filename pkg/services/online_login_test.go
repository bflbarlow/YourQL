package services

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestPKCEChallengeVector(t *testing.T) {
	// RFC 7636 Appendix B test vector — the shared assertion for both sides.
	verifier := "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	want := "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"
	if got := codeChallengeS256(verifier); got != want {
		t.Fatalf("challenge = %q, want %q", got, want)
	}
}

func TestGenerateCodeVerifier(t *testing.T) {
	v, err := generateCodeVerifier()
	if err != nil {
		t.Fatal(err)
	}
	if len(v) != 43 {
		t.Fatalf("verifier length = %d, want 43", len(v))
	}
	if strings.Contains(v, "=") {
		t.Fatalf("verifier must be unpadded base64url: %q", v)
	}
}

func TestBuildAuthorizeURL(t *testing.T) {
	raw := buildAuthorizeURL("https://x.example/", "http://127.0.0.1:1234/callback", "st4te", "ch4ll")
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if u.Path != "/oauth/authorize" {
		t.Fatalf("path = %q", u.Path)
	}
	q := u.Query()
	if q.Get("client_id") != "yourql-desktop" || q.Get("response_type") != "code" ||
		q.Get("code_challenge_method") != "S256" || q.Get("state") != "st4te" ||
		q.Get("code_challenge") != "ch4ll" ||
		q.Get("redirect_uri") != "http://127.0.0.1:1234/callback" {
		t.Fatalf("query = %v", q)
	}
	if !strings.Contains(q.Get("scope"), "vizpages:publish") || !strings.Contains(q.Get("scope"), "account:read") {
		t.Fatalf("scope = %q", q.Get("scope"))
	}
}

func TestLoopbackCapturesCallback(t *testing.T) {
	ls, err := StartLoopback(context.Background())
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer ls.Close()

	resp, err := http.Get(ls.RedirectURI() + "?code=abc&state=xyz")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	resp.Body.Close()

	cb, err := ls.Wait(context.Background(), 2*time.Second)
	if err != nil {
		t.Fatalf("wait: %v", err)
	}
	if cb.Query.Get("code") != "abc" || cb.Query.Get("state") != "xyz" {
		t.Fatalf("query = %v", cb.Query)
	}
}

func TestLoopbackRejectsNonLoopbackHost(t *testing.T) {
	ls, err := StartLoopback(context.Background())
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer ls.Close()

	req, _ := http.NewRequest(http.MethodGet, ls.RedirectURI()+"?code=abc", nil)
	req.Host = "evil.example.com"
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
}

// TestStartOnlineSignInSuccess drives the whole PKCE flow against a fake Online:
// it captures the authorize URL (as the browser would), follows its redirect_uri
// back to the loopback, and asserts the code exchange + storage.
func TestStartOnlineSignInSuccess(t *testing.T) {
	setupVizPageTestDB(t)
	store := useFakeTokenStore(t)

	var mu sync.Mutex
	var gotVerifier string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth/token":
			_ = r.ParseForm()
			if r.Form.Get("grant_type") != "authorization_code" {
				t.Errorf("grant_type = %q", r.Form.Get("grant_type"))
			}
			if r.Form.Get("client_id") != onlineOAuthClientID {
				t.Errorf("client_id = %q", r.Form.Get("client_id"))
			}
			mu.Lock()
			gotVerifier = r.Form.Get("code_verifier")
			mu.Unlock()
			io.WriteString(w, `{"access_token":"yql_access","token_type":"Bearer","expires_in":3600,"refresh_token":"yqr_refresh","scope":"vizpages:publish account:read"}`)
		case "/api/v1/me":
			if got := r.Header.Get("Authorization"); got != "Bearer yql_access" {
				t.Errorf("authorization = %q", got)
			}
			io.WriteString(w, `{"id":1,"email":"a@b.c","name":"Ada","organization":{"id":2,"name":"Acme","slug":"acme"},"role":"owner","scopes":["vizpages:publish"]}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	SetForcedOnlineBaseURL(srv.URL)
	defer SetForcedOnlineBaseURL("")

	var authorizeURL string
	state, err := StartOnlineSignIn(context.Background(), func(u string) {
		authorizeURL = u
		au, _ := url.Parse(u)
		redirect := au.Query().Get("redirect_uri")
		go func() {
			resp, gerr := http.Get(redirect + "?code=testcode&state=" + url.QueryEscape(au.Query().Get("state")))
			if gerr == nil {
				resp.Body.Close()
			}
		}()
	})
	if err != nil {
		t.Fatalf("sign in: %v", err)
	}
	if !state.Connected || state.Email != "a@b.c" || state.Organization == nil || state.Organization.Slug != "acme" {
		t.Fatalf("state = %+v", state)
	}
	if store.m[SettingOnlineToken] != "yql_access" || store.m[SettingOnlineRefreshToken] != "yqr_refresh" {
		t.Fatalf("tokens not stored: %+v", store.m)
	}

	au, _ := url.Parse(authorizeURL)
	mu.Lock()
	verifier := gotVerifier
	mu.Unlock()
	if got, want := au.Query().Get("code_challenge"), codeChallengeS256(verifier); got != want {
		t.Fatalf("challenge %q != S256(verifier %q) = %q", got, verifier, want)
	}
}

func TestStartOnlineSignInStateMismatch(t *testing.T) {
	setupVizPageTestDB(t)
	useFakeTokenStore(t)
	SetForcedOnlineBaseURL("http://127.0.0.1:1")
	defer SetForcedOnlineBaseURL("")

	_, err := StartOnlineSignIn(context.Background(), func(u string) {
		au, _ := url.Parse(u)
		redirect := au.Query().Get("redirect_uri")
		go func() {
			resp, gerr := http.Get(redirect + "?code=testcode&state=tampered")
			if gerr == nil {
				resp.Body.Close()
			}
		}()
	})
	if err == nil || !strings.Contains(err.Error(), "state mismatch") {
		t.Fatalf("err = %v, want state mismatch", err)
	}
}

func TestDoAuthedOnlineRefreshesOn401(t *testing.T) {
	setupVizPageTestDB(t)
	store := useFakeTokenStore(t)
	_ = store.Set(SettingOnlineToken, "yql_expired")
	_ = store.Set(SettingOnlineRefreshToken, "yqr_refresh")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth/token":
			_ = r.ParseForm()
			if r.Form.Get("grant_type") != "refresh_token" {
				t.Errorf("grant_type = %q", r.Form.Get("grant_type"))
			}
			if r.Form.Get("refresh_token") != "yqr_refresh" {
				t.Errorf("refresh_token = %q", r.Form.Get("refresh_token"))
			}
			io.WriteString(w, `{"access_token":"yql_fresh","expires_in":3600,"refresh_token":"yqr_rotated"}`)
		case "/api/v1/me":
			if r.Header.Get("Authorization") == "Bearer yql_fresh" {
				io.WriteString(w, `{"id":1,"email":"a@b.c","name":"Ada","organization":{"id":2,"name":"Acme","slug":"acme"},"role":"owner","scopes":["vizpages:publish"]}`)
				return
			}
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, `{"error":{"code":"unauthenticated","message":"expired"}}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	SetForcedOnlineBaseURL(srv.URL)
	defer SetForcedOnlineBaseURL("")

	err := DoAuthedOnline(context.Background(), func(token string) error {
		_, e := NewOnlineClient(srv.URL, token).Me(context.Background())
		return e
	})
	if err != nil {
		t.Fatalf("DoAuthedOnline: %v", err)
	}
	if store.m[SettingOnlineToken] != "yql_fresh" || store.m[SettingOnlineRefreshToken] != "yqr_rotated" {
		t.Fatalf("tokens not rotated: %+v", store.m)
	}
}

func TestDoAuthedOnlinePasteToken401DoesNotRefresh(t *testing.T) {
	setupVizPageTestDB(t)
	store := useFakeTokenStore(t)
	_ = store.Set(SettingOnlineToken, "yql_pasted") // no refresh token

	var tokenCalls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oauth/token" {
			tokenCalls++
		}
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"error":{"code":"unauthenticated","message":"bad"}}`)
	}))
	defer srv.Close()
	SetForcedOnlineBaseURL(srv.URL)
	defer SetForcedOnlineBaseURL("")

	err := DoAuthedOnline(context.Background(), func(token string) error {
		_, e := NewOnlineClient(srv.URL, token).Me(context.Background())
		return e
	})
	if !IsOnlineCode(err, OnlineErrUnauthenticated) {
		t.Fatalf("err = %v, want unauthenticated", err)
	}
	if tokenCalls != 0 {
		t.Fatalf("/oauth/token called %d times; a paste-only install must not refresh", tokenCalls)
	}
}

func TestRefreshRejectedAsInvalidGrantClearsTokens(t *testing.T) {
	setupVizPageTestDB(t)
	store := useFakeTokenStore(t)
	_ = store.Set(SettingOnlineToken, "yql_expired")
	_ = store.Set(SettingOnlineRefreshToken, "yqr_revoked")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oauth/token" {
			w.WriteHeader(http.StatusBadRequest)
			io.WriteString(w, `{"error":"invalid_grant","error_description":"refresh token reuse"}`)
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"error":{"code":"unauthenticated","message":"expired"}}`)
	}))
	defer srv.Close()
	SetForcedOnlineBaseURL(srv.URL)
	defer SetForcedOnlineBaseURL("")

	err := DoAuthedOnline(context.Background(), func(token string) error {
		_, e := NewOnlineClient(srv.URL, token).Me(context.Background())
		return e
	})
	if err == nil {
		t.Fatal("expected an error from a rejected refresh")
	}
	if store.m[SettingOnlineToken] != "" || store.m[SettingOnlineRefreshToken] != "" {
		t.Fatalf("credentials not cleared after invalid_grant: %+v", store.m)
	}
}

func TestOAuthTokenMapsInvalidGrant(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/oauth/token" {
			t.Errorf("path = %s", r.URL.Path)
		}
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, `{"error":"invalid_grant","error_description":"refresh token reused"}`)
	}))
	defer srv.Close()

	_, err := NewOnlineClient(srv.URL, "").OAuthToken(context.Background(), url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {"yqr_x"},
	})
	if !IsOnlineCode(err, OnlineErrUnauthenticated) {
		t.Fatalf("err = %v, want unauthenticated", err)
	}
}

func TestOAuthTokenSuccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/oauth/token" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if ct := r.Header.Get("Content-Type"); ct != "application/x-www-form-urlencoded" {
			t.Errorf("content-type = %q", ct)
		}
		_ = r.ParseForm()
		if r.Form.Get("code") != "abc" {
			t.Errorf("code = %q", r.Form.Get("code"))
		}
		io.WriteString(w, `{"access_token":"yql_a","token_type":"Bearer","expires_in":3600,"refresh_token":"yqr_r","scope":"vizpages:publish"}`)
	}))
	defer srv.Close()

	tok, err := NewOnlineClient(srv.URL, "").OAuthToken(context.Background(), url.Values{
		"grant_type": {"authorization_code"},
		"code":       {"abc"},
	})
	if err != nil {
		t.Fatalf("token: %v", err)
	}
	if tok.AccessToken != "yql_a" || tok.RefreshToken != "yqr_r" || tok.ExpiresIn != 3600 {
		t.Fatalf("tok = %+v", tok)
	}
	if tok.ExpiresAt().IsZero() {
		t.Fatal("ExpiresAt() is zero")
	}
}

func TestOAuthRevoke(t *testing.T) {
	var gotToken, gotHint string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/oauth/revoke" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_ = r.ParseForm()
		gotToken = r.Form.Get("token")
		gotHint = r.Form.Get("token_type_hint")
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	if err := NewOnlineClient(srv.URL, "").OAuthRevoke(context.Background(), "yqr_abc", "refresh_token"); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if gotToken != "yqr_abc" || gotHint != "refresh_token" {
		t.Fatalf("token=%q hint=%q", gotToken, gotHint)
	}
}

// TestLoopbackWaitUnblocksOnCancel is the regression guard for the bug where a
// cancelled sign-in left StartOnlineSignIn parked in Wait until the 10-minute
// timeout: the sign-in guard stayed set, so retries reported "a sign-in is
// already in progress". Cancelling the context must unblock Wait promptly.
func TestLoopbackWaitUnblocksOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	ls, err := StartLoopback(ctx)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer ls.Close()

	cancel()

	start := time.Now()
	if _, err := ls.Wait(ctx, 10*time.Second); err == nil {
		t.Fatal("expected a cancellation error, got nil")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("Wait blocked %v after cancel; it must return promptly", elapsed)
	}
}

// TestStartOnlineSignInCancelReleasesGuard asserts that cancelling a sign-in
// releases the in-flight guard, so a subsequent attempt is not rejected with
// "a sign-in is already in progress".
func TestStartOnlineSignInCancelReleasesGuard(t *testing.T) {
	setupVizPageTestDB(t)
	useFakeTokenStore(t)
	SetForcedOnlineBaseURL("http://127.0.0.1:1")
	defer SetForcedOnlineBaseURL("")

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		// openBrowser is a no-op: the loopback never receives a redirect.
		_, err := StartOnlineSignIn(ctx, func(string) {})
		done <- err
	}()

	// Wait until this attempt owns the guard, then cancel it.
	deadline := time.Now().Add(2 * time.Second)
	for {
		signInMu.Lock()
		busy := signInCancel != nil
		signInMu.Unlock()
		if busy {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("sign-in never registered its guard")
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()

	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "cancelled") {
			t.Fatalf("err = %v, want a cancellation", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("StartOnlineSignIn did not return after cancel; Wait is not observing ctx")
	}

	// The guard must be released now. Drive a second call with an already-done
	// ctx so it returns immediately (rather than blocking) and confirm it is not
	// rejected as "already in progress".
	cctx, ccancel := context.WithCancel(context.Background())
	ccancel()
	if _, err := StartOnlineSignIn(cctx, func(string) {}); err != nil && strings.Contains(err.Error(), "already in progress") {
		t.Fatalf("guard not released after cancel: %v", err)
	}
}

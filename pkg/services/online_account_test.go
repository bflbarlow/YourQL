package services

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fakeTokenStore is an in-memory TokenStore for tests (no keychain/DB).
type fakeTokenStore struct{ m map[string]string }

func newFakeTokenStore() *fakeTokenStore               { return &fakeTokenStore{m: map[string]string{}} }
func (f *fakeTokenStore) Get(k string) (string, error) { return f.m[k], nil }
func (f *fakeTokenStore) Set(k, v string) error        { f.m[k] = v; return nil }
func (f *fakeTokenStore) Delete(k string) error        { delete(f.m, k); return nil }

func useFakeTokenStore(t *testing.T) *fakeTokenStore {
	t.Helper()
	s := newFakeTokenStore()
	SetOnlineTokenStore(s)
	t.Cleanup(func() { SetOnlineTokenStore(nil) })
	return s
}

func meServer(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/me" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer yql_test" {
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, `{"error":{"code":"unauthenticated","message":"bad"}}`)
			return
		}
		io.WriteString(w, `{"id":"u1","email":"a@b.c","name":"Ada","organization":{"id":"o1","name":"Acme","slug":"acme"},"role":"owner","scopes":["vizpages:publish","account:read"]}`)
	}))
}

func TestVerifyOnlineTokenAndSignOut(t *testing.T) {
	setupVizPageTestDB(t)
	srv := meServer(t)
	defer srv.Close()
	store := useFakeTokenStore(t)
	if err := SetOnlineBaseURL(srv.URL); err != nil {
		t.Fatalf("base url: %v", err)
	}

	state, err := VerifyOnlineToken(context.Background(), "yql_test")
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if !state.Connected || state.Email != "a@b.c" || state.Organization == nil || state.Organization.Slug != "acme" {
		t.Fatalf("state = %+v", state)
	}
	if store.m[SettingOnlineToken] != "yql_test" {
		t.Fatalf("token not stored: %+v", store.m)
	}

	acct, err := GetOnlineAccount()
	if err != nil {
		t.Fatalf("get account: %v", err)
	}
	if !acct.Connected || acct.Email != "a@b.c" {
		t.Fatalf("acct = %+v", acct)
	}

	if err := SignOutOnline(); err != nil {
		t.Fatalf("sign out: %v", err)
	}
	if store.m[SettingOnlineToken] != "" {
		t.Fatalf("token still stored after sign-out: %+v", store.m)
	}
	acct2, _ := GetOnlineAccount()
	if acct2.Connected {
		t.Fatalf("still connected after sign-out: %+v", acct2)
	}
}

func TestVerifyOnlineTokenRejected(t *testing.T) {
	setupVizPageTestDB(t)
	srv := meServer(t)
	defer srv.Close()
	useFakeTokenStore(t)
	if err := SetOnlineBaseURL(srv.URL); err != nil {
		t.Fatalf("base url: %v", err)
	}

	_, err := VerifyOnlineToken(context.Background(), "yql_wrong")
	if !IsOnlineCode(err, OnlineErrUnauthenticated) {
		t.Fatalf("err = %v, want unauthenticated", err)
	}
}

func TestForcedOnlineBaseURLWins(t *testing.T) {
	// The forced override must win without touching app_settings (no DB needed),
	// so a dev build pointed at a local server is deterministic.
	SetForcedOnlineBaseURL("http://127.0.0.1:8000/")
	t.Cleanup(func() { SetForcedOnlineBaseURL("") })
	if got := GetOnlineBaseURL(); got != "http://127.0.0.1:8000" {
		t.Fatalf("GetOnlineBaseURL() = %q, want http://127.0.0.1:8000", got)
	}
	SetForcedOnlineBaseURL("")
	if got := GetOnlineBaseURL(); got == "http://127.0.0.1:8000" {
		t.Fatalf("forced URL not cleared, got %q", got)
	}
}

func TestSetOnlineKeychainEnabledDisablesKeychain(t *testing.T) {
	setupVizPageTestDB(t)
	fake := useFakeTokenStore(t)
	_ = fake.Set(SettingOnlineToken, "yql_secret")

	if !OnlineKeychainEnabled() {
		t.Fatal("keychain should default to enabled")
	}
	if err := SetOnlineKeychainEnabled(false); err != nil {
		t.Fatalf("disable: %v", err)
	}
	if OnlineKeychainEnabled() {
		t.Fatal("still enabled after opt-out")
	}
	if v, _ := GetAppSetting(SettingOnlineToken); v != "yql_secret" {
		t.Fatalf("token not migrated to app_settings: %q", v)
	}
	// The active store must now read the token from app_settings (no keychain).
	got, err := GetOnlineToken()
	if err != nil || got != "yql_secret" {
		t.Fatalf("GetOnlineToken = %q, %v", got, err)
	}
}

func TestGetOnlineAccountNeverReturnsToken(t *testing.T) {
	setupVizPageTestDB(t)
	srv := meServer(t)
	defer srv.Close()
	useFakeTokenStore(t)
	if err := SetOnlineBaseURL(srv.URL); err != nil {
		t.Fatalf("base url: %v", err)
	}
	if _, err := VerifyOnlineToken(context.Background(), "yql_test"); err != nil {
		t.Fatalf("verify: %v", err)
	}
	acct, _ := GetOnlineAccount()
	// The state struct has no token field at all; assert the raw cache string
	// does not contain the token either.
	raw, _ := GetAppSetting(SettingOnlineAccount)
	if strings.Contains(raw, "yql_test") {
		t.Fatalf("account cache leaked the token: %s", raw)
	}
	_ = acct
}

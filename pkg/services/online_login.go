package services

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Interactive sign-in (OAuth 2.0 Authorization Code + PKCE, loopback redirect)
// per YOURQL_ONLINE_LOCAL_LOGIN.md. The access token this mints is an ordinary
// yql_... row in the same api_tokens table as a pasted token, so nothing else
// in the app changes. Token-paste remains supported and unaffected.

// onlineOAuthClientID is the public desktop client registered with YourQL
// Online (YOURQL_ONLINE_LOCAL_LOGIN.md §5/§11). Not a secret.
const onlineOAuthClientID = "yourql-desktop"

// onlineOAuthScopes is the smallest scope set the desktop needs (agreement §2.1).
const onlineOAuthScopes = "vizpages:publish vizpages:read account:read"

// signInTimeout bounds how long the desktop waits for the browser redirect.
const signInTimeout = 10 * time.Minute

var (
	signInMu     sync.Mutex
	signInCancel context.CancelFunc

	refreshMu       sync.Mutex
	refreshInFlight *refreshResult
)

type refreshResult struct {
	done chan struct{}
	err  error
}

// ---- PKCE (RFC 7636) ----

// generateCodeVerifier returns a 43-char base64url verifier (32 random bytes),
// within the RFC's 43–128 range.
func generateCodeVerifier() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// codeChallengeS256 computes the S256 challenge for a verifier.
func codeChallengeS256(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// randomState returns a 32-byte base64url CSRF state.
func randomState() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// buildAuthorizeURL assembles the GET /oauth/authorize URL the browser opens.
func buildAuthorizeURL(baseURL, redirectURI, state, challenge string) string {
	q := url.Values{
		"response_type":         {"code"},
		"client_id":             {onlineOAuthClientID},
		"redirect_uri":          {redirectURI},
		"scope":                 {onlineOAuthScopes},
		"state":                 {state},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
	}
	return strings.TrimRight(baseURL, "/") + "/oauth/authorize?" + q.Encode()
}

// StartOnlineSignIn runs the interactive PKCE flow to completion: it opens the
// system browser (via openBrowser), waits for the loopback redirect, verifies
// state, exchanges the code for tokens, stores them, and caches the account
// profile. It blocks until done, cancelled (CancelOnlineSignIn), or ctx is done.
func StartOnlineSignIn(ctx context.Context, openBrowser func(authURL string)) (*OnlineAccountState, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	signInMu.Lock()
	if signInCancel != nil {
		signInMu.Unlock()
		return nil, fmt.Errorf("a sign-in is already in progress")
	}
	signInCancel = cancel
	signInMu.Unlock()
	defer func() {
		signInMu.Lock()
		signInCancel = nil
		signInMu.Unlock()
	}()

	verifier, err := generateCodeVerifier()
	if err != nil {
		return nil, fmt.Errorf("sign-in: %w", err)
	}
	state, err := randomState()
	if err != nil {
		return nil, fmt.Errorf("sign-in: %w", err)
	}

	ls, err := StartLoopback(ctx)
	if err != nil {
		return nil, err
	}
	defer ls.Close()

	authURL := buildAuthorizeURL(GetOnlineBaseURL(), ls.RedirectURI(), state, codeChallengeS256(verifier))
	openBrowser(authURL)

	cb, err := ls.Wait(ctx, signInTimeout)
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("sign-in cancelled")
		}
		return nil, err
	}

	q := cb.Query
	if q.Get("state") != state {
		return nil, fmt.Errorf("sign-in failed: state mismatch (possible CSRF)")
	}
	if e := q.Get("error"); e != "" {
		desc := q.Get("error_description")
		if desc == "" {
			desc = e
		}
		return nil, fmt.Errorf("sign-in: %s", desc)
	}
	code := q.Get("code")
	if code == "" {
		return nil, fmt.Errorf("sign-in failed: no authorization code returned")
	}

	client := NewOnlineClient(GetOnlineBaseURL(), "")
	tok, err := client.OAuthToken(ctx, url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {ls.RedirectURI()},
		"client_id":     {onlineOAuthClientID},
		"code_verifier": {verifier},
	})
	if err != nil {
		return nil, err
	}
	return storeOAuthTokens(ctx, tok)
}

// CancelOnlineSignIn aborts an in-progress sign-in, if any.
func CancelOnlineSignIn() {
	signInMu.Lock()
	cancel := signInCancel
	signInMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// ---- token persistence ----

func getOnlineRefreshToken() (string, error) {
	return tokenStore().Get(SettingOnlineRefreshToken)
}

func storeOnlineRefreshToken(token string) error {
	return tokenStore().Set(SettingOnlineRefreshToken, token)
}

// getOnlineTokenExpiry returns the stored access-token expiry (zero if unset).
func getOnlineTokenExpiry() time.Time {
	v, err := GetAppSetting(SettingOnlineTokenExpiry)
	if err != nil || strings.TrimSpace(v) == "" {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339, v)
	if err != nil {
		return time.Time{}
	}
	return t
}

func storeOnlineTokenExpiry(t time.Time) error {
	if t.IsZero() {
		return SetAppSetting(SettingOnlineTokenExpiry, "")
	}
	return SetAppSetting(SettingOnlineTokenExpiry, t.UTC().Format(time.RFC3339))
}

// storeOAuthTokens persists a token response (access + rotating refresh +
// expiry) and refreshes the cached account profile from /api/v1/me.
func storeOAuthTokens(ctx context.Context, tok *TokenResponse) (*OnlineAccountState, error) {
	if strings.TrimSpace(tok.AccessToken) == "" {
		return nil, fmt.Errorf("sign-in failed: the server returned no access token")
	}
	if err := storeOnlineToken(tok.AccessToken); err != nil {
		return nil, err
	}
	if strings.TrimSpace(tok.RefreshToken) != "" {
		if err := storeOnlineRefreshToken(tok.RefreshToken); err != nil {
			return nil, err
		}
	}
	if err := storeOnlineTokenExpiry(tok.ExpiresAt()); err != nil {
		return nil, err
	}
	acct, err := NewOnlineClient(GetOnlineBaseURL(), tok.AccessToken).Me(ctx)
	if err != nil {
		return nil, err
	}
	state := accountToState(acct)
	if err := storeOnlineAccount(state); err != nil {
		return nil, err
	}
	return state, nil
}

// refreshOnlineToken exchanges the stored refresh token for a new access token
// (and a rotated refresh token). It does not clear anything on failure; the
// caller decides.
func refreshOnlineToken(ctx context.Context) error {
	refresh, err := getOnlineRefreshToken()
	if err != nil {
		return err
	}
	if strings.TrimSpace(refresh) == "" {
		return fmt.Errorf("no refresh token — sign in again")
	}
	client := NewOnlineClient(GetOnlineBaseURL(), "")
	tok, err := client.OAuthToken(ctx, url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {refresh},
		"client_id":     {onlineOAuthClientID},
	})
	if err != nil {
		return err
	}
	_, err = storeOAuthTokens(ctx, tok)
	return err
}

// refreshOnlineTokenSingleFlight coalesces concurrent refreshes into one, so a
// burst of 401s does not fire N refresh calls (and N rotations).
func refreshOnlineTokenSingleFlight(ctx context.Context) error {
	refreshMu.Lock()
	if r := refreshInFlight; r != nil {
		refreshMu.Unlock()
		select {
		case <-r.done:
			return r.err
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	r := &refreshResult{done: make(chan struct{})}
	refreshInFlight = r
	refreshMu.Unlock()

	r.err = refreshOnlineToken(ctx)

	refreshMu.Lock()
	refreshInFlight = nil
	refreshMu.Unlock()
	close(r.done)
	return r.err
}

// DoAuthedOnline runs fn with a valid access token, refreshing proactively when
// the token is near expiry and once reactively on a 401. When a refresh is
// rejected as unauthenticated the stored credentials are cleared (the user must
// sign in again); a transient refresh failure is surfaced without clearing.
func DoAuthedOnline(ctx context.Context, fn func(token string) error) error {
	token, err := GetOnlineToken()
	if err != nil {
		return err
	}
	if strings.TrimSpace(token) == "" {
		return ErrNotConnected
	}

	// Proactive: refresh first if we hold a refresh token and the access token is
	// within 60s of expiry.
	if exp := getOnlineTokenExpiry(); !exp.IsZero() && time.Until(exp) < 60*time.Second {
		if r, _ := getOnlineRefreshToken(); strings.TrimSpace(r) != "" {
			if rerr := refreshOnlineTokenSingleFlight(ctx); rerr != nil {
				if IsOnlineCode(rerr, OnlineErrUnauthenticated) {
					_ = ClearOnlineToken()
					return ErrNotConnected
				}
				return rerr
			}
			if token, err = GetOnlineToken(); err != nil {
				return err
			}
		}
	}

	err = fn(token)
	if err == nil || !IsOnlineCode(err, OnlineErrUnauthenticated) {
		return err
	}

	// Reactive: a 401 with no refresh token means the pasted token is bad/revoked.
	if r, _ := getOnlineRefreshToken(); strings.TrimSpace(r) == "" {
		return err
	}
	if rerr := refreshOnlineTokenSingleFlight(ctx); rerr != nil {
		if IsOnlineCode(rerr, OnlineErrUnauthenticated) {
			_ = ClearOnlineToken()
		}
		return rerr
	}
	if token, err = GetOnlineToken(); err != nil {
		return err
	}
	return fn(token)
}

// RevokeOnlineTokens best-effort revokes the stored refresh token server-side.
func RevokeOnlineTokens(ctx context.Context) error {
	refresh, err := getOnlineRefreshToken()
	if err != nil || strings.TrimSpace(refresh) == "" {
		return nil
	}
	client := NewOnlineClient(GetOnlineBaseURL(), "")
	return client.OAuthRevoke(ctx, refresh, "refresh_token")
}

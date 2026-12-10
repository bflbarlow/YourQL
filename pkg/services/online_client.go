package services

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"runtime"
	"strings"
	"time"
)

// DefaultOnlineBaseURL is the hosted YourQL Online endpoint. It can be pinned
// at build time via SetDefaultOnlineBaseURL (ldflags from main) or overridden
// per-user with the yourql_web_url setting for self-hosting.
const DefaultOnlineBaseURL = "https://yourql.app"

// defaultOnlineBaseURL is a var so a build can pin the hosted host without
// editing services (see SetDefaultOnlineBaseURL).
var defaultOnlineBaseURL = DefaultOnlineBaseURL

// SetDefaultOnlineBaseURL overrides the built-in hosted endpoint. An empty
// value is ignored so a build that does not set the ldflag keeps the default.
func SetDefaultOnlineBaseURL(raw string) {
	if strings.TrimSpace(raw) != "" {
		defaultOnlineBaseURL = strings.TrimRight(strings.TrimSpace(raw), "/")
	}
}

// onlineMaxAttempts bounds transient retries (5xx / 429 / network). 4xx is
// never retried — including 401, which means the token is bad/revoked.
const onlineMaxAttempts = 3

// OnlineErrorCode is a small, string-matching-free taxonomy mirroring the
// Online error envelope (agreement §2.8). The UI reacts to the code, never the
// message text.
type OnlineErrorCode string

const (
	OnlineErrUnauthenticated    OnlineErrorCode = "unauthenticated"
	OnlineErrForbidden          OnlineErrorCode = "forbidden"
	OnlineErrNotFound           OnlineErrorCode = "not_found"
	OnlineErrConflict           OnlineErrorCode = "conflict"
	OnlineErrBundleMismatch     OnlineErrorCode = "bundle_mismatch"
	OnlineErrDataSourceUnmapped OnlineErrorCode = "data_source_unmapped"
	OnlineErrPayloadTooLarge    OnlineErrorCode = "payload_too_large"
	OnlineErrValidationFailed   OnlineErrorCode = "validation_failed"
	OnlineErrBundleInvalid      OnlineErrorCode = "bundle_invalid"
	OnlineErrBundleIncomplete   OnlineErrorCode = "bundle_incomplete"
	OnlineErrSecretDetected     OnlineErrorCode = "secret_detected"
	OnlineErrUnsupportedSchema  OnlineErrorCode = "unsupported_schema"
	OnlineErrRateLimited        OnlineErrorCode = "rate_limited"
	OnlineErrServer             OnlineErrorCode = "server_error"
	OnlineErrNetwork            OnlineErrorCode = "network"
)

// OnlineError is the typed error returned by every online call. Callers switch
// on Code; Message is safe to show after sanitizeOnlineMessage.
type OnlineError struct {
	Code    OnlineErrorCode
	Status  int
	Message string
	Details map[string]any
}

func (e *OnlineError) Error() string {
	if e.Status > 0 {
		return fmt.Sprintf("YourQL Online: %s (%d): %s", e.Code, e.Status, e.Message)
	}
	return fmt.Sprintf("YourQL Online: %s: %s", e.Code, e.Message)
}

// IsOnlineCode reports whether err is an OnlineError with the given code.
func IsOnlineCode(err error, code OnlineErrorCode) bool {
	var oe *OnlineError
	if ok := asOnlineError(err, &oe); ok {
		return oe.Code == code
	}
	return false
}

func asOnlineError(err error, target **OnlineError) bool {
	for err != nil {
		if oe, ok := err.(*OnlineError); ok {
			*target = oe
			return true
		}
		u, ok := err.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		err = u.Unwrap()
	}
	return false
}

func codeForStatus(status int) OnlineErrorCode {
	switch status {
	case 401:
		return OnlineErrUnauthenticated
	case 403:
		return OnlineErrForbidden
	case 404:
		return OnlineErrNotFound
	case 409:
		return OnlineErrConflict
	case 413:
		return OnlineErrPayloadTooLarge
	case 422:
		return OnlineErrValidationFailed
	case 429:
		return OnlineErrRateLimited
	}
	if status >= 500 {
		return OnlineErrServer
	}
	return OnlineErrValidationFailed
}

// OnlineClient is the single HTTP client for all online calls (auth +
// publishing + future). One per request; cheap to construct.
type OnlineClient struct {
	BaseURL string
	HTTP    *http.Client
	Token   string
	UA      string
}

// NewOnlineClient builds a client for baseURL (empty → the configured hosted
// default) authenticated with token.
func NewOnlineClient(baseURL, token string) *OnlineClient {
	base := strings.TrimSpace(baseURL)
	if base == "" {
		base = defaultOnlineBaseURL
	}
	return &OnlineClient{
		BaseURL: strings.TrimRight(base, "/"),
		HTTP:    &http.Client{Timeout: 30 * time.Second},
		Token:   token,
		UA:      fmt.Sprintf("YourQL/%s (%s)", appVersion(), runtime.GOOS),
	}
}

// ValidateBaseURL enforces https (http is allowed only for localhost dev).
func ValidateBaseURL(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("invalid service URL: %w", err)
	}
	if u.Host == "" {
		return fmt.Errorf("the service URL is missing a host")
	}
	if u.Scheme == "https" {
		return nil
	}
	if u.Scheme == "http" {
		h := u.Hostname()
		if h == "localhost" || h == "127.0.0.1" || h == "::1" {
			return nil
		}
	}
	return fmt.Errorf("the service URL must use https")
}

func (c *OnlineClient) auth(req *http.Request) {
	req.Header.Set("Accept", "application/json")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	if c.UA != "" {
		req.Header.Set("User-Agent", c.UA)
	}
}

// request runs build() (re-invoked per attempt so the body is fresh), retrying
// transient failures with backoff. A 4xx (other than 429) is returned to the
// caller for decoding. Non-2xx/3xx are surfaced as *OnlineError.
func (c *OnlineClient) request(ctx context.Context, build func() (*http.Request, error)) (*http.Response, error) {
	var lastErr error
	backoff := llmBaseBackoff
	for attempt := 1; attempt <= onlineMaxAttempts; attempt++ {
		req, err := build()
		if err != nil {
			return nil, err
		}
		resp, err := c.HTTP.Do(req)
		if err != nil {
			lastErr = &OnlineError{Code: OnlineErrNetwork, Message: err.Error()}
			if ctx.Err() != nil || attempt == onlineMaxAttempts {
				return nil, lastErr
			}
			if !sleepCtx(ctx, backoff) {
				return nil, ctx.Err()
			}
			backoff = nextBackoff(backoff)
			continue
		}
		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
			resp.Body.Close()
			lastErr = parseOnlineError(resp.StatusCode, b)
			if attempt == onlineMaxAttempts {
				return nil, lastErr
			}
			wait := backoff
			if d := retryAfter(resp); d > 0 && d < 30*time.Second {
				wait = d
			}
			if !sleepCtx(ctx, wait) {
				return nil, ctx.Err()
			}
			backoff = nextBackoff(backoff)
			continue
		}
		return resp, nil
	}
	return nil, lastErr
}

func retryAfter(resp *http.Response) time.Duration {
	v := strings.TrimSpace(resp.Header.Get("Retry-After"))
	if v == "" {
		return 0
	}
	if secs, err := time.ParseDuration(v + "s"); err == nil {
		return secs
	}
	return 0
}

// decode reads and closes the body, converting non-2xx into *OnlineError.
func (c *OnlineClient) decode(resp *http.Response, out any) error {
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode >= 400 {
		return parseOnlineError(resp.StatusCode, b)
	}
	if out != nil && len(bytes.TrimSpace(b)) > 0 {
		if err := json.Unmarshal(b, out); err != nil {
			return &OnlineError{Code: OnlineErrServer, Status: resp.StatusCode, Message: "unexpected response: " + err.Error()}
		}
	}
	return nil
}

func parseOnlineError(status int, body []byte) *OnlineError {
	e := &OnlineError{Status: status, Code: codeForStatus(status)}
	var env struct {
		Error struct {
			Code    string         `json:"code"`
			Message string         `json:"message"`
			Details map[string]any `json:"details"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &env) == nil && env.Error.Code != "" {
		e.Code = OnlineErrorCode(env.Error.Code)
		e.Message = env.Error.Message
		e.Details = env.Error.Details
	} else {
		msg := strings.TrimSpace(string(body))
		if len(msg) > 300 {
			msg = msg[:300]
		}
		if msg == "" {
			msg = http.StatusText(status)
		}
		e.Message = msg
	}
	return e
}

// flexString unmarshals a JSON string or number into a Go string. YourQL Online
// uses integer primary keys (e.g. `"id": 1`) while the wire spec's examples show
// strings; accept either so a numeric id never fails decoding.
type flexString string

func (f *flexString) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || string(b) == "null" {
		*f = ""
		return nil
	}
	if b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*f = flexString(s)
		return nil
	}
	*f = flexString(string(b))
	return nil
}

// OnlineOrganization is an organization the account can act in. The active
// organization (OnlineAccount.Organization) carries id/name/slug/publisher
// (agreement §2.1); entries in OnlineAccount.Organizations add role/is_personal.
type OnlineOrganization struct {
	ID         flexString `json:"id"`
	Name       string     `json:"name"`
	Slug       string     `json:"slug"`
	Role       string     `json:"role,omitempty"`
	IsPersonal bool       `json:"is_personal,omitempty"`
	Publisher  bool       `json:"publisher,omitempty"`
}

// OnlineAccount is the /api/v1/me payload.
type OnlineAccount struct {
	ID            flexString           `json:"id"`
	Email         string               `json:"email"`
	Name          string               `json:"name"`
	Organization  OnlineOrganization   `json:"organization"`
	Organizations []OnlineOrganization `json:"organizations"`
	Role          string               `json:"role"`
	Scopes        []string             `json:"scopes"`
}

// Me calls GET /api/v1/me to validate a token and read the account profile.
func (c *OnlineClient) Me(ctx context.Context) (*OnlineAccount, error) {
	resp, err := c.request(ctx, func() (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/api/v1/me", nil)
		if err != nil {
			return nil, err
		}
		c.auth(req)
		return req, nil
	})
	if err != nil {
		return nil, err
	}
	var acct OnlineAccount
	if err := c.decode(resp, &acct); err != nil {
		return nil, err
	}
	return &acct, nil
}

// PublishBundleResult is the normalized outcome of POST /api/v1/vizpages.
type PublishBundleResult struct {
	RemoteID   string
	RemoteURL  string
	BundleHash string
	Version    int
	Status     string // created | updated
}

// PublishBundle uploads the deterministic bundle zip as multipart field
// "bundle" with Idempotency-Key: bundleHash. organizationID, when non-empty, is
// sent as the opaque "organization_id" field to target a specific org (R12,
// agreement §2.10); an empty value lets the server use the token's active org.
// Both 201 Created and 200 OK are success (the latter is an idempotent
// republish — agreement §2.5).
func (c *OnlineClient) PublishBundle(ctx context.Context, bundleHash, filename, organizationID string, zipData []byte) (*PublishBundleResult, error) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("bundle", filename)
	if err != nil {
		return nil, err
	}
	if _, err := fw.Write(zipData); err != nil {
		return nil, err
	}
	// R12 (agreement §2.10): the optional target organization. Omitted when
	// empty so pre-R12 servers and the active-org fallback behave unchanged.
	if org := strings.TrimSpace(organizationID); org != "" {
		if err := mw.WriteField("organization_id", org); err != nil {
			return nil, err
		}
	}
	if err := mw.Close(); err != nil {
		return nil, err
	}
	contentType := mw.FormDataContentType()
	body := buf.Bytes()

	resp, err := c.request(ctx, func() (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/api/v1/vizpages", bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", contentType)
		req.Header.Set("Idempotency-Key", bundleHash)
		c.auth(req)
		return req, nil
	})
	if err != nil {
		return nil, err
	}

	// The wire contract (SEND_VIZ_PAGES_ONLINE.md §9) is remote_id / remote_url /
	// status / bundle_hash; the Online pageDTO matches. id/url are tolerant
	// fallbacks for early drafts that used the shorter names.
	var raw struct {
		RemoteID   flexString `json:"remote_id"`
		RemoteURL  string     `json:"remote_url"`
		ID         flexString `json:"id"`
		URL        string     `json:"url"`
		BundleHash string     `json:"bundle_hash"`
		Version    int        `json:"version"`
	}
	statusCode := resp.StatusCode
	if err := c.decode(resp, &raw); err != nil {
		return nil, err
	}
	// created/updated is the HTTP-code axis (201 = new version, 200 = idempotent
	// republish — agreement §2.5). The server's `status` is the page lifecycle
	// (published/…), a different axis; do not conflate them.
	status := "created"
	if statusCode == http.StatusOK {
		status = "updated"
	}
	remoteID := string(raw.RemoteID)
	if remoteID == "" {
		remoteID = string(raw.ID)
	}
	remoteURL := raw.RemoteURL
	if remoteURL == "" {
		remoteURL = raw.URL
	}
	// remote_url is authoritative and org-qualified (agreement R11); the flat
	// /p/{id} URL the desktop used to fabricate was wrong, so never synthesize
	// one. The wire contract (SEND_VIZ_PAGES_ONLINE.md §9) guarantees a URL;
	// its absence is a contract violation and a hard error.
	if remoteURL == "" {
		return nil, fmt.Errorf("publish response missing remote_url (contract: SEND_VIZ_PAGES_ONLINE.md §9)")
	}
	return &PublishBundleResult{
		RemoteID:   remoteID,
		RemoteURL:  remoteURL,
		BundleHash: raw.BundleHash,
		Version:    raw.Version,
		Status:     status,
	}, nil
}

// ---- OAuth 2.0 (interactive sign-in; YOURQL_ONLINE_LOCAL_LOGIN.md §4.3) ----

// TokenResponse is the POST /oauth/token success payload (RFC 6749 §5.1).
// The access token is an ordinary yql_... api_tokens value.
type TokenResponse struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`
	Scope        string `json:"scope"`
}

// ExpiresAt is the absolute access-token expiry (zero when the server omits one).
func (t *TokenResponse) ExpiresAt() time.Time {
	if t.ExpiresIn <= 0 {
		return time.Time{}
	}
	return time.Now().UTC().Add(time.Duration(t.ExpiresIn) * time.Second)
}

// OAuthToken posts a form-encoded grant to POST /oauth/token.
func (c *OnlineClient) OAuthToken(ctx context.Context, form url.Values) (*TokenResponse, error) {
	body := form.Encode()
	resp, err := c.request(ctx, func() (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/oauth/token", strings.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Accept", "application/json")
		if c.UA != "" {
			req.Header.Set("User-Agent", c.UA)
		}
		return req, nil
	})
	if err != nil {
		return nil, err
	}
	var tok TokenResponse
	if err := decodeOAuth(resp, &tok); err != nil {
		return nil, err
	}
	return &tok, nil
}

// OAuthRevoke posts a token to POST /oauth/revoke (RFC 7009; best-effort,
// always 200 and idempotent).
func (c *OnlineClient) OAuthRevoke(ctx context.Context, token, hint string) error {
	form := url.Values{"token": {token}}
	if hint != "" {
		form.Set("token_type_hint", hint)
	}
	body := form.Encode()
	resp, err := c.request(ctx, func() (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/oauth/revoke", strings.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Accept", "application/json")
		if c.UA != "" {
			req.Header.Set("User-Agent", c.UA)
		}
		return req, nil
	})
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return nil
}

// decodeOAuth decodes a /oauth/token response, mapping RFC 6749 errors (which
// are the flat {"error","error_description"} shape, NOT the app envelope).
func decodeOAuth(resp *http.Response, out any) error {
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode >= 400 {
		return parseOAuthError(resp.StatusCode, b)
	}
	if out != nil && len(bytes.TrimSpace(b)) > 0 {
		if err := json.Unmarshal(b, out); err != nil {
			return &OnlineError{Code: OnlineErrServer, Status: resp.StatusCode, Message: "unexpected response: " + err.Error()}
		}
	}
	return nil
}

// parseOAuthError maps an RFC 6749 error body into the OnlineError taxonomy:
// invalid_grant / invalid_client ⇒ unauthenticated; invalid_request /
// invalid_scope ⇒ validation_failed (YOURQL_ONLINE_LOCAL_LOGIN.md §10).
func parseOAuthError(status int, body []byte) *OnlineError {
	var e struct {
		Error       string `json:"error"`
		Description string `json:"error_description"`
	}
	_ = json.Unmarshal(body, &e)
	code := codeForStatus(status)
	switch e.Error {
	case "invalid_grant", "invalid_client", "unauthorized_client":
		code = OnlineErrUnauthenticated
	case "invalid_request", "invalid_scope", "unsupported_grant_type":
		code = OnlineErrValidationFailed
	}
	msg := e.Description
	if msg == "" {
		msg = e.Error
	}
	if msg == "" {
		msg = strings.TrimSpace(string(body))
	}
	if msg == "" {
		msg = http.StatusText(status)
	}
	return &OnlineError{Code: code, Status: status, Message: msg}
}

package services

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// App-settings keys for the online account. The token is the only secret; the
// account profile is non-secret and safe to display.
const (
	SettingOnlineBaseURL = "yourql_web_url"
	SettingOnlineToken   = "yourql_web_api_token"
	SettingOnlineAccount = "yourql_web_account"

	// SettingOnlineRefreshToken is the interactive-flow (PKCE) refresh token
	// (YOURQL_ONLINE_LOCAL_LOGIN.md §8). Empty for token-paste installs.
	SettingOnlineRefreshToken = "yourql_web_refresh_token"
	// SettingOnlineTokenExpiry is the RFC 3339 access-token expiry hint. Not a
	// secret; kept in app_settings rather than the keychain.
	SettingOnlineTokenExpiry = "yourql_web_token_expiry"

	// SettingOnlineKeychainEnabled opts out of OS-keychain token storage
	// (default true). "false" stores the token in app_settings instead.
	SettingOnlineKeychainEnabled = "online_keychain_enabled"
)

// onlineSecretKeys are the credential keys that follow the keychain ⇄
// app_settings choice together (see SetOnlineKeychainEnabled).
var onlineSecretKeys = []string{SettingOnlineToken, SettingOnlineRefreshToken}

// OnlineAccountState is the non-secret account view handed to the UI. It never
// contains the token.
type OnlineAccountState struct {
	Connected     bool                 `json:"connected"`
	Email         string               `json:"email,omitempty"`
	Name          string               `json:"name,omitempty"`
	Organization  *OnlineOrganization  `json:"organization,omitempty"`
	Organizations []OnlineOrganization `json:"organizations,omitempty"`
	Role          string               `json:"role,omitempty"`
	Scopes        []string             `json:"scopes,omitempty"`
	VerifiedAt    string               `json:"verified_at,omitempty"`
	BaseURL       string               `json:"base_url,omitempty"`
}

// forcedOnlineBaseURL, when non-empty, is an explicit process-wide override set
// from YOURQL_ONLINE_BASE_URL at startup. It takes precedence over both the
// stored setting and the build-time default, so a dev build can be pointed at a
// local YourQL Online server deterministically.
var forcedOnlineBaseURL string

// SetForcedOnlineBaseURL pins the base URL for this process. An empty value
// clears the override. The value is trusted (env/ldflag); callers validate it
// (see ValidateBaseURL) so a bad value fails loudly at startup.
func SetForcedOnlineBaseURL(raw string) {
	forcedOnlineBaseURL = strings.TrimRight(strings.TrimSpace(raw), "/")
}

// GetOnlineBaseURL returns the base URL in precedence order: env-forced
// override → stored self-host setting → hosted default.
func GetOnlineBaseURL() string {
	if forcedOnlineBaseURL != "" {
		return forcedOnlineBaseURL
	}
	if v, err := GetAppSetting(SettingOnlineBaseURL); err == nil && strings.TrimSpace(v) != "" {
		return strings.TrimRight(strings.TrimSpace(v), "/")
	}
	return defaultOnlineBaseURL
}

// SetOnlineBaseURL validates and stores a self-host override. An empty value
// (or the hosted default) resets to the default.
func SetOnlineBaseURL(raw string) error {
	raw = strings.TrimSpace(raw)
	if err := ValidateBaseURL(raw); err != nil {
		return err
	}
	if strings.TrimRight(raw, "/") == defaultOnlineBaseURL {
		raw = ""
	}
	return SetAppSetting(SettingOnlineBaseURL, raw)
}

// GetOnlineToken returns the stored API token, or "" if not connected.
func GetOnlineToken() (string, error) {
	return tokenStore().Get(SettingOnlineToken)
}

func storeOnlineToken(token string) error {
	return tokenStore().Set(SettingOnlineToken, token)
}

// ClearOnlineToken removes every stored credential (access + refresh token,
// expiry hint) and the cached account profile.
func ClearOnlineToken() error {
	// Clear the cached profile first so the UI reflects sign-out even if a
	// keychain delete needs user interaction (or otherwise fails).
	profileErr := SetAppSetting(SettingOnlineAccount, "")
	var firstErr error
	for _, key := range onlineSecretKeys {
		if err := tokenStore().Delete(key); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	_ = SetAppSetting(SettingOnlineTokenExpiry, "")
	if firstErr != nil {
		return firstErr
	}
	return profileErr
}

// VerifyOnlineToken validates a pasted token via GET /api/v1/me and, on
// success, stores the token and the non-secret account profile.
func VerifyOnlineToken(ctx context.Context, token string) (*OnlineAccountState, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, fmt.Errorf("paste a token first")
	}
	client := NewOnlineClient(GetOnlineBaseURL(), token)
	acct, err := client.Me(ctx)
	if err != nil {
		return nil, err
	}
	// A pasted token is not refreshable: drop any refresh token/expiry left by a
	// previous interactive sign-in so we never refresh with a mismatched token.
	_ = tokenStore().Delete(SettingOnlineRefreshToken)
	_ = SetAppSetting(SettingOnlineTokenExpiry, "")
	if err := storeOnlineToken(token); err != nil {
		return nil, err
	}
	state := accountToState(acct)
	if err := storeOnlineAccount(state); err != nil {
		return nil, err
	}
	return state, nil
}

// GetOnlineAccount returns the cached account state without a network call.
// A corrupt cache degrades to "disconnected" rather than failing.
func GetOnlineAccount() (*OnlineAccountState, error) {
	state := &OnlineAccountState{BaseURL: GetOnlineBaseURL()}
	if raw, err := GetAppSetting(SettingOnlineAccount); err == nil && strings.TrimSpace(raw) != "" {
		if err := json.Unmarshal([]byte(raw), state); err != nil {
			state = &OnlineAccountState{BaseURL: GetOnlineBaseURL()}
		}
	}
	// Trust the cached profile: it is written only after a successful verify and
	// cleared on sign-out. Reading the token here would touch the OS keychain on
	// every Account-tab open (and prompt on macOS for no reason).
	state.Connected = strings.TrimSpace(state.Email) != ""
	state.BaseURL = GetOnlineBaseURL()
	return state, nil
}

// SignOutOnline clears all local online credentials.
func SignOutOnline() error {
	return ClearOnlineToken()
}

func storeOnlineAccount(state *OnlineAccountState) error {
	state.Connected = true
	state.BaseURL = ""
	b, err := json.Marshal(state)
	if err != nil {
		return err
	}
	return SetAppSetting(SettingOnlineAccount, string(b))
}

func accountToState(acct *OnlineAccount) *OnlineAccountState {
	org := acct.Organization
	return &OnlineAccountState{
		Connected:     true,
		Email:         acct.Email,
		Name:          acct.Name,
		Organization:  &org,
		Organizations: acct.Organizations,
		Role:          acct.Role,
		Scopes:        acct.Scopes,
		VerifiedAt:    time.Now().UTC().Format(time.RFC3339),
	}
}

package services

import (
	"strings"
	"sync"
)

// TokenStore is the storage seam for the long-lived API token. The default is
// the OS keychain when available, degrading to app_settings (the
// yourql_web_api_token key). Keeping this behind an interface lets a future
// interactive flow (PKCE/device) swap the implementation without touching
// callers.
type TokenStore interface {
	Get(key string) (string, error)
	Set(key, value string) error
	Delete(key string) error
}

var (
	onlineTokenStore   TokenStore
	onlineTokenStoreMu sync.Mutex
)

func tokenStore() TokenStore {
	onlineTokenStoreMu.Lock()
	defer onlineTokenStoreMu.Unlock()
	if onlineTokenStore == nil {
		onlineTokenStore = newDefaultTokenStore()
	}
	return onlineTokenStore
}

// SetOnlineTokenStore overrides the token store (tests, or future keychain
// wiring). Passing nil restores the default on next use.
func SetOnlineTokenStore(s TokenStore) {
	onlineTokenStoreMu.Lock()
	onlineTokenStore = s
	onlineTokenStoreMu.Unlock()
}

// settingsTokenStore persists the token in app_settings (local-only SQLite).
type settingsTokenStore struct{}

func (settingsTokenStore) Get(key string) (string, error) { return GetAppSetting(key) }
func (settingsTokenStore) Set(key, value string) error    { return SetAppSetting(key, value) }
func (settingsTokenStore) Delete(key string) error        { return SetAppSetting(key, "") }

// fallbackTokenStore prefers the platform keychain and silently degrades to
// app_settings when the keychain is unavailable (headless, locked, or denied).
type fallbackTokenStore struct {
	primary  TokenStore
	fallback TokenStore
}

func (s *fallbackTokenStore) Get(key string) (string, error) {
	if s.primary != nil {
		if v, err := s.primary.Get(key); err == nil && v != "" {
			return v, nil
		}
	}
	return s.fallback.Get(key)
}

func (s *fallbackTokenStore) Set(key, value string) error {
	if s.primary != nil {
		if err := s.primary.Set(key, value); err == nil {
			return nil
		}
	}
	return s.fallback.Set(key, value)
}

func (s *fallbackTokenStore) Delete(key string) error {
	var firstErr error
	if s.primary != nil {
		if err := s.primary.Delete(key); err != nil {
			firstErr = err
		}
	}
	if err := s.fallback.Delete(key); err != nil && firstErr == nil {
		firstErr = err
	}
	return firstErr
}

func newDefaultTokenStore() TokenStore {
	settings := settingsTokenStore{}
	if OnlineKeychainEnabled() {
		if p := newPlatformTokenStore(); p != nil {
			return &fallbackTokenStore{primary: p, fallback: settings}
		}
	}
	return settings
}

// OnlineKeychainEnabled reports whether the OS keychain should be used for the
// token. Default true; a user can opt out (macOS mainly, where the keychain
// prompts). When disabled the token is stored in app_settings instead.
func OnlineKeychainEnabled() bool {
	v, err := GetAppSetting(SettingOnlineKeychainEnabled)
	if err != nil || strings.TrimSpace(v) == "" {
		return true
	}
	return v != "false"
}

// OnlineKeychainAvailable reports whether this build has an OS keychain backend
// at all (false on Windows/Linux today), so the UI can hide the opt-out toggle.
func OnlineKeychainAvailable() bool { return platformTokenStoreAvailable() }

// SetOnlineKeychainEnabled moves the stored credentials to the store implied by
// the new preference (keychain ⇄ app_settings) and persists the choice, so
// toggling never strands or duplicates a token. Every key in onlineSecretKeys
// (access + refresh) moves together. Disabling also removes the keychain items,
// which stops the macOS access prompt.
func SetOnlineKeychainEnabled(enabled bool) error {
	old := tokenStore()
	moved := make(map[string]string, len(onlineSecretKeys))
	for _, key := range onlineSecretKeys {
		v, _ := old.Get(key)
		if err := old.Delete(key); err != nil {
			return err
		}
		moved[key] = v
	}
	val := "true"
	if !enabled {
		val = "false"
	}
	if err := SetAppSetting(SettingOnlineKeychainEnabled, val); err != nil {
		return err
	}
	SetOnlineTokenStore(nil) // recompute the store for the new preference
	for key, v := range moved {
		if strings.TrimSpace(v) != "" {
			if err := tokenStore().Set(key, v); err != nil {
				return err
			}
		}
	}
	return nil
}

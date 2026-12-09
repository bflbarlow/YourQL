//go:build darwin

package services

import "github.com/99designs/keyring"

// keychainTokenStore stores the token in the macOS Keychain via the Security
// framework (no secret in argv/process list). If the keyring cannot be opened
// (locked, denied, headless), newDefaultTokenStore falls back to app_settings.
type keychainTokenStore struct {
	ring keyring.Keyring
}

// platformTokenStoreAvailable reports that the macOS Keychain backend is built in.
func platformTokenStoreAvailable() bool { return true }

func newPlatformTokenStore() TokenStore {
	ring, err := keyring.Open(keyring.Config{
		ServiceName:     "YourQL",
		AllowedBackends: []keyring.BackendType{keyring.KeychainBackend},
		// Trust the creating application. Without this, keyring creates the
		// item with an empty access ACL that trusts no app, so macOS prompts on
		// every read ("YourQL wants to use your confidential information…").
		KeychainTrustApplication: true,
	})
	if err != nil {
		return nil
	}
	return &keychainTokenStore{ring: ring}
}

func (k *keychainTokenStore) Get(key string) (string, error) {
	item, err := k.ring.Get(key)
	if err != nil {
		// keyring.ErrKeyNotFound → treat as empty, not an error.
		return "", nil
	}
	return string(item.Data), nil
}

func (k *keychainTokenStore) Set(key, value string) error {
	return k.ring.Set(keyring.Item{
		Key:         key,
		Data:        []byte(value),
		Label:       "YourQL Online API token",
		Description: "YourQL Online API token",
	})
}

func (k *keychainTokenStore) Delete(key string) error {
	if err := k.ring.Remove(key); err != nil && err != keyring.ErrKeyNotFound {
		return err
	}
	return nil
}

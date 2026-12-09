//go:build !darwin

package services

// platformTokenStoreAvailable reports that no OS keychain backend is wired yet
// on this platform, so the opt-out toggle is hidden.
func platformTokenStoreAvailable() bool { return false }

// newPlatformTokenStore returns nil on platforms without a wired keychain;
// newDefaultTokenStore then uses app_settings.
func newPlatformTokenStore() TokenStore { return nil }

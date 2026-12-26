//go:build !mas

package services

// IsAppStoreBuild reports whether this binary was compiled for Mac App Store
// distribution. It is false for the Developer ID / notarized DMG build, the
// Windows and Linux builds, and local development builds, which all use the
// GitHub Releases self-updater.
const IsAppStoreBuild = false

//go:build !darwin || !cgo

package services

import "fmt"

// Stubs for platforms/builds without the Objective-C bookmark support. These
// are never reached on a real sandboxed macOS build (IsSandboxed() is false
// elsewhere).

func CreateFileBookmark(path string) ([]byte, error) {
	return nil, fmt.Errorf("security-scoped bookmarks are only available on macOS")
}

func StartFileAccess(bookmark []byte) (string, func(), error) {
	return "", nil, fmt.Errorf("security-scoped bookmarks are only available on macOS")
}

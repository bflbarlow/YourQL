//go:build !devtools || dev

package main

// openInspectorOnStartup is false in normal builds and in the `wails dev` loop.
// `wails dev` forces the `devtools` tag, so the Web Inspector is available —
// open it on demand (right-click → Inspect Element, since dev builds have the
// default context menu) — but it no longer opens itself on every launch.
// Keep this default in sync with inspector_devtools.go: a build with the
// `devtools` tag but not `dev` is an explicit diagnostic build and auto-opens.
func openInspectorOnStartup() bool { return false }

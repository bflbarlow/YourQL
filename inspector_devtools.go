//go:build devtools && !dev

package main

// openInspectorOnStartup is true only in explicit diagnostic builds compiled
// with the `devtools` build tag by hand (e.g. scripts/build-mas.sh
// WITH_DEVTOOLS=1). `wails dev` also adds `devtools`, but it adds the `dev` tag
// too, which inspector_dev.go matches instead — so the dev loop does not pop
// the inspector open on every launch. Production builds do not include this
// file, so the shipped app never auto-opens the inspector.
func openInspectorOnStartup() bool { return true }

// Package suite names the efiongs-fomo release a tool belongs to, for its --version line.
package suite

import "runtime/debug"

// Version is the release tag, set by `release build` with -ldflags -X. The module lives in tools/, so Go's build
// info no longer carries the repository's tag; an unset Version falls back to what build info holds.
var Version string

// Of is the suite version: Version when the build set it, else the main module's build-info version (a pseudo-version
// for `go build` in a checkout, "(devel)" under `go run`), and "(devel)" when there is none.
func Of(info *debug.BuildInfo, ok bool) string {
	if Version != "" {
		return Version
	}
	if !ok || info.Main.Version == "" {
		return "(devel)"
	}
	return info.Main.Version
}

// Current is Of for the running binary.
func Current() string {
	info, ok := debug.ReadBuildInfo()
	return Of(info, ok)
}

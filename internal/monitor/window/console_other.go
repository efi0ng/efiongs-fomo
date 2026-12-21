//go:build !windows

package window

// HideConsole has no console to let go of off Windows.
func HideConsole() {}

//go:build !windows

package window

// OneCopy has nothing to guard off Windows: a Mac keeps one copy of an .app by itself, and Linux has no window.
func OneCopy(string) (release func(), ok bool) { return func() {}, true }

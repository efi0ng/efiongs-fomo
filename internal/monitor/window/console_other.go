//go:build !windows

package window

// JoinConsole has nothing to do off Windows: a program there always has its terminal's output.
func JoinConsole() {}

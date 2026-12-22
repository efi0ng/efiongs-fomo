// Package command starts programs for the Factory's tools without a console window of their own. A program started by
// one that has no console at all (the Monitor, a detached watch) otherwise gets a new, visible one, and it flashes on
// the owner's screen. A program started from a process with a console, a terminal or a windowless one, shares that
// console as before: its output, input, Ctrl-C and Ctrl-Break are unchanged.
//
// The returned command's SysProcAttr is never nil. A caller that needs more (a process group, breakaway) adds its
// flags to the ones set here; it never replaces them.
package command

import (
	"context"
	"os/exec"
)

// New is exec.Command with the starter's process attributes set.
func New(name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = attributes()
	return cmd
}

// Context is exec.CommandContext with the starter's process attributes set.
func Context(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.SysProcAttr = attributes()
	return cmd
}

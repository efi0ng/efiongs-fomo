//go:build windows

package local

import (
	"os/exec"

	"golang.org/x/sys/windows"
)

// detach gives the program a hidden console of its own, out of the starter's console and its Ctrl+C. Never
// DETACHED_PROCESS: a program with no console makes every console program it runs (hc, gh) open a visible window.
// The flags are added to those of the command starter, never replacing them.
func detach(cmd *exec.Cmd) {
	noWindow(cmd)
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_NEW_PROCESS_GROUP
}

// noWindow starts a program this one runs with a hidden console even when this process has one: needs-you's children never
// get a console window (the command starter hides it only when its parent has none).
func noWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_NO_WINDOW
	cmd.SysProcAttr.HideWindow = true
}

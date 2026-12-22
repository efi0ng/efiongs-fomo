//go:build windows

package main

import "os/exec"

const (
	createNewProcessGroup = 0x00000200
	createNoWindow        = 0x08000000
)

// detach makes the session outlive the call that starts it: hidden in a process group of its own. Never DETACHED_PROCESS: the
// first program a session without a console started would open a visible window. The flag is added to the command starter's.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr.CreationFlags |= createNewProcessGroup | createNoWindow
}

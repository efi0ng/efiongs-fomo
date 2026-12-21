//go:build windows

package commands

import (
	"os/exec"
	"syscall"
)

const (
	createNewProcessGroup = 0x00000200
	createNoWindow        = 0x08000000
)

// detach gives the child a hidden console of its own, never DETACHED_PROCESS (that makes every console program it runs open a visible
// window), in a process group of its own so a Ctrl+C meant for this process does not reach it.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNewProcessGroup | createNoWindow}
}

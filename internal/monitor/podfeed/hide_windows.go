//go:build windows

package podfeed

import (
	"os/exec"
	"syscall"
)

const createNoWindow = 0x08000000

// hideConsole gives the child a hidden console of its own, never DETACHED_PROCESS (that makes every console program it runs open a
// visible window).
func hideConsole(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow}
}

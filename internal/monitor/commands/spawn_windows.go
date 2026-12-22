//go:build windows

package commands

import "os/exec"

const (
	createNewProcessGroup = 0x00000200
	createNoWindow        = 0x08000000
	createBreakaway       = 0x01000000 // leave the job object of the command that started it, if the job allows
)

// detach gives the child a hidden console of its own, never DETACHED_PROCESS (that makes every console program it runs open a visible
// window), in a process group of its own so a Ctrl+C meant for this process does not reach it. The flags are added to those of the
// command starter, never replacing them.
func detach(cmd *exec.Cmd, breakaway bool) {
	flags := uint32(createNewProcessGroup | createNoWindow)
	if breakaway {
		flags |= createBreakaway
	}
	cmd.SysProcAttr.CreationFlags |= flags
}

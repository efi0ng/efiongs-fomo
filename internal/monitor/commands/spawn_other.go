//go:build !windows

package commands

import (
	"os/exec"
	"syscall"
)

// detach puts the child in a session of its own: closing the window's terminal or ending its process group does not reach it.
func detach(cmd *exec.Cmd, _ bool) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

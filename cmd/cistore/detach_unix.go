//go:build !windows

package main

import "os/exec"

// detach makes the session outlive the call that starts it.
func detach(cmd *exec.Cmd) { cmd.SysProcAttr.Setsid = true }

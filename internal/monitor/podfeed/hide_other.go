//go:build !windows

package podfeed

import "os/exec"

func hideConsole(*exec.Cmd) {}

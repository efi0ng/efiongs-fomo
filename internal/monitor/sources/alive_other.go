//go:build !windows

package sources

import (
	"os"
	"syscall"
)

// PidAlive is for the checks and tests off Windows; the monitor itself runs on Windows only.
func PidAlive(pid int) bool {
	p, err := os.FindProcess(pid)
	return err == nil && p.Signal(syscall.Signal(0)) == nil
}

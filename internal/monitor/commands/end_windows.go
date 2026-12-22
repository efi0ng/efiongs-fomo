//go:build windows

package commands

import (
	"os"
	"time"
)

// End ends a running command by its wrapper's pid: the wrapper holds its command and what it started in a job object that dies with it,
// so ending the wrapper ends them all. It says whether the wrapper is gone.
func End(pid int, alive func(int) bool) bool {
	if p, err := os.FindProcess(pid); err == nil {
		_ = p.Kill()
	}
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		if !alive(pid) {
			return true
		}
	}
	return false
}

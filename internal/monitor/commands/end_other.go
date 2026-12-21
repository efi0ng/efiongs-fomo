//go:build !windows

package commands

import (
	"errors"
	"syscall"
	"time"
)

// endWait is how long the wrapper is given to end its command's tree after the signal.
const endWait = 15 * time.Second

// End ends a running command by its wrapper's pid and what it started. The wrapper is asked first: it ends its command's own process
// group (the command leads one of its own, which a signal to the wrapper's group would not reach). A wrapper that does not go in time is
// killed, with its own session, as the last resort. It says whether the wrapper is gone.
func End(pid int, alive func(int) bool) bool {
	if err := syscall.Kill(pid, syscall.SIGTERM); errors.Is(err, syscall.ESRCH) {
		return true
	}
	for deadline := time.Now().Add(endWait); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		if !alive(pid) {
			return true
		}
	}
	_ = syscall.Kill(-pid, syscall.SIGKILL)
	_ = syscall.Kill(pid, syscall.SIGKILL)
	time.Sleep(200 * time.Millisecond)
	return !alive(pid)
}

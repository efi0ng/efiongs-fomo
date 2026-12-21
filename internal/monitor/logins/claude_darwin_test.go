package logins

import (
	"errors"
	"syscall"
	"testing"
	"time"
)

var runStandIn = runOnTerminal

// processEnded is whether the process pid has ended, waiting up to 2 seconds for it (claude ends when script's terminal does).
func processEnded(t *testing.T, pid int) bool {
	t.Helper()
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); {
		if errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
			return true
		}
		time.Sleep(50 * time.Millisecond)
	}
	return false
}

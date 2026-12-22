package logins

import (
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

var runStandIn = runOnConsole

// processEnded is whether the process pid has ended, waiting up to 2 seconds for it.
func processEnded(t *testing.T, pid int) bool {
	t.Helper()
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return true // no such process left
	}
	defer windows.CloseHandle(h)
	event, _ := windows.WaitForSingleObject(h, uint32((2 * time.Second).Milliseconds()))
	return event == windows.WAIT_OBJECT_0
}

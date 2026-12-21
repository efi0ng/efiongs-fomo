//go:build windows

package sources

import "golang.org/x/sys/windows"

const stillActive = 259

// PidAlive says whether a process with this pid is running: it asks Windows for the process's exit code (access denied means it
// exists; any other failure, that it does not).
func PidAlive(pid int) bool {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return err == windows.ERROR_ACCESS_DENIED
	}
	defer windows.CloseHandle(h)
	var code uint32
	return windows.GetExitCodeProcess(h, &code) == nil && code == stillActive
}

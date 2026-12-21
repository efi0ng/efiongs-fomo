//go:build windows

package window

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

// mutexName is the Monitor's own per Windows session.
const mutexName = `Local\EfiongsFomoMonitor`

// claim takes the named mutex: first is true when no other copy holds it. release gives it up (a process exit does too).
func claim(name string) (first bool, release func(), err error) {
	// the wrapper in x/sys drops ERROR_ALREADY_EXISTS when it returns a handle, so the call is made directly
	handle, _, last := createMutexW.Call(0, 0, uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(name))))
	if handle == 0 {
		return false, func() {}, last
	}
	return !errors.Is(last, windows.ERROR_ALREADY_EXISTS), func() { _ = windows.CloseHandle(windows.Handle(handle)) }, nil
}

// bringForward lifts the open copy's window (found by its title) in front of the others.
func bringForward(title string) {
	if hwnd := findWindow(title); hwnd != 0 {
		_, _, _ = showWindow.Call(hwnd, swRestore)
		_, _, _ = setForegroundWindow.Call(hwnd)
	}
}

const swRestore = 9

var createMutexW = kernel32.NewProc("CreateMutexW")

var (
	findWindowW         = user32.NewProc("FindWindowW")
	showWindow          = user32.NewProc("ShowWindow")
	setForegroundWindow = user32.NewProc("SetForegroundWindow")
)

// findWindow is the handle of the top-level window with this title, or 0.
func findWindow(title string) uintptr {
	hwnd, _, _ := findWindowW.Call(0, uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(title))))
	return hwnd
}

// OneCopy is the Monitor's one copy per Windows session: ok is false when another copy is open, whose window is brought in front (the
// title finds it). A mutex that cannot be made lets this copy go on: a second window does no harm (the logins' renewal holds a lock file).
func OneCopy(title string) (release func(), ok bool) {
	first, release, err := claim(mutexName)
	if err == nil && !first {
		bringForward(title)
		return func() {}, false
	}
	return release, true
}

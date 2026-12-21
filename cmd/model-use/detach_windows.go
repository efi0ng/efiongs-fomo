//go:build windows

package main

import "syscall"

var (
	kernel32             = syscall.NewLazyDLL("kernel32.dll")
	setConsoleCtrlHandle = kernel32.NewProc("SetConsoleCtrlHandler")
	freeConsole          = kernel32.NewProc("FreeConsole")
)

// ignoreStops makes the reporter outlive its console: Ctrl-C, Ctrl-Break and the console closing are reported as
// handled, and it then leaves the console it was started in, so the launcher that holds its input can still end it.
// signal.Ignore is not enough: Go's own handler ends the process on Ctrl-Break.
func ignoreStops() {
	handler := syscall.NewCallback(func(event uint32) uintptr { return 1 })
	setConsoleCtrlHandle.Call(handler, 1)
	freeConsole.Call()
}

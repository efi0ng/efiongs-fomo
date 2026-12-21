//go:build windows

package window

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32Console     = windows.NewLazySystemDLL("kernel32.dll")
	getConsoleProcesses = kernel32Console.NewProc("GetConsoleProcessList")
	freeConsole         = kernel32Console.NewProc("FreeConsole")
)

// HideConsole lets go of the console the program was given when nothing else shares it: a double click or a Start menu entry opens one
// for a console program, and it would stay open beside the window. Started from a terminal, the shell shares the console and it stays.
func HideConsole() {
	list := make([]uint32, 2)
	count, _, _ := getConsoleProcesses.Call(uintptr(unsafe.Pointer(&list[0])), uintptr(len(list)))
	if count == 1 {
		_, _, _ = freeConsole.Call()
	}
}

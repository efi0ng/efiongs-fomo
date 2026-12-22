//go:build windows

package command

import (
	"syscall"
	"unsafe"
)

// createNoWindow is CREATE_NO_WINDOW: a console program gets no console window, and no console is shown for it.
const createNoWindow = 0x08000000

var getConsoleProcessList = syscall.NewLazyDLL("kernel32.dll").NewProc("GetConsoleProcessList")

// hasConsole is true when this process is attached to a console, even one with no window (CREATE_NO_WINDOW): the
// call returns the number of processes on the console, and 0 when there is none. A child of a process with a console
// shares it, window or not, and keeps its handles and Ctrl-C and Ctrl-Break; only a process with no console at all
// gives its child a new, visible one. GetConsoleWindow cannot tell the two apart: it is 0 for both.
func hasConsole() bool {
	var pid uint32
	n, _, _ := getConsoleProcessList.Call(uintptr(unsafe.Pointer(&pid)), 1)
	return n != 0
}

// attributes asks for no window only when this process has no console at all (the Monitor, a detached process); with
// a console, windowed or not, the child shares it.
func attributes() *syscall.SysProcAttr {
	attr := &syscall.SysProcAttr{}
	if !hasConsole() {
		attr.CreationFlags = createNoWindow
	}
	return attr
}

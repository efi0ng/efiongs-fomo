//go:build windows

package command

import "syscall"

// createNoWindow is CREATE_NO_WINDOW: a console program gets no console window, and no console is shown for it.
const createNoWindow = 0x08000000

// attributes asks for no window only when this process has none (GetConsoleWindow is 0); with a console, the child
// shares it.
func attributes() *syscall.SysProcAttr {
	attr := &syscall.SysProcAttr{}
	hwnd, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("GetConsoleWindow").Call()
	if hwnd == 0 {
		attr.CreationFlags = createNoWindow
	}
	return attr
}

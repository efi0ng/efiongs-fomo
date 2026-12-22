//go:build windows

package window

import (
	"os"

	"golang.org/x/sys/windows"
)

var attachConsole = windows.NewLazySystemDLL("kernel32.dll").NewProc("AttachConsole")

// attachParent is ATTACH_PARENT_PROCESS: the console of the process that started this one.
const attachParent = ^uint32(0)

// JoinConsole gives a program built for the window (no console of its own) the console of the terminal that started it, for the commands that
// print: `check`, `install`, `--version`. A stream that was redirected (a pipe, a file) is left as it is, so `monitor check > out.txt` and the
// buttons' logs still work. Started by a double click there is no parent console: nothing is attached and the commands print nowhere.
func JoinConsole() {
	missing := func(handle uint32) bool {
		h, err := windows.GetStdHandle(handle)
		return err != nil || h == 0 || h == windows.InvalidHandle
	}
	noOut, noErr := missing(windows.STD_OUTPUT_HANDLE), missing(windows.STD_ERROR_HANDLE)
	if !noOut && !noErr {
		return
	}
	if ok, _, _ := attachConsole.Call(uintptr(attachParent)); ok == 0 {
		return
	}
	console, err := os.OpenFile("CONOUT$", os.O_RDWR, 0)
	if err != nil {
		return
	}
	if noOut {
		os.Stdout = console
	}
	if noErr {
		os.Stderr = console
	}
}

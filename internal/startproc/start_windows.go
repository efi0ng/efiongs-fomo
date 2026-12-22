//go:build windows

package startproc

import (
	"errors"
	"os"
	"os/exec"
	"syscall"

	"github.com/efi0ng/efiongs-fomo/command"
)

var setConsoleCtrlHandler = syscall.NewLazyDLL("kernel32.dll").NewProc("SetConsoleCtrlHandler")

// setCtrlHandler adds or removes handler for this process's console events.
func setCtrlHandler(handler uintptr, add bool) error {
	var flag uintptr
	if add {
		flag = 1
	}
	if ok, _, err := setConsoleCtrlHandler.Call(handler, flag); ok == 0 {
		return err
	}
	return nil
}

// Console control events that end a console process: Ctrl-C, Ctrl-Break and the console closing.
const (
	ctrlC     = 0
	ctrlBreak = 1
	ctrlClose = 2
)

// Start runs the program as a child on this console with the real standard handles, and waits for it. While it
// waits, a console control handler reports Ctrl-C, Ctrl-Break and close as handled, so Windows does not end this
// process: the program gets the same event (it shares the console), deals with it as it chooses, and its exit status
// becomes this process's. Windows has no way to replace a process, which is why this differs from the Unix start.
func Start(program string, args, environ []string) (int, error) {
	handler := syscall.NewCallback(func(event uint32) uintptr {
		switch event {
		case ctrlC, ctrlBreak, ctrlClose:
			return 1
		}
		return 0
	})
	// With no console (a credential helper started by a GUI git client or a remote shell) there are no events to
	// ignore: the tool runs without the handler.
	if setCtrlHandler(handler, true) == nil {
		defer setCtrlHandler(handler, false)
	}
	// The starter hides the child only when this process has no console at all; with one (even a windowless one) it
	// shares it, so Ctrl-Break sent to this console reaches the child.
	cmd := command.New(program, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.Env = environ
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode(), nil
	}
	return 0, err
}

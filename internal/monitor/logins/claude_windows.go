//go:build windows

package logins

import (
	"context"
	"errors"
	"io"
	"os"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// runClaude runs `claude setup-token` on a pseudo-console that is claudeWidth columns wide and has no window, so nothing flashes
// and the token does not wrap. Its output is read from the console's pipe; nothing of it is kept but what the caller gets.
func runClaude(ctx context.Context) ([]byte, error) {
	exe, err := findClaude()
	if err != nil {
		return nil, err
	}
	return runOnConsole(ctx, exe)
}

// runOnConsole runs exe setup-token as runClaude says, until it prints a whole token, ends or ctx ends.
func runOnConsole(ctx context.Context, exe string) ([]byte, error) {
	inRead, inWrite, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer inWrite.Close()
	outRead, outWrite, err := os.Pipe()
	if err != nil {
		inRead.Close()
		return nil, err
	}
	var console windows.Handle
	err = windows.CreatePseudoConsole(windows.Coord{X: claudeWidth, Y: 50}, windows.Handle(inRead.Fd()), windows.Handle(outWrite.Fd()), 0, &console)
	inRead.Close() // the console holds its own copies of its two ends
	outWrite.Close()
	if err != nil {
		outRead.Close()
		return nil, err
	}
	out := newTokenWatch()
	drained := make(chan struct{})
	// The reader closes its own end: closing it from here could wait on a read that never ends.
	go func() { _, _ = io.Copy(out, outRead); outRead.Close(); close(drained) }()
	// release closes the console (its output pipe ends then; the reader goes on meanwhile, as an older Windows needs) and waits for
	// the pipe, no longer than releaseWait: a process left attached could hold either. What is left over ends with the monitor.
	release := func() {
		go windows.ClosePseudoConsole(console)
		select {
		case <-drained:
		case <-time.After(releaseWait):
		}
	}

	process, err := startOnConsole(exe, console)
	if err != nil {
		release()
		return nil, err
	}
	defer windows.CloseHandle(process)
	exited := make(chan struct{})
	go func() { _, _ = windows.WaitForSingleObject(process, windows.INFINITE); close(exited) }()
	await(ctx, out, exited, func() { _ = windows.TerminateProcess(process, 1) })
	var code uint32
	codeErr := windows.GetExitCodeProcess(process, &code)
	release()
	switch {
	case codeErr != nil:
		err = codeErr
	case code != 0:
		err = errors.New("claude ended with an error")
	}
	return result(ctx, out, err)
}

// startOnConsole starts exe setup-token attached to the pseudo-console, without CLAUDE* and ANTHROPIC* variables.
func startOnConsole(exe string, console windows.Handle) (windows.Handle, error) {
	attributes, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		return 0, err
	}
	defer attributes.Delete()
	// The attribute's value is the console's handle itself, not a pointer to it.
	if err := attributes.Update(windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, *(*unsafe.Pointer)(unsafe.Pointer(&console)), unsafe.Sizeof(console)); err != nil {
		return 0, err
	}
	// No standard handles of its own: it would get the monitor's, when they are set, in place of the console's.
	startup := &windows.StartupInfoEx{StartupInfo: windows.StartupInfo{Cb: uint32(unsafe.Sizeof(windows.StartupInfoEx{})), Flags: windows.STARTF_USESTDHANDLES},
		ProcThreadAttributeList: attributes.List()}
	line, err := windows.UTF16PtrFromString(windows.ComposeCommandLine([]string{exe, "setup-token"}))
	if err != nil {
		return 0, err
	}
	var block []uint16
	for _, entry := range cleanEnv(os.Environ()) {
		block = append(append(block, utf16.Encode([]rune(entry))...), 0)
	}
	block = append(block, 0)
	var info windows.ProcessInformation
	err = windows.CreateProcess(nil, line, nil, nil, false, windows.EXTENDED_STARTUPINFO_PRESENT|windows.CREATE_UNICODE_ENVIRONMENT, &block[0], nil, &startup.StartupInfo, &info)
	if err != nil {
		return 0, err
	}
	_ = windows.CloseHandle(info.Thread)
	return info.Process, nil
}

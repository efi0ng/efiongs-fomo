//go:build windows

package main

import (
	"bufio"
	"io"
	"strings"
	"syscall"
	"testing"
)

// Claim 2: a Ctrl-Break to the console group reaches the tool, which answers with status 7 after it recorded the
// interrupt; the launcher is still there to pass that status on.
func TestTheLauncherOutlivesACtrlBreakAndReturnsTheToolsStatus(t *testing.T) {
	c := newCheckout(t)
	cmd, out := c.command(t, []string{fakeWait + "=1"}, "faketool")
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if line, err := bufio.NewReader(stdout).ReadString('\n'); err != nil || strings.TrimSpace(line) != "ready" {
		t.Fatalf("the tool said %q (%v), want ready", line, err)
	}
	proc := syscall.NewLazyDLL("kernel32.dll").NewProc("GenerateConsoleCtrlEvent")
	if ok, _, err := proc.Call(1, uintptr(cmd.Process.Pid)); ok == 0 { // 1 is CTRL_BREAK_EVENT
		t.Fatalf("GenerateConsoleCtrlEvent: %v", err)
	}
	io.Copy(io.Discard, stdout)
	if code := exitCode(t, cmd); code != 7 {
		t.Errorf("exit status %d, want the tool's 7: the launcher ended with the interrupt or lost the status", code)
	}
	if rec := readRecord(t, out); !rec.Interrupted {
		t.Errorf("the tool missed the interrupt: %+v", rec)
	}
}

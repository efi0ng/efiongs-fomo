//go:build windows

package main

import (
	"bufio"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
)

const ctrlBreakEvent = 1

// sendCtrlBreak delivers Ctrl-Break to the console process group led by pid.
func sendCtrlBreak(t *testing.T, pid int) {
	t.Helper()
	proc := syscall.NewLazyDLL("kernel32.dll").NewProc("GenerateConsoleCtrlEvent")
	if ok, _, err := proc.Call(ctrlBreakEvent, uintptr(pid)); ok == 0 {
		t.Fatalf("GenerateConsoleCtrlEvent: %v", err)
	}
}

// Claim 7 (invariant: Ctrl-C reaches the harness, run outlives it, run exits with the harness's status): a Ctrl-Break
// to the console group reaches the harness, which answers with status 7 after it recorded the interrupt; run is still
// there to pass that status on, and a multi-line argument arrives whole.
func TestRunOutlivesACtrlBreakAndExitsWithTheHarnessStatus(t *testing.T) {
	s := placedProject(t, "[agents]\npackage = \"1.0.0\"\n")
	self, _ := os.Executable()
	r := s.realRun(t, "claude", []string{fakeWaitInterrupt + "=1"}, "--exe", self, "--", "-p", "two\nlines")
	r.cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
	stdout, err := r.cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := r.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(stdout).ReadString('\n') // the harness is waiting for the interrupt
	if err != nil || strings.TrimSpace(line) != "ready" {
		t.Fatalf("the harness said %q (%v), want ready", line, err)
	}
	sendCtrlBreak(t, r.cmd.Process.Pid)
	io.Copy(io.Discard, stdout)
	if code := exitCode(t, r.cmd); code != 7 {
		t.Errorf("exit status %d, want the harness's 7: run ended with the interrupt or lost the status", code)
	}
	rec := r.record(t)
	if !rec.Interrupted || !slices.Contains(rec.Args, "two\nlines") {
		t.Errorf("harness record %+v: it missed the interrupt, or the multi-line argument was cut", rec)
	}
}

// shimDir holds npm-style shims for a harness: claude.cmd names an .exe, opencode.cmd runs node.exe on a script, and
// plain/claude.cmd (ahead of it on the PATH) is a script that is no shim. Each program is a copy of the test binary, which plays the harness.
func shimDir(t *testing.T) (dir, script string) {
	t.Helper()
	dir = t.TempDir()
	self, _ := os.Executable()
	data, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	script = filepath.Join(dir, "cli.js")
	for name, content := range map[string][]byte{
		"tool.exe": data, "node.exe": data, "cli.js": nil,
		"claude.cmd":       []byte("@ECHO off\r\nendLocal & goto #_undefined_# 2>NUL || title %COMSPEC% & \"%dp0%\\tool.exe\"   %*\r\n"),
		"opencode.cmd":     []byte("@ECHO off\r\nIF EXIST \"%dp0%\\node.exe\" (\r\n  SET \"_prog=%dp0%\\node.exe\"\r\n)\r\nendLocal & goto #_undefined_# 2>NUL || title %COMSPEC% & \"%_prog%\"  \"%dp0%\\cli.js\" %*\r\n"),
		"plain/claude.cmd": []byte("@echo off\r\necho not an npm shim\r\n"),
	} {
		os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755)
		if err := os.WriteFile(filepath.Join(dir, name), content, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return dir, script
}

// Claim 8: an npm shim on the PATH starts the program it names (an .exe, or node.exe on its script), a multi-line
// argument arriving whole; a .cmd that is no shim is refused, naming --exe.
func TestRunStartsWhatAnNpmShimNamesAndRefusesAnyOtherCmd(t *testing.T) {
	dir, script := shimDir(t)
	onPath := []string{"PATH=" + dir + ";" + os.Getenv("PATH")}
	s := placedProject(t, "[agents]\npackage = \"1.0.0\"\n")

	exe := s.realRun(t, "claude", onPath, "--", "-p", "two\nlines")
	if err := exe.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if code := exitCode(t, exe.cmd); code != 0 {
		t.Fatalf("claude shim: exit %d", code)
	}
	if rec := exe.record(t); !slices.Contains(rec.Args, "two\nlines") || !slices.Contains(rec.Args, "--plugin-dir") {
		t.Errorf("claude shim: the harness got %q", rec.Args)
	}

	node := s.realRun(t, "opencode", onPath, "--", "-p", "two\nlines")
	if err := node.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if code := exitCode(t, node.cmd); code != 0 {
		t.Fatalf("opencode shim: exit %d", code)
	}
	if rec := node.record(t); len(rec.Args) == 0 || rec.Args[0] != script || !slices.Contains(rec.Args, "two\nlines") {
		t.Errorf("opencode shim: node.exe got %q, want the script %s first and the argument whole", rec.Args, script)
	}

	refused := s.realRun(t, "claude", []string{"PATH=" + filepath.Join(dir, "plain") + ";" + dir + ";" + os.Getenv("PATH")})
	var stderr strings.Builder
	refused.cmd.Stderr = &stderr
	if err := refused.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if code := exitCode(t, refused.cmd); code != exitFailed || !strings.Contains(stderr.String(), "--exe") {
		t.Errorf("a .cmd that is no shim: exit %d, stderr %q; want 3 naming --exe", code, stderr.String())
	}
	if _, err := os.Stat(refused.out); err == nil {
		t.Error("the refused .cmd started a program")
	}
}

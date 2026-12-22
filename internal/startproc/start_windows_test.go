//go:build windows

package startproc

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
)

const roleVar = "STARTPROC_TEST_ROLE"

const detachedProcess = 0x00000008

// TestMain makes the test binary, run again, act as the launcher (the parent) or as the program it starts.
func TestMain(m *testing.M) {
	switch os.Getenv(roleVar) {
	case "launcher":
		code, err := Start(os.Args[0], nil, append(os.Environ(), roleVar+"=program"))
		fmt.Printf("code=%d err=%v\n", code, err)
		os.Exit(0)
	case "program":
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		fmt.Printf("program read %q\n", strings.TrimSpace(line))
		os.Exit(7)
	}
	os.Exit(m.Run())
}

// A tool started by a GUI git client (no console) still reads the launcher's standard input, writes to its standard output,
// and its exit code is returned.
func TestStartWithoutAConsolePassesStreamsAndReturnsTheExitCode(t *testing.T) {
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), roleVar+"=launcher")
	cmd.Stdin = strings.NewReader("hello\n")
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: detachedProcess, HideWindow: true}
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("the launcher did not run: %v, %s", err, out)
	}
	want := "program read \"hello\"\ncode=7 err=<nil>\n"
	if got := strings.ReplaceAll(string(out), "\r\n", "\n"); got != want {
		t.Fatalf("launcher output %q, want %q", got, want)
	}
}

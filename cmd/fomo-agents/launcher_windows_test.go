//go:build windows

package main

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Claim 6 on Windows: install replaces .fomo-bin/fomo.exe while a program started from it is running, and that program
// keeps running. (A folder holding a running exe cannot be renamed, which is why the launcher is not in .fomo.)
func TestInstallReplacesALauncherThatIsRunning(t *testing.T) {
	next := []byte("the next launcher")
	s := pinnedSetup(t, next, next)
	self, _ := os.Executable()
	data, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(s.launcherFile()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.launcherFile(), data, 0o755); err != nil {
		t.Fatal(err)
	}
	child := exec.Command(s.launcherFile())
	child.Env = append(os.Environ(), holdRole+"=1")
	stdin, _ := child.StdinPipe()
	stdout, _ := child.StdoutPipe()
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	if line, err := bufio.NewReader(stdout).ReadString('\n'); err != nil || strings.TrimSpace(line) != "ready" {
		t.Fatalf("the running launcher said %q (%v)", line, err)
	}

	out, errs, code := s.run("install")
	if code != 0 {
		t.Fatalf("install while the launcher runs: exit %d\n%s%s", code, out, errs)
	}
	if got, _ := os.ReadFile(s.launcherFile()); string(got) != string(next) {
		t.Errorf("fomo.exe was not replaced (%d bytes)", len(got))
	}
	if child.ProcessState != nil {
		t.Error("the running launcher ended")
	}
	stdin.Close()
	if code := exitCode(t, child); code != 0 {
		t.Errorf("the running launcher exited %d", code)
	}
}

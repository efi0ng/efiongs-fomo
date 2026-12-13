//go:build !windows

package main

import (
	"os"
	"slices"
	"testing"
)

// Invariant: run replaces itself with the harness and exits with the harness's status. The same process id shows it
// is the same process; the status the parent sees is the one the harness chose.
func TestRunReplacesItselfAndExitsWithTheHarnessStatus(t *testing.T) {
	s := placedProject(t, "[agents]\npackage = \"1.0.0\"\n[agents.claude]\nmodel = \"opus\"\n")
	self, _ := os.Executable()
	r := s.realRun(t, "claude", []string{fakeExit + "=5"}, "--exe", self, "--exe-arg", "first", "--", "-p", "two\nlines")
	if err := r.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := r.cmd.Process.Pid
	if code := exitCode(t, r.cmd); code != 5 {
		t.Errorf("exit status %d, want the harness's 5", code)
	}
	rec := r.record(t)
	if rec.Pid != pid {
		t.Errorf("the harness ran as process %d, the tool was %d: run did not replace itself", rec.Pid, pid)
	}
	want := []string{"first", "--plugin-dir", s.fomo(), "--model", "opus", "-p", "two\nlines"}
	if !slices.Equal(rec.Args, want) {
		t.Errorf("harness arguments %q, want %q", rec.Args, want)
	}
}

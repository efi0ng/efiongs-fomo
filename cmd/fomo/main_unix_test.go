//go:build !windows

package main

import "testing"

// Claim 3: on Mac and Linux the launcher is replaced by the tool: the tool runs as the launcher's own process, so the
// terminal's signals reach it and the status the caller sees is the tool's.
func TestTheToolReplacesTheLauncher(t *testing.T) {
	c := newCheckout(t)
	cmd, out := c.command(t, []string{fakeExit + "=6"}, "faketool")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	if code := exitCode(t, cmd); code != 6 {
		t.Errorf("exit status %d, want the tool's 6", code)
	}
	if rec := readRecord(t, out); rec.Pid != pid {
		t.Errorf("the tool ran as process %d, the launcher was %d: it did not replace itself", rec.Pid, pid)
	}
}

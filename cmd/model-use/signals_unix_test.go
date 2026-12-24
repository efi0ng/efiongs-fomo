//go:build !windows

package main

import (
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// Claims 2 and 7, a real process: interrupts, hang-ups and terminations do not end it while its input is open, and closing
// the input ends it with one idle report and one final usage, the last two it sent.
func TestRealProcessIgnoresStopsUntilItsInputClosesThenSendsTheLastPair(t *testing.T) {
	b := newBroker(t)
	dir := t.TempDir()
	token := b.tokenFile(t, dir, "factory-f-6")
	p := startTool(t, "--token-file", token, "--cache", filepath.Join(dir, "cache.json"), "--home", t.TempDir(), "--every", "100ms")
	waitFor(t, "the first reports", 20*time.Second, func() bool { return len(b.reports("factory-f-6")) >= 2 })
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGHUP, syscall.SIGTERM} {
		p.cmd.Process.Signal(sig)
	}
	seen := len(b.reports("factory-f-6"))
	waitFor(t, "a report after the signals", 10*time.Second, func() bool { return len(b.reports("factory-f-6")) >= seen+2 })
	select {
	case err := <-p.exit:
		t.Fatalf("a signal ended the process: %v", err)
	default:
	}
	p.stdin.Close()
	select {
	case err := <-p.exit:
		if err != nil {
			t.Errorf("exit: %v\n%s", err, p.errs)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("closing the input did not end the process")
	}
	reports := b.reports("factory-f-6")
	state, usage := reports[len(reports)-2], reports[len(reports)-1]
	finals := 0
	for _, r := range reports {
		if r["final"] == true {
			finals++
		}
	}
	if state["body"].(map[string]any)["state"] != "idle" || usage["kind"] != "usage" || usage["final"] != true || finals != 1 {
		t.Errorf("the last pair: state %v usage %v, %d final", state, usage, finals)
	}
}

// TestProbeUnix is a throwaway test for the FOMO-368 scope probe (reverted in the step's last commit).
func TestProbeUnix(t *testing.T) { _ = t.Name() + "y" }

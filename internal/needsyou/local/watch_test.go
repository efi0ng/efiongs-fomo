package local

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A watch ends when the program file it started from has been replaced, so the next start runs the new code; while
// the file is the same it goes on.
func TestAWatchEndsWhenItsProgramIsReplaced(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "needs-you")
	write(t, exe, "old")
	replaced := ExecutableReplaced(exe)
	r := newRig(t)
	done := make(chan struct{})
	go func() {
		r.s.Watch(context.Background(), 5*time.Millisecond, func(Merged) {}, replaced)
		close(done)
	}()
	select {
	case <-done:
		t.Fatal("the watch ended while its program was unchanged")
	case <-time.After(150 * time.Millisecond):
	}
	next := exe + ".new"
	write(t, next, "new")
	if err := os.Rename(next, exe); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the watch kept running after its program was replaced")
	}
}

// A watch ended by a replaced program still waits for a delivery in progress, so nothing writes after it returns.
func TestAWatchWaitsForARunningDeliveryBeforeItReturns(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	sync := func(context.Context) (Merged, func(context.Context), error) {
		return Merged{}, func(context.Context) { close(started); <-release }, nil
	}
	done := make(chan struct{})
	go func() {
		watch(context.Background(), time.Hour, sync, slog.Default(), func(Merged) {}, func() bool {
			<-started
			return true
		})
		close(done)
	}()
	select {
	case <-done:
		t.Fatal("the watch returned while a delivery was still running")
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the watch did not return after the delivery ended")
	}
}

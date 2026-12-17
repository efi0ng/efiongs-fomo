//go:build !windows

package lease

import (
	"context"
	"os"
	"testing"
	"time"
)

// Claim: an interrupt releases the pod with removal at once, also when COMMAND ignores it, and the run ends as
// "stopped" with exit 4 within the grace (COMMAND is then killed).
func TestAnInterruptReleasesThePodAtOnceAlsoWhenCommandIgnoresIt(t *testing.T) {
	g := newRig(t, grant("pod-a", "prov"))
	g.settings.Command, g.settings.Grace = []string{os.Args[0], "ignore"}, 400*time.Millisecond
	ctx, interrupt := context.WithCancel(context.Background())
	var stoppedAt time.Time
	go func() {
		time.Sleep(300 * time.Millisecond) // COMMAND is running by now
		stoppedAt = time.Now()
		interrupt()
	}()
	rep := g.run(ctx)
	ended := time.Now()
	_, releases, _ := g.pool.snapshot()
	if rep.End != EndStopped || rep.ExitCode() != ExitStopped || len(releases) != 1 || !releases[0].Remove {
		t.Fatalf("report %+v, releases %+v", rep, releases)
	}
	if lag := g.pool.releasedAt[0].Sub(stoppedAt); lag > 200*time.Millisecond {
		t.Errorf("the pod was released %s after the interrupt: not before COMMAND's grace", lag)
	}
	if ended.Sub(stoppedAt) > 5*time.Second {
		t.Errorf("the run took %s to end: COMMAND, which ignores the interrupt, was not killed", ended.Sub(stoppedAt))
	}
	if rep.Pods[0].Ended != EndStopped {
		t.Errorf("pod: %+v", rep.Pods[0])
	}
}

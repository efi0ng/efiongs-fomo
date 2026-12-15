package main

import (
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/review/run"
)

// Claim: a cost marker is posted only for a run that leased a pod (it ran, or failed after leasing, a paid failure
// included); a refusal leased nothing and its result path may hold an earlier run's result.
func TestAMarkerIsPostedOnlyForARunThatLeasedAPod(t *testing.T) {
	for code, want := range map[int]bool{run.ExitRan: true, run.ExitNotRun: true, run.ExitRefused: false} {
		if got := leftACost(code); got != want {
			t.Errorf("exit %d: marker posted %v, want %v", code, got, want)
		}
	}
}

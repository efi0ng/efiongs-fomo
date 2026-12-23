package queue

import (
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
)

// The daemon's own update from the target leaves "Merge conflict": that is a conflict to the caretaker, while red tests
// and any other refusal keep the reason they had.
func TestCannotLandNamesAConflictAndLeavesOtherReasonsAlone(t *testing.T) {
	for name, tc := range map[string]struct {
		statuses []githubapp.Status
		want     string
	}{
		"the update found a conflict": {[]githubapp.Status{status("failure", "Merge conflict", 5)}, ConflictReason},
		"red tests":                   {[]githubapp.Status{status("failure", "Tests failed", 5)}, "its tests did not pass on this head (Tests failed)"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := (Candidate{PR: pullAt(1, head), Statuses: tc.statuses}).CannotLand(); got != tc.want {
				t.Errorf("CannotLand = %q, want %q", got, tc.want)
			}
		})
	}
}

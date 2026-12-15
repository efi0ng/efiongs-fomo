package needed_test

import (
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/review/needed"
)

// Claim 6: with deleted counted, a branch that only deletes code counts the deleted lines (excluded files and binary
// files still count nothing); without it deleting counts nothing, as before.
func TestCountingDeletedLinesMakesADeletionOnlyBranchCount(t *testing.T) {
	stat := "0\t40\tapp/old.go\n2\t3\tapp/b.go\n0\t99\tdocs/a.md\n-\t-\timg.png\n"
	for deleted, want := range map[bool]int{false: 2, true: 45} {
		if got := needed.Count(stat, []string{"docs/"}, deleted); got != want {
			t.Errorf("deleted=%v: %d, want %d", deleted, got, want)
		}
	}
}

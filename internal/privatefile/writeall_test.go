package privatefile_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/privatefile"
)

// Claim: when one of several files cannot be replaced, every old one holds what it held, a new one is not left, and no
// staged file stays.
func TestAWriteThatFailsPartWayLeavesEveryOldFileWhole(t *testing.T) {
	dir := t.TempDir()
	old, fresh, blocked := filepath.Join(dir, "old"), filepath.Join(dir, "fresh"), filepath.Join(dir, "blocked")
	if err := os.WriteFile(old, []byte("before"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(blocked, []byte("before"), 0o600); err != nil {
		t.Fatal(err)
	}
	// The first two are replaced, the third cannot be.
	defer privatefile.FailRename(blocked)()
	err := privatefile.WriteAll([]privatefile.File{{Path: old, Data: []byte("after")}, {Path: fresh, Data: []byte("new")}, {Path: blocked, Data: []byte("new")}})
	if err == nil {
		t.Fatal("the failure went unsaid")
	}
	if got, _ := os.ReadFile(old); string(got) != "before" {
		t.Errorf("the old file holds %q", got)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 2 {
		t.Errorf("left behind: %v", entries)
	}
}

package privatefile

import (
	"os"
	"path/filepath"
	"testing"
)

// Only the user can read the file while it is staged, with its content in it, and once it is in place: on Windows too
// (a mode means nothing there, so the access list is read).
func TestOnlyTheUserReadsTheFileStagedOrInPlace(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent.json")
	staged := false
	err := write(path, []byte("secret"), nil, func(stage string) {
		staged = true
		if got, _ := os.ReadFile(stage); string(got) != "secret" {
			t.Errorf("the stage holds %q when the rights are read", got)
		}
		onlyUser(t, stage)
	})
	if err != nil || !staged {
		t.Fatalf("written %v, staged %v", err, staged)
	}
	onlyUser(t, path)
}

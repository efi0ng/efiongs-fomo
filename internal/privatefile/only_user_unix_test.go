//go:build !windows

package privatefile

import (
	"os"
	"testing"
)

// onlyUser fails the test unless nobody but the file's user can read, write or enter it.
func onlyUser(t *testing.T, path string) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		t.Errorf("%s has mode %v: others may read it", path, info.Mode().Perm())
	}
}

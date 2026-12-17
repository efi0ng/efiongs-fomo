package callerkey_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/callerkey"
)

// A key made when missing is a private key the next call reads back unchanged, in a folder made for it.
func TestAKeyIsMadeOnceAndReadBack(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ssh", "dev-pod")
	made, err := callerkey.Ensure(path)
	if err != nil || !bytes.Contains(made, []byte("PRIVATE KEY")) {
		t.Fatalf("made: %v, %q", err, made)
	}
	again, err := callerkey.Ensure(path)
	if err != nil || !bytes.Equal(made, again) {
		t.Fatalf("read back: %v", err)
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(got, made) {
		t.Error("the file is not the key")
	}
}

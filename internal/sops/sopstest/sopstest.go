// Package sopstest gives a test the pinned sops that `go run ./internal/sops/install` put in the cache. It downloads
// nothing: with FOMO_REQUIRE_SOPS set (the check workflow) a missing one fails the test, else the test is skipped.
package sopstest

import (
	"errors"
	"os"
	"runtime"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/machinedir"
	"github.com/efi0ng/efiongs-fomo/internal/sops"
)

// Program is the pinned sops's bytes. Call it before the test changes the environment's folders.
func Program(t *testing.T) []byte {
	t.Helper()
	path, err := sops.Install(machinedir.Current(), runtime.GOARCH, func(string) ([]byte, error) {
		return nil, errors.New("not in the cache: run `go run ./internal/sops/install`")
	})
	if err != nil {
		if os.Getenv("FOMO_REQUIRE_SOPS") != "" {
			t.Fatal(err)
		}
		t.Skip(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

package sops_test

import (
	"io/fs"
	"path/filepath"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/machinedir"
	"github.com/efi0ng/efiongs-fomo/internal/sops"
)

// Claim: a download with another sha-256 than the pin's is refused and kept nowhere, so it can never run.
func TestADownloadWithAnotherChecksumIsNeverKept(t *testing.T) {
	home := t.TempDir()
	system := machinedir.System{GOOS: "linux", Getenv: func(string) string { return "" }, Home: func() (string, error) { return home, nil }}
	path, err := sops.Install(system, "amd64", func(string) ([]byte, error) { return []byte("#!/bin/sh\necho another\n"), nil })
	if err == nil || path != "" {
		t.Fatal("another program was accepted:", path, err)
	}
	filepath.WalkDir(home, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			t.Error("the refused download was kept:", p)
		}
		return nil
	})
}

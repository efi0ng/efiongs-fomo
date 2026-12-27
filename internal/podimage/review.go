package main

import (
	"os"
	"path/filepath"

	"github.com/efi0ng/efiongs-fomo/internal/review/config"
)

// The review settings the workflow runs in the Factory's image.
const reviewFile = "review.toml"

// writeReview puts each command of a review's settings that needs no model into dir, one file each, so the workflow runs the
// commands as they are written and never a copy of them.
func writeReview(path, dir string) error {
	c, err := config.Load(path)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for name, command := range map[string]string{
		"setup": c.Commands.Setup, "install": c.Commands.Install, "check": c.Commands.Check,
		"report": c.Commands.Report, "test": c.Entries()[0].Command,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(command), 0o644); err != nil {
			return err
		}
	}
	return nil
}

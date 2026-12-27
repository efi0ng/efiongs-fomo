package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/efi0ng/efiongs-fomo/command"
	"github.com/efi0ng/efiongs-fomo/internal/githooks/repo"
	"github.com/efi0ng/efiongs-fomo/internal/planworktree"
)

// turnHooksOn runs `hooks on` for the main checkout when its factory.toml asks for the Factory's hooks. It runs the
// checkout's own launcher, which is what the hooks themselves run.
func turnHooksOn(e env, main string) error {
	file := filepath.Join(main, "factory.toml")
	text, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	if declared, err := repo.Declared(string(text)); err != nil || !declared {
		return err
	}
	launcher := planworktree.Binary(main, runtime.GOOS)
	if _, err := os.Stat(launcher); err != nil {
		return fmt.Errorf("the hooks cannot be turned on: %s is missing: run fomo-agents install in %s", launcher, main)
	}
	out, err := command.New(launcher, "hooks", "on", main).CombinedOutput()
	words := strings.TrimSpace(string(out))
	if err != nil {
		return fmt.Errorf("the hooks could not be turned on (%w):\n%s", err, words)
	}
	fmt.Fprintln(e.stderr, words)
	return nil
}

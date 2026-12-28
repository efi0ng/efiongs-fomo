package githooks

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"

	"github.com/efi0ng/efiongs-fomo/internal/githooks/repo"
	"github.com/efi0ng/efiongs-fomo/internal/launcher"
)

// On turns the hooks on for the clone that holds dir: it writes the hook files into the git folder every worktree
// shares. It changes no git setting, and it writes nothing when it refuses. Running it again changes nothing.
func On(dir string, out io.Writer) error {
	c, err := repo.Locate(dir)
	if err != nil {
		return err
	}
	if _, err := loadTable(c.Main); err != nil {
		return err
	}
	var problems []error
	files, err := c.HooksPathFiles()
	if err != nil {
		return err
	}
	for _, file := range files {
		problems = append(problems, fmt.Errorf("core.hooksPath is set in %s, so git would not run the hooks; remove it with: git config --file \"%s\" --unset-all core.hooksPath", file, file))
	}
	var missing, present []string
	for _, event := range repo.Events {
		path := filepath.Join(c.HooksDir(), event)
		have, err := repo.ReadHook(path)
		switch {
		case err != nil:
			problems = append(problems, err)
		case have != hookScript(event):
			missing = append(missing, event)
		default:
			present = append(present, path)
		}
	}
	if len(problems) > 0 {
		return errors.Join(problems...)
	}
	// A copied or restored clone can lose the executable bit, and git then skips the hook.
	for _, path := range present {
		if err := os.Chmod(path, 0o755); err != nil {
			return err
		}
	}
	for _, event := range missing {
		if err := writeHook(filepath.Join(c.HooksDir(), event), hookScript(event)); err != nil {
			return err
		}
	}
	state := "on"
	if len(missing) == 0 {
		state = "already on"
	}
	fmt.Fprintf(out, "hooks: %s in %s\n", state, c.HooksDir())
	if _, err := os.Stat(filepath.Join(c.Main, launcher.BinDir, launcher.Name(runtime.GOOS))); err != nil {
		fmt.Fprintf(out, "hooks: warning: no launcher at %s, so every commit and push is refused; run the first-download script (first-download.sh or .ps1 of the newest efiongs-fomo release) in %s\n",
			filepath.Join(c.Main, launcher.BinDir, "fomo"), c.Main)
	}
	return nil
}

// writeHook replaces the file in one step, so a git command running meanwhile never reads half a hook.
func writeHook(path, text string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".fomo-hook.")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, werr := tmp.WriteString(text)
	if err := errors.Join(werr, tmp.Close()); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o755); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

package githooks

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/efi0ng/efiongs-fomo/internal/githooks/repo"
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
	var missing []string
	for _, event := range repo.Events {
		path := filepath.Join(c.HooksDir(), event)
		have, err := repo.ReadHook(path)
		switch {
		case err != nil:
			problems = append(problems, err)
		case have != hookScript(event):
			missing = append(missing, event)
		default:
			// A copied or restored clone can lose the executable bit, and git then skips the hook.
			if err := os.Chmod(path, 0o755); err != nil {
				return err
			}
		}
	}
	if len(problems) > 0 {
		return errors.Join(problems...)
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

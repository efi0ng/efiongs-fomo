// Package repo is what a git repository holds of the Factory's hooks: where a clone's folders are, whether its
// factory.toml asks for hooks, and whether git would run them. It is a package of its own so that the tools that only
// ask these questions do not carry the hooks' scans.
package repo

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/efi0ng/efiongs-fomo/command"
)

// repositoryVariables are the ones that hold for one repository alone (`git rev-parse --local-env-vars`, and the
// namespace): where it, its index and its objects are, and the settings `git -c` gave. git sets some of them for a hook;
// a git started for another folder must not inherit them, or it acts on the hook's repository or settings.
var repositoryVariables = []string{
	"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR", "GIT_OBJECT_DIRECTORY",
	"GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_PREFIX", "GIT_NAMESPACE", "GIT_IMPLICIT_WORK_TREE",
	"GIT_CONFIG", "GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT", "GIT_GRAFT_FILE", "GIT_NO_REPLACE_OBJECTS",
	"GIT_REPLACE_REF_BASE", "GIT_SHALLOW_FILE",
}

// Environ is this process's environment without repositoryVariables.
func Environ() []string {
	return slices.DeleteFunc(os.Environ(), func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		name = strings.ToUpper(name)
		// GIT_CONFIG_COUNT's settings are numbered.
		return slices.Contains(repositoryVariables, name) || strings.HasPrefix(name, "GIT_CONFIG_KEY_") || strings.HasPrefix(name, "GIT_CONFIG_VALUE_")
	})
}

// Git runs git on the folder dir, whatever repository the environment names, and returns what it printed.
func Git(dir string, args ...string) (string, error) {
	cmd := command.New("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = Environ()
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	if err := cmd.Run(); err != nil {
		return out.String(), fmt.Errorf("git %s: %w %s", strings.Join(args, " "), err, strings.TrimSpace(errs.String()))
	}
	return out.String(), nil
}

// Clone is where a git event happens: the main checkout, the git folder its worktrees share, and the worktree itself.
type Clone struct {
	Main, Common, Worktree string
}

// HooksDir is the folder every worktree of the clone takes its hooks from.
func (c Clone) HooksDir() string { return filepath.Join(c.Common, "hooks") }

// Locate finds the clone that holds dir.
func Locate(dir string) (Clone, error) {
	out, err := Git(dir, "rev-parse", "--path-format=absolute", "--show-toplevel", "--git-common-dir")
	lines := strings.Split(strings.TrimRight(out, "\r\n"), "\n")
	if err != nil || len(lines) != 2 {
		return Clone{}, fmt.Errorf("%s is not in a git work tree: %v", dir, err)
	}
	c := Clone{Worktree: filepath.FromSlash(strings.TrimSpace(lines[0])), Common: filepath.FromSlash(strings.TrimSpace(lines[1]))}
	// The hook files find the main checkout from their own place, so the git folder must be inside it.
	if filepath.Base(c.Common) != ".git" {
		return Clone{}, fmt.Errorf("the git folder %s is not a main checkout's .git, which the hooks need: use an ordinary clone", c.Common)
	}
	c.Main = filepath.Dir(c.Common)
	return c, nil
}

// worktrees are the checkouts of the clone that are there on disk.
func (c Clone) worktrees() ([]string, error) {
	// -z: a folder's name may hold a newline.
	out, err := Git(c.Main, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return nil, err
	}
	var folders []string
	for _, field := range strings.Split(out, "\x00") {
		if folder, ok := strings.CutPrefix(field, "worktree "); ok {
			if _, err := os.Stat(folder); err == nil {
				folders = append(folders, filepath.FromSlash(folder))
			}
		}
	}
	return folders, nil
}

// HooksPathFiles are the git config files that set core.hooksPath for any worktree of the clone: while one does, git
// does not look in the clone's own hooks folder.
func (c Clone) HooksPathFiles() ([]string, error) {
	folders, err := c.worktrees()
	if err != nil {
		return nil, err
	}
	var files []string
	for _, folder := range folders {
		out, err := Git(folder, "config", "--null", "--show-origin", "--get-all", "core.hooksPath")
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			continue // not set
		}
		if err != nil {
			return nil, err
		}
		fields := strings.Split(out, "\x00")
		for i := 0; i+1 < len(fields); i += 2 {
			file, ok := strings.CutPrefix(fields[i], "file:")
			if !ok {
				continue // given on a command line or in the environment, which no file holds
			}
			file = filepath.FromSlash(file)
			if !filepath.IsAbs(file) {
				file = filepath.Join(folder, file)
			}
			if !slices.Contains(files, file) {
				files = append(files, file)
			}
		}
	}
	return files, nil
}

package githooks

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

// repositoryVariables are the ones that point git at a repository, its index or its objects. git sets some of them for
// a hook; a git started for another folder must not inherit them, or it acts on the hook's repository.
var repositoryVariables = []string{
	"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR", "GIT_OBJECT_DIRECTORY",
	"GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_PREFIX", "GIT_NAMESPACE", "GIT_IMPLICIT_WORK_TREE",
}

// ownEnviron is this process's environment without repositoryVariables.
func ownEnviron() []string {
	return slices.DeleteFunc(os.Environ(), func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		return slices.Contains(repositoryVariables, strings.ToUpper(name))
	})
}

// git runs git on the folder dir, whatever repository the environment names, and returns what it printed.
func git(dir string, args ...string) (string, error) {
	cmd := command.New("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = ownEnviron()
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	if err := cmd.Run(); err != nil {
		return out.String(), fmt.Errorf("git %s: %w %s", strings.Join(args, " "), err, strings.TrimSpace(errs.String()))
	}
	return out.String(), nil
}

// clone is where a git event happens: the main checkout, the git folder its worktrees share, and the worktree itself.
type clone struct {
	main, common, worktree string
}

func (c clone) hooksDir() string { return filepath.Join(c.common, "hooks") }

func locate(dir string) (clone, error) {
	out, err := git(dir, "rev-parse", "--path-format=absolute", "--show-toplevel", "--git-common-dir")
	lines := strings.Split(strings.TrimRight(out, "\r\n"), "\n")
	if err != nil || len(lines) != 2 {
		return clone{}, fmt.Errorf("%s is not in a git work tree: %v", dir, err)
	}
	c := clone{worktree: filepath.FromSlash(strings.TrimSpace(lines[0])), common: filepath.FromSlash(strings.TrimSpace(lines[1]))}
	// The hook files find the main checkout from their own place, so the git folder must be inside it.
	if filepath.Base(c.common) != ".git" {
		return clone{}, fmt.Errorf("the git folder %s is not a main checkout's .git, which the hooks need: use an ordinary clone", c.common)
	}
	c.main = filepath.Dir(c.common)
	return c, nil
}

// worktrees are the checkouts of the clone that are there on disk.
func (c clone) worktrees() ([]string, error) {
	out, err := git(c.main, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, err
	}
	var folders []string
	for _, line := range strings.Split(out, "\n") {
		if folder, ok := strings.CutPrefix(strings.TrimRight(line, "\r"), "worktree "); ok {
			if _, err := os.Stat(folder); err == nil {
				folders = append(folders, filepath.FromSlash(folder))
			}
		}
	}
	return folders, nil
}

// hooksPathFiles are the git config files that set core.hooksPath for any worktree of the clone: while one does, git
// does not look in the clone's own hooks folder.
func (c clone) hooksPathFiles() ([]string, error) {
	folders, err := c.worktrees()
	if err != nil {
		return nil, err
	}
	var files []string
	for _, folder := range folders {
		out, err := git(folder, "config", "--null", "--show-origin", "--get-all", "core.hooksPath")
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

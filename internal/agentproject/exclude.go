package agentproject

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/command"
	"github.com/efi0ng/efiongs-fomo/internal/launcher"
)

func gitIn(root string, args ...string) (string, int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := command.Context(ctx, "git", append([]string{"-C", root}, args...)...)
	out, err := cmd.Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return strings.TrimSpace(string(out)), exit.ExitCode(), nil
	}
	return strings.TrimSpace(string(out)), 0, err
}

// Exclude keeps .fomo and its siblings (.fomo.lock, the running-release note .fomo.running, and the swap's .fomo.new and .fomo.old) and the launcher's folder
// .fomo-bin out of git: for each of /.fomo, /.fomo.* and /.fomo-bin that no ignore rule (.gitignore, the exclude file or the user's global one) covers, it adds one
// line to the clone's exclude file, unless that exact line is there. Call it before the lock file is created and
// before the swap, so git never sees a sibling. It reads the file right before it appends, so two runs at once add a
// line twice only in the instant between that read and the append. The path comes from git, so it is right in a
// worktree, where .git is a file. A folder that is not in a git repository gets a note and nothing else. Root must be
// the repository's top level: the lines are anchored there.
func Exclude(root string) (note string, err error) {
	path, code, err := gitIn(root, "rev-parse", "--git-path", "info/exclude")
	if err != nil {
		return "", fmt.Errorf("git: %w", err)
	}
	if code != 0 {
		return "not in a git repository; no ignore entry for " + Dir, nil
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}
	old, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	have := map[string]bool{}
	for _, l := range strings.Split(string(old), "\n") {
		have[strings.TrimSpace(l)] = true
	}
	var add string
	for _, e := range []struct {
		line   string
		probes []string // the line is added unless every one is covered
	}{
		{"/" + Dir, []string{Dir + "/" + recordFile}},
		{"/" + Dir + ".*", []string{LockFile, Dir + ".new/" + recordFile, Dir + ".old/" + recordFile}},
		{"/" + launcher.BinDir, []string{launcher.BinDir + "/fomo"}},
	} {
		covered := true
		for _, probe := range e.probes {
			_, code, err := gitIn(root, "check-ignore", "-q", probe)
			if err != nil {
				return "", fmt.Errorf("git check-ignore: %w", err)
			}
			if code != 0 && code != 1 {
				return "", fmt.Errorf("git check-ignore exited %d", code)
			}
			covered = covered && code == 0
		}
		if covered {
			continue
		}
		if !have[e.line] {
			add += e.line + "\n"
		}
	}
	if add == "" {
		return "", nil
	}
	if len(old) > 0 && old[len(old)-1] != '\n' {
		add = "\n" + add
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return "", err
	}
	if _, err := f.WriteString(add); err != nil {
		f.Close()
		return "", err
	}
	return "", f.Close()
}

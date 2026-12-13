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
)

func gitIn(root string, args ...string) (string, int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", root}, args...)...)
	out, err := cmd.Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return strings.TrimSpace(string(out)), exit.ExitCode(), nil
	}
	return strings.TrimSpace(string(out)), 0, err
}

// Exclude keeps .fomo out of git: when no ignore rule (.gitignore, the exclude file or the user's global one)
// covers it, it adds one line to the clone's exclude file. The path comes from git, so it is right in a worktree,
// where .git is a file. A folder that is not in a git repository gets a note and nothing else.
func Exclude(root string) (note string, err error) {
	path, code, err := gitIn(root, "rev-parse", "--git-path", "info/exclude")
	if err != nil {
		return "", fmt.Errorf("git: %w", err)
	}
	if code != 0 {
		return "not in a git repository; no ignore entry for " + Dir, nil
	}
	_, code, err = gitIn(root, "check-ignore", "-q", Dir+"/"+recordFile)
	if err != nil {
		return "", fmt.Errorf("git check-ignore: %w", err)
	}
	switch code {
	case 0:
		return "", nil
	case 1:
	default:
		return "", fmt.Errorf("git check-ignore exited %d", code)
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	old, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	line := "/" + Dir + "\n"
	if len(old) > 0 && old[len(old)-1] != '\n' {
		line = "\n" + line
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return "", err
	}
	if _, err := f.WriteString(line); err != nil {
		f.Close()
		return "", err
	}
	return "", f.Close()
}

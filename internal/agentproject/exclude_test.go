package agentproject

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "core.hooksPath=/dev/null"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@e.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@e.com", "GIT_CONFIG_GLOBAL=/dev/null")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func exclusions(t *testing.T, dir string) string {
	t.Helper()
	path := strings.TrimSpace(git(t, dir, "rev-parse", "--git-path", "info/exclude"))
	if !filepath.IsAbs(path) {
		path = filepath.Join(dir, path)
	}
	data, _ := os.ReadFile(path)
	return string(data)
}

func TestExcludeIsWrittenOnceFromAWorktreeAndNotWhereGitignoreCoversIt(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	clone := t.TempDir()
	git(t, clone, "init", "-q", "-b", "main")
	git(t, clone, "commit", "-q", "--allow-empty", "-m", "c")
	tree := filepath.Join(t.TempDir(), "wt")
	git(t, clone, "worktree", "add", "-q", "-b", "plan", tree)
	if _, err := os.Stat(filepath.Join(tree, ".git")); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		os.MkdirAll(filepath.Join(tree, Dir), 0o755)
		os.WriteFile(filepath.Join(tree, Dir, "placed.json"), []byte("{}"), 0o644)
		// The swap's folders, as a run or a killed run leaves them.
		for _, swap := range []string{Dir + ".new", Dir + ".old"} {
			os.MkdirAll(filepath.Join(tree, swap), 0o755)
			os.WriteFile(filepath.Join(tree, swap, "half"), []byte("x"), 0o644)
		}
		if note, err := Exclude(tree); err != nil || note != "" {
			t.Fatalf("exclude: %q %v", note, err)
		}
	}
	if got := exclusions(t, tree); strings.Count(got, "/.fomo\n") != 1 || strings.Count(got, "/.fomo.new\n") != 1 || strings.Count(got, "/.fomo.old\n") != 1 {
		t.Errorf("each entry must be there once, in the clone's exclude file (one entry covers every worktree):\n%s", got)
	}
	if got := git(t, clone, "status", "--porcelain"); got != "" {
		t.Errorf("the clone sees .fomo: %s", got)
	}
	if got := git(t, tree, "status", "--porcelain"); got != "" {
		t.Errorf("the worktree sees .fomo: %s", got)
	}

	covered := t.TempDir()
	git(t, covered, "init", "-q")
	os.WriteFile(filepath.Join(covered, ".gitignore"), []byte(".fomo/\n"), 0o644)
	os.MkdirAll(filepath.Join(covered, Dir), 0o755)
	os.WriteFile(filepath.Join(covered, Dir, "placed.json"), []byte("{}"), 0o644)
	if _, err := Exclude(covered); err != nil {
		t.Fatal(err)
	}
	if got := exclusions(t, covered); strings.Contains(got, "/.fomo\n") {
		t.Errorf("an entry was added although .gitignore covers .fomo/:\n%s", got)
	}

	if note, err := Exclude(t.TempDir()); err != nil || !strings.Contains(note, "not in a git repository") {
		t.Errorf("outside git: %q %v", note, err)
	}
}

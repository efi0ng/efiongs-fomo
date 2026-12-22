// Package agentpkgtest builds a stand-in package repository for tests: a local bare repository with the commits,
// tags and branches a test asks for.
package agentpkgtest

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/efi0ng/efiongs-fomo/command"
)

// Commit is one commit: the whole tree (Files, by path), and the tag and branch to put on it, either may be empty.
type Commit struct {
	Tag, Branch string
	Files       map[string]string
}

// NewRepo returns the path of a bare repository holding the commits in order.
func NewRepo(t testing.TB, commits ...Commit) string {
	t.Helper()
	root := t.TempDir()
	work, bare := filepath.Join(root, "work"), filepath.Join(root, "bare.git")
	git := func(dir string, args ...string) {
		t.Helper()
		cmd := command.New("git", append([]string{"-c", "core.hooksPath=/dev/null", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	git(work, "init", "-q", "-b", "main")
	for i, c := range commits {
		entries, _ := os.ReadDir(work)
		for _, e := range entries {
			if e.Name() != ".git" {
				os.RemoveAll(filepath.Join(work, e.Name()))
			}
		}
		for path, text := range c.Files {
			full := filepath.Join(work, path)
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		git(work, "add", "-A")
		git(work, "commit", "-q", "--allow-empty", "-m", "commit "+string(rune('a'+i)))
		if c.Tag != "" {
			git(work, "tag", c.Tag)
		}
		if c.Branch != "" {
			git(work, "branch", "-f", c.Branch, "HEAD")
		}
	}
	git(root, "clone", "-q", "--bare", work, bare)
	return bare
}

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const shipLines = `[[daemon.release]]
name = "shipped"
prefix = "v"
changes = "ship"
changelog = "SHIPPED.md"
touched_by = "app/"
when = "landing"
`

// Claim: a branch that changes a release line's code is refused for the change file it lacks (naming the path) and for a first
// line that is no step (naming the file); it passes once each line has its file; --check judges only the files named.
func TestChangeFilesNamesTheMissingFileAndTheMalformedOneAndPassesWhenBothAreRight(t *testing.T) {
	root := t.TempDir()
	origin, repo := filepath.Join(root, "origin.git"), filepath.Join(root, "repo")
	gitIn(t, root, "init", "-q", "--bare", "-b", "main", origin)
	gitIn(t, root, "clone", "-q", origin, repo)
	put := func(name, text string) {
		t.Helper()
		path := filepath.Join(repo, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("factory.toml", shipLines)
	put("ship/README.md", "what a change file holds\n")
	gitIn(t, repo, "add", "-A")
	gitIn(t, repo, "commit", "-q", "-m", "base")
	gitIn(t, repo, "push", "-q", "origin", "HEAD:main")
	gitIn(t, repo, "switch", "-q", "-c", "wip/p1")
	put("app/code.go", "package app\n")
	gitIn(t, repo, "add", "-A")
	gitIn(t, repo, "commit", "-q", "-m", "code")

	check := func(args ...string) (int, string) {
		t.Helper()
		var out, errs bytes.Buffer
		code := run(append([]string{"change-files"}, args...), &out, &errs, noEnv)
		return code, out.String() + errs.String()
	}
	if code, got := check(repo, "main", "p1"); code != 1 || !strings.Contains(got, "has no change file: add ship/p1.md ") {
		t.Errorf("missing file: exit %d, %q", code, got)
	}
	put("ship/p1.md", "SOMETIMES\nnotes\n")
	gitIn(t, repo, "add", "-A")
	gitIn(t, repo, "commit", "-q", "-m", "change file")
	if code, got := check(repo, "main", "p1"); code != 1 || strings.TrimSpace(got) != "ship/p1.md: the first line must be one of MAJOR, MINOR, PATCH, not 'SOMETIMES'." {
		t.Errorf("bad first line: exit %d, %q", code, got)
	}
	put("ship/p1.md", "MINOR\nnotes\n")
	gitIn(t, repo, "add", "-A")
	gitIn(t, repo, "commit", "-q", "-m", "fix change file")
	if code, got := check(repo, "main", "p1"); code != 0 || got != "" {
		t.Errorf("a complete branch: exit %d, %q", code, got)
	}
	// the commit is read, not the worktree; a deleted change file satisfies nothing; a name git would quote is read exactly
	put("ship/p1.md", "SOMETIMES\nuncommitted\n")
	if code, got := check(repo, "main", "p1"); code != 0 || got != "" {
		t.Errorf("an uncommitted edit was read: exit %d, %q", code, got)
	}
	gitIn(t, repo, "checkout", "-q", "--", "ship/p1.md")
	put("app/é.go", "package app\n")
	put("ship/é.md", "SOMETIMES\nnotes\n")
	gitIn(t, repo, "add", "-A")
	gitIn(t, repo, "commit", "-q", "-m", "odd names")
	if code, got := check(repo, "main", "p1"); code != 1 || !strings.Contains(got, "ship/é.md: the first line") {
		t.Errorf("a non-ASCII change file: exit %d, %q", code, got)
	}
	gitIn(t, repo, "rm", "-q", "ship/p1.md", "ship/é.md")
	gitIn(t, repo, "commit", "-q", "-m", "delete the change files")
	if code, got := check(repo, "main", "p1"); code != 1 || !strings.Contains(got, "has no change file: add ship/p1.md ") {
		t.Errorf("a deleted change file satisfied the check: exit %d, %q", code, got)
	}
	put("ship/p1.md", "MINOR\nnotes\n")
	put("ship/empty.md", "PATCH\n")
	if code, got := check("--check", filepath.Join(repo, "ship", "p1.md"), filepath.Join(repo, "ship", "empty.md")); code != 1 || !strings.Contains(got, "empty.md: no notes below the PATCH line.") || strings.Contains(got, "p1.md") {
		t.Errorf("--check: exit %d, %q", code, got)
	}
	if code, _ := check(repo); code != 2 {
		t.Errorf("a wrong command line: exit %d", code)
	}
}

package planworktree

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/gitfixture"
)

func warning(main, base string) string {
	var b bytes.Buffer
	WarnMainCheckout(&b, main, base)
	return b.String()
}

func TestACleanMainCheckoutPrintsNothingAndIsLeftAsItWas(t *testing.T) {
	p := gitfixture.New(t, map[string]string{"a.txt": "a"}, nil)
	gitfixture.Write(t, p.Main, ".gitignore", "*.log\n")
	gitfixture.Git(t, p.Main, "add", ".gitignore")
	gitfixture.Git(t, p.Main, "commit", "-m", "ignore")
	gitfixture.Git(t, p.Main, "push", "origin", "main")
	gitfixture.Write(t, p.Main, "run.log", "ignored")
	index := filepath.Join(p.Main, ".git", "index")
	before, err := os.Stat(index)
	if err != nil {
		t.Fatal(err)
	}
	if got := warning(p.Main, "main"); got != "" {
		t.Errorf("clean checkout printed %q", got)
	}
	// A touched file makes a plain `git status` refresh and rewrite the index; the check must not.
	gitfixture.Write(t, p.Main, "a.txt", "a")
	_ = warning(p.Main, "main")
	after, _ := os.Stat(index)
	if !after.ModTime().Equal(before.ModTime()) || exists(filepath.Join(p.Main, ".git", "index.lock")) {
		t.Errorf("the check wrote in the main checkout: index %v -> %v", before.ModTime(), after.ModTime())
	}
}

func TestChangedAndUntrackedFilesAreNamedIgnoredOnesAreNot(t *testing.T) {
	p := gitfixture.New(t, map[string]string{"a.txt": "a", "b.txt": "b", ".gitignore": "*.log\n"}, nil)
	gitfixture.Write(t, p.Main, "a.txt", "changed")
	gitfixture.Write(t, p.Main, "b.txt", "staged")
	gitfixture.Git(t, p.Main, "add", "b.txt")
	gitfixture.Write(t, p.Main, "new/c.txt", "c")
	gitfixture.Write(t, p.Main, "run.log", "ignored")
	got := warning(p.Main, "main")
	for _, want := range []string{"warning: the main checkout " + p.Main + " has\n", "a.txt", "b.txt", "new/c.txt", "3 changed or untracked files",
		"Move to your worktree, and restore here, only files this session or the agents it ran wrote (check their reports).\n" +
			"Leave the rest and name them in your report: they may be the owner's or another session's.\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
	if strings.Contains(got, "run.log") {
		t.Errorf("an ignored file is named:\n%s", got)
	}
	for i := range 12 {
		gitfixture.Write(t, p.Main, fmt.Sprintf("many/f%02d.txt", i), "x")
	}
	if got := warning(p.Main, "main"); !strings.Contains(got, "and 5 more") || strings.Count(got, ".txt") != 10 {
		t.Errorf("want 10 paths and `and 5 more`:\n%s", got)
	}
}

func TestLocalCommitsAnotherBranchAndADetachedHeadAreReported(t *testing.T) {
	p := gitfixture.New(t, map[string]string{"a.txt": "a"}, nil)
	gitfixture.Write(t, p.Main, "a.txt", "two")
	gitfixture.Git(t, p.Main, "commit", "-qam", "local")
	if got := warning(p.Main, "main"); !strings.Contains(got, "1 commit(s) not on origin/main") {
		t.Errorf("local commit:\n%s", got)
	}
	gitfixture.Git(t, p.Main, "switch", "-q", "-c", "side", "origin/main")
	if got := warning(p.Main, "main"); !strings.Contains(got, "branch side checked out, not main") {
		t.Errorf("other branch:\n%s", got)
	}
	gitfixture.Git(t, p.Main, "switch", "-q", "--detach", "origin/main")
	if got := warning(p.Main, "main"); !strings.Contains(got, "a detached head, not main") {
		t.Errorf("detached head:\n%s", got)
	}
}

func TestTheMainCheckoutIsFoundFromAWorktreeAndAGitFailureIsOneLine(t *testing.T) {
	p := gitfixture.New(t, map[string]string{"a.txt": "a"}, nil)
	tree := filepath.Join(p.Root, "worktrees", "one")
	gitfixture.Git(t, p.Main, "worktree", "add", "-b", "wip/one", tree, "main")
	if got, err := MainCheckout(tree); err != nil || got != p.Main {
		t.Errorf("from a worktree: %q, %v; want %q", got, err, p.Main)
	}
	got := warning(t.TempDir(), "main")
	if !strings.HasPrefix(got, "warning: the main checkout could not be checked: ") || strings.Count(got, "\n") != 1 {
		t.Errorf("want one could-not-be-checked line, got %q", got)
	}
	// Only the history comparison fails: the other findings still show, with the failure as one more line.
	got = warning(p.Main, "no-such-base")
	if !strings.Contains(got, "branch main checked out, not no-such-base") || !strings.Contains(got, "commits not on origin/no-such-base could not be checked") {
		t.Errorf("want the branch finding and one could-not-be-checked line, got %q", got)
	}
}

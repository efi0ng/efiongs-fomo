package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Claim: what a push takes for GitHub's list is the default branch's, whatever this checkout holds or follows.
func TestUpstreamIsTheDefaultBranchWhateverIsCheckedOut(t *testing.T) {
	remote, here, other := t.TempDir(), t.TempDir(), t.TempDir()
	git := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false", "-c", "core.autocrlf=false"}, args...)...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	commit := func(dir, list string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "computers.toml"), []byte(list), 0o600); err != nil {
			t.Fatal(err)
		}
		git(dir, "add", "computers.toml")
		git(dir, "commit", "-q", "-m", list)
	}
	git(remote, "init", "-q", "--bare", "-b", "main")
	git(other, "clone", "-q", remote, ".")
	commit(other, "old\n")
	git(other, "push", "-q", "origin", "HEAD:main")
	git(here, "clone", "-q", remote, ".")
	git(here, "checkout", "-q", "-b", "mine")
	commit(here, "mine\n")
	git(here, "push", "-q", "-u", "origin", "mine")
	commit(other, "new\n")
	git(other, "push", "-q", "origin", "HEAD:main")

	up, err := upstream(here)(context.Background())
	if err != nil || up.Behind != 1 || !up.Listed || up.List != "new\n" {
		t.Errorf("%+v, %v", up, err)
	}
}

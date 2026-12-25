package main

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// git runs git in dir with a fixed identity and no global settings, failing the test on an error.
func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.test", "-c", "init.defaultBranch=trunk"}, args...)...)
	cmd.Env = append(cmd.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

// checkout is a clone of a new repository whose HEAD is head, and the address its origin names.
func checkout(t *testing.T, head string) (dir, origin string) {
	t.Helper()
	base := t.TempDir()
	origin = filepath.Join(base, "origin.git")
	work := filepath.Join(base, "seed")
	git(t, base, "init", "-q", work)
	git(t, work, "commit", "-q", "--allow-empty", "-m", "seed")
	git(t, work, "branch", "-m", head)
	git(t, base, "clone", "-q", "--bare", work, origin)
	dir = filepath.Join(base, "checkout")
	git(t, base, "clone", "-q", origin, dir)
	return dir, origin
}

// With no --target the branch is read through the checkout's own origin, whatever address the settings give the Droplet.
func TestTheDefaultBranchIsReadThroughTheCheckoutsOrigin(t *testing.T) {
	dir, origin := checkout(t, "master")
	branch, address, err := defaultBranch(context.Background(), dir)
	if err != nil || branch != "master" || address != origin {
		t.Errorf("got %q, %q, %v; want master, %s", branch, address, err, origin)
	}
}

// An origin that cannot be read, a checkout with no origin and an origin naming no branch are errors that name what failed, never a guess.
func TestAnUnreadableOriginIsAnErrorThatNamesIt(t *testing.T) {
	gone, _ := checkout(t, "main")
	missing := filepath.Join(t.TempDir(), "nowhere.git")
	git(t, gone, "remote", "set-url", "origin", missing)

	none := t.TempDir()
	git(t, none, "init", "-q")

	detached, origin := checkout(t, "main")
	sha := strings.TrimSpace(git(t, origin, "rev-parse", "HEAD"))
	git(t, origin, "update-ref", "--no-deref", "HEAD", sha)

	cases := map[string]struct{ dir, address, err string }{
		"unreadable": {gone, missing, "git ls-remote"},
		"no origin":  {none, "the checkout's origin", "git remote get-url origin"},
		"detached":   {detached, origin, "origin reports no default branch"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			branch, address, err := defaultBranch(context.Background(), c.dir)
			if err == nil || branch != "" || address != c.address || !strings.Contains(err.Error(), c.err) {
				t.Errorf("got %q, %q, %v; want an error with %q naming %s", branch, address, err, c.err, c.address)
			}
		})
	}
}

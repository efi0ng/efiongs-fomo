package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/landing"
)

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=T", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// `landing request-release` reads the line from the checkout's factory.toml, pushes the tag on the tip of the
// target, and ends 0 requested, 1 not requested, 2 usage.
func TestRequestReleaseExitsZeroWhenRequestedOneWhenNotAndTwoForAWrongLine(t *testing.T) {
	root := t.TempDir()
	origin, repo := filepath.Join(root, "origin.git"), filepath.Join(root, "repo")
	gitIn(t, root, "init", "-q", "--bare", "-b", "main", origin)
	gitIn(t, root, "clone", "-q", origin, repo)
	toml := `[plan]
worktrees = "../trees"
base = "main"

[daemon]
owner = "the-owner"
accept_label = "accept-flaky"
result_marker = "acme-landing"
soak_marker = "acme-soak"
review_marker = "acme-review"
head_result_marker = "acme-head-result"
session_bot = "acme-dev[bot]"

[[daemon.release]]
name = "shipped"
prefix = "v"
changes = "ship"
changelog = "SHIPPED.md"
touched_by = "app/"
when = "request"
`
	if err := os.WriteFile(filepath.Join(repo, "factory.toml"), []byte(toml), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "add", "-A")
	gitIn(t, repo, "commit", "-q", "-m", "x")
	gitIn(t, repo, "push", "-q", "origin", "HEAD:main")
	for _, c := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{"request-release", "shipped", "--repo", repo}, 0, "Shipped release requested for main at "},
		{[]string{"request-release", "shipped", "--repo", repo}, 1, "A shipped release is already requested"},
		{[]string{"request-release", "other", "--repo", repo}, landing.ExitUsage, `"other" is not a release line made on request`},
		{[]string{"request-release"}, landing.ExitUsage, "usage: landing request-release"},
	} {
		var out, errs bytes.Buffer
		if code := run(c.args, &out, &errs, noEnv); code != c.code || !strings.Contains(out.String()+errs.String(), c.want) {
			t.Errorf("%v: exit %d, out %q, errors %q", c.args, code, out.String(), errs.String())
		}
	}
	if got := gitIn(t, origin, "tag", "-l"); got != "release-request" {
		t.Errorf("tags %q", got)
	}
}

// Claim: the tag push signs in as the App with whichever launcher the checkout holds (fomo.exe on Windows), and with
// neither the machine's own sign-in is used.
func TestTheReleaseRequestSignsInWithEitherLauncherOrNone(t *testing.T) {
	repo := t.TempDir()
	if got := appHelper(repo); got != "" {
		t.Errorf("no launcher gave %q", got)
	}
	if err := os.MkdirAll(filepath.Join(repo, ".fomo-bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".fomo-bin", "fomo.exe"), nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := appHelper(repo); !strings.Contains(got, "fomo.exe") || !strings.Contains(got, "plan credential") {
		t.Errorf("fomo.exe alone gave %q", got)
	}
}

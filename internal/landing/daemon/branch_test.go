package daemon

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.test"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// localPusher pushes the way githubapp.Client.PushRefs does, to the local origin: a lease is a --force-with-lease.
type localPusher struct{ t *testing.T }

func (p localPusher) PushRefs(_ context.Context, checkout string, _ bool, refs ...githubapp.RefPush) (string, error) {
	args := []string{"push"}
	for _, r := range refs {
		if r.Lease != "" {
			args = append(args, "--force-with-lease="+r.Dst+":"+r.Lease)
		}
	}
	args = append(args, "origin")
	for _, r := range refs {
		args = append(args, r.Src+":"+r.Dst)
	}
	out, err := exec.Command("git", append([]string{"-C", checkout}, args...)...).CombinedOutput()
	return string(out), err
}

func TestALandedBranchIsDeletedOnlyAtTheLandedHead(t *testing.T) {
	root := t.TempDir()
	origin, work, dev := root+"/origin.git", root+"/work", root+"/dev"
	git(t, root, "init", "-q", "--bare", origin)
	git(t, root, "clone", "-q", origin, dev)
	git(t, dev, "commit", "-q", "--allow-empty", "-m", "one")
	git(t, dev, "push", "-q", "origin", "HEAD:refs/heads/wip/plan-1")
	landed := git(t, dev, "rev-parse", "HEAD")
	git(t, root, "clone", "-q", origin, work)

	g := newGitHub()
	pr := mergedAs(1, landed, sha('c'), t0)
	g.merged = []githubapp.Pull{pr}
	b := LandedBranch{GitHub: g, Pusher: localPusher{t}, Work: work, Sleep: func(context.Context, time.Duration) {}}
	remote := func() string { return git(t, root, "ls-remote", origin, "refs/heads/wip/plan-1") }

	// A push since it landed is not the landed commit's: the branch is left.
	git(t, dev, "commit", "-q", "--allow-empty", "-m", "two")
	git(t, dev, "push", "-q", "origin", "HEAD:refs/heads/wip/plan-1")
	pushed := git(t, dev, "rev-parse", "HEAD")
	if line := b.After(context.Background(), pr); !strings.HasPrefix(line, "PR #1 has landed but its branch wip/plan-1 could not be deleted: ") || !strings.HasPrefix(remote(), pushed) {
		t.Fatalf("line %q, remote %q", line, remote())
	}

	// At the landed head it goes.
	git(t, dev, "push", "-q", "-f", "origin", landed+":refs/heads/wip/plan-1")
	if line := b.After(context.Background(), pr); line != "" || remote() != "" {
		t.Fatalf("line %q, remote %q", line, remote())
	}
}

func TestABranchIsLeftWhileGitHubDoesNotShowItMerged(t *testing.T) {
	g := newGitHub()
	open := approved(1, sha('a'))
	g.open = []githubapp.Pull{open}
	naps := 0
	b := LandedBranch{GitHub: g, Pusher: localPusher{t}, Work: t.TempDir(), Sleep: func(context.Context, time.Duration) { naps++ }}
	line := b.After(context.Background(), open)
	if line != "PR #1 has landed but its branch wip/plan-1 could not be deleted: GitHub does not show it merged yet" || naps != 4 {
		t.Fatalf("line %q after %d pauses", line, naps)
	}
}

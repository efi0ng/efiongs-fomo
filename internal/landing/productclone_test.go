package landing

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/gitfixture"
)

// A job brings the product's clone to the target's commit it works on, never under a job that holds it elsewhere, never
// to a commit that is not on the target (a pull request's), and leaves what the set-up made in the clone. A job that
// holds it alone, as a full run does, has no other beside it, whichever came first.
func TestTheProductsCloneFollowsTheTargetButNeverUnderARunningJob(t *testing.T) {
	old := clonePoll
	clonePoll = 5 * time.Millisecond
	t.Cleanup(func() { clonePoll = old })
	p := gitfixture.New(t, map[string]string{"code": "one\n"}, map[string]string{"venv/made": "by the set-up\n"})
	clone := filepath.Join(p.Root, "product")
	gitfixture.Git(t, p.Root, "clone", "-q", p.Origin, clone)
	gitfixture.Write(t, clone, "venv/made", "kept\n")
	first := gitfixture.Git(t, p.Main, "rev-parse", "HEAD")
	gitfixture.Write(t, p.Main, "code", "two\n")
	gitfixture.Git(t, p.Main, "commit", "-q", "-am", "two")
	gitfixture.Git(t, p.Main, "push", "-q", "origin", "main")
	second := gitfixture.Git(t, p.Main, "rev-parse", "HEAD")
	gitfixture.Git(t, p.Main, "commit", "-q", "--allow-empty", "-m", "a pull request's")
	gitfixture.Git(t, p.Main, "push", "-q", "origin", "HEAD:refs/heads/feature")
	foreign := gitfixture.Git(t, p.Main, "rev-parse", "HEAD")
	gitfixture.Git(t, clone, "fetch", "-q", "origin")

	ctx := context.Background()
	at := func() string { data, _ := os.ReadFile(filepath.Join(clone, "code")); return string(data) }
	hold := func(commit string, wait time.Duration) (func(), error) {
		return HoldClone(ctx, ExecGit, clone, "main", commit, false, wait)
	}
	running, err := hold(first, 0)
	if err != nil {
		t.Fatal(err)
	}
	beside, err := hold(first, 0) // two jobs of one commit run together
	if err != nil {
		t.Fatal(err)
	}
	beside()
	if _, err := HoldClone(ctx, ExecGit, clone, "main", first, true, 0); !errors.Is(err, ErrCloneBusy) {
		t.Fatalf("alone beside a running job: %v", err)
	}
	if _, err := hold(second, 20*time.Millisecond); !errors.Is(err, ErrCloneBusy) || at() != "one\n" {
		t.Fatalf("under a running job: %v, the clone holds %q", err, at())
	}
	moved := make(chan error, 1)
	go func() {
		release, err := hold("", 10*time.Second) // "" is the target's tip
		if err == nil {
			release()
		}
		moved <- err
	}()
	time.Sleep(30 * time.Millisecond)
	running()
	if err := <-moved; err != nil || at() != "two\n" || gitfixture.Git(t, clone, "rev-parse", "HEAD") != second {
		t.Fatalf("after the job ended: %v, the clone holds %q", err, at())
	}
	alone, err := HoldClone(ctx, ExecGit, clone, "main", "", true, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := hold("", 20*time.Millisecond); !errors.Is(err, ErrCloneBusy) {
		t.Fatalf("beside a job that holds the clone alone: %v", err)
	}
	alone()
	if _, err := hold(foreign, 0); err == nil || !strings.Contains(err.Error(), "is not on origin's main") || at() != "two\n" {
		t.Errorf("a commit of a pull request: %v", err)
	}
	if data, _ := os.ReadFile(filepath.Join(clone, "venv", "made")); string(data) != "kept\n" {
		t.Errorf("the set-up's file holds %q", data)
	}
}

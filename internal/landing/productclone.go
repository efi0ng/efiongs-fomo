package landing

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// A product box's jobs run from one clone of the product, which a set-up moves and no one else did: each job brings it to
// the commit of the target it works on before running anything from it, and holds it there while it runs.

// ErrCloneBusy: another job holds the clone, at another commit or for itself alone, and did not end in the time given.
var ErrCloneBusy = errors.New("another job holds the product's clone")

const (
	cloneLock     = "factory-job.lock" // in the clone's .git: shared while a job runs from the clone, exclusive to move it
	cloneGitLimit = 5 * time.Minute
)

var clonePoll = time.Second

// HoldClone brings clone to commit, which must be on origin's target ("" is the target's tip), and holds it there until
// release is called. Several jobs may hold one commit, unless one holds the clone alone: that one is held with no other,
// and no other with it. A clone another job holds is waited for up to wait, then ErrCloneBusy. Untracked files, which
// the product's set-up made, are left.
func HoldClone(ctx context.Context, git Git, clone, target, commit string, alone bool, wait time.Duration) (release func(), err error) {
	run := func(args ...string) (int, string) {
		ctx, cancel := context.WithTimeout(ctx, cloneGitLimit)
		defer cancel()
		return git(ctx, clone, args...)
	}
	if fresh, text := RefreshTarget(ctx, git, clone, target); !fresh {
		return nil, fmt.Errorf("the product's clone could not fetch %s: %s", target, strings.Join(strings.Fields(text), " "))
	}
	ref := "refs/remotes/origin/" + target
	if commit == "" {
		code, tip := run("rev-parse", "--verify", "-q", ref)
		if code != 0 {
			return nil, fmt.Errorf("the product's clone has no origin/%s", target)
		}
		commit = tip
	} else if code, _ := run("merge-base", "--is-ancestor", commit, ref); code != 0 {
		return nil, fmt.Errorf("the commit %s is not on origin's %s, so the product's clone is not moved to it", commit, target)
	}

	lock, err := os.OpenFile(filepath.Join(clone, ".git", cloneLock), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("the product's clone cannot be held: %w", err)
	}
	defer func() {
		if err != nil {
			lock.Close()
		}
	}()
	there := func() bool {
		code, head := run("rev-parse", "HEAD")
		return code == 0 && head == commit
	}
	for deadline := time.Now().Add(wait); ; {
		if there() {
			if lockClone(lock, alone) {
				if there() { // still: it may have moved between the look and the lock
					return func() { lock.Close() }, nil
				}
				unlockClone(lock)
			}
		} else if lockClone(lock, true) {
			code, text := run("checkout", "-q", "-f", "--detach", commit)
			unlockClone(lock)
			if code != 0 {
				return nil, fmt.Errorf("the product's clone could not be brought to %s: %s", commit, strings.Join(strings.Fields(text), " "))
			}
			continue
		}
		if time.Now().After(deadline) {
			return nil, ErrCloneBusy
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(clonePoll):
		}
	}
}

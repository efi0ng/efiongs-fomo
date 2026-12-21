package daemon

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
)

// A landed plan's branch is deleted by the daemon: the session that made it may be on a machine that is gone. Only once
// GitHub shows the pull request merged (a branch deleted before that closes it unmerged), and only at the commit that
// landed (one pushed to since is left). A branch left behind is only said.

const (
	branchTries = 5
	branchPause = 4 * time.Second // GitHub marks a pull request merged a few seconds after the push
)

// Pusher pushes refs of a checkout's origin as the App: a *githubapp.Client.
type Pusher interface {
	PushRefs(ctx context.Context, checkout string, atomic bool, refs ...githubapp.RefPush) (string, error)
}

// LandedBranch deletes the branches of landed pull requests, from the daemon's clone Work.
type LandedBranch struct {
	GitHub GitHub
	Pusher Pusher
	Work   string
	Sleep  func(context.Context, time.Duration) // time.Sleep unless a test sets it
}

// After deletes the landed pull request's branch: empty, or the line that says why it is left.
func (b LandedBranch) After(ctx context.Context, pr githubapp.Pull) string {
	b.GitHub = limited{b.GitHub, CallLimit}
	reason := "GitHub does not show it merged yet"
	var err error
	for attempt := 0; attempt < branchTries; attempt++ {
		merged := pr.Merged()
		if !merged {
			var current githubapp.Pull
			if current, err = b.GitHub.Pull(ctx, pr.Number); err != nil {
				break
			}
			merged = current.Merged()
		}
		if merged {
			if err = b.delete(ctx, pr.Head.Ref, pr.Head.SHA); err == nil {
				return ""
			}
			break
		}
		if attempt < branchTries-1 {
			b.Sleep(ctx, branchPause)
		}
	}
	if err != nil {
		reason = err.Error()
	}
	return fmt.Sprintf("PR #%d has landed but its branch %s could not be deleted: %s", pr.Number, pr.Head.Ref, reason)
}

// Delete removes the branch of a pull request that was closed unmerged, only while it is at head.
func (b LandedBranch) Delete(ctx context.Context, branch, head string) error {
	return b.delete(ctx, branch, head)
}

// delete removes the branch only while it is at head: a push made since the landing is left.
func (b LandedBranch) delete(ctx context.Context, branch, head string) error {
	if _, err := os.Stat(filepath.Join(b.Work, ".git")); err != nil {
		return fmt.Errorf("the daemon's clone %s is not made yet; the box's provisioning makes it (a landing does when it was not)", b.Work)
	}
	ref := "refs/heads/" + branch
	ctx, cancel := context.WithTimeout(ctx, CallLimit)
	defer cancel()
	out, err := b.Pusher.PushRefs(ctx, b.Work, false, githubapp.RefPush{Dst: ref, Lease: head})
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return errors.New("git push did not finish in time")
	}
	if err != nil {
		text := []rune(out)
		if len(text) == 0 {
			text = []rune(err.Error())
		}
		return errors.New(string(text[max(0, len(text)-300):]))
	}
	return nil
}

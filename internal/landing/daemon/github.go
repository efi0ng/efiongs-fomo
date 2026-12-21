package daemon

import (
	"context"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
)

// CallLimit is the longest any call to GitHub, git or the job service may take in a pass: a call that hits it fails its
// step for that pass, as any failure does, and the next pass tries again. Only a landing's own test and an update are
// longer, and neither is a call of the loop.
const CallLimit = 30 * time.Second

// GitHub is what the loop asks of GitHub for one repository: a *githubapp.Client with the daemon's token.
type GitHub interface {
	OpenPRs(ctx context.Context) ([]githubapp.Pull, error)
	RecentMerges(ctx context.Context, target string) ([]githubapp.Pull, error)
	BranchSHA(ctx context.Context, branch string) (string, error)
	Behind(ctx context.Context, head, base string) (bool, error)
	ApprovalPreserved(ctx context.Context, nodeID string) (bool, error)
	Pull(ctx context.Context, number int) (githubapp.Pull, error)
	PullReviews(ctx context.Context, number int) ([]githubapp.Review, error)
	ListComments(ctx context.Context, number int) ([]githubapp.Comment, error)
	PostComment(ctx context.Context, number int, body string) error
	PostCommentAt(ctx context.Context, number int, body string) (string, error)
	Statuses(ctx context.Context, sha string) ([]githubapp.Status, error)
	PostStatus(ctx context.Context, sha, statusContext, state, description, url string) error
}

// Updater merges the target into a pull request's branch, with a token that may write contents.
type Updater interface {
	UpdateBranch(ctx context.Context, number int, sha string) error
}

var _ GitHub = (*githubapp.Client)(nil)

// limited gives every call of the wrapped GitHub the limit.
type limited struct {
	GitHub
	limit time.Duration
}

func within[T any](ctx context.Context, limit time.Duration, call func(context.Context) (T, error)) (T, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	return call(ctx)
}

func (l limited) OpenPRs(ctx context.Context) ([]githubapp.Pull, error) {
	return within(ctx, l.limit, l.GitHub.OpenPRs)
}

func (l limited) RecentMerges(ctx context.Context, target string) ([]githubapp.Pull, error) {
	return within(ctx, l.limit, func(ctx context.Context) ([]githubapp.Pull, error) { return l.GitHub.RecentMerges(ctx, target) })
}

func (l limited) BranchSHA(ctx context.Context, branch string) (string, error) {
	return within(ctx, l.limit, func(ctx context.Context) (string, error) { return l.GitHub.BranchSHA(ctx, branch) })
}

func (l limited) Behind(ctx context.Context, head, base string) (bool, error) {
	return within(ctx, l.limit, func(ctx context.Context) (bool, error) { return l.GitHub.Behind(ctx, head, base) })
}

func (l limited) ApprovalPreserved(ctx context.Context, nodeID string) (bool, error) {
	return within(ctx, l.limit, func(ctx context.Context) (bool, error) { return l.GitHub.ApprovalPreserved(ctx, nodeID) })
}

func (l limited) Pull(ctx context.Context, number int) (githubapp.Pull, error) {
	return within(ctx, l.limit, func(ctx context.Context) (githubapp.Pull, error) { return l.GitHub.Pull(ctx, number) })
}

func (l limited) PullReviews(ctx context.Context, number int) ([]githubapp.Review, error) {
	return within(ctx, l.limit, func(ctx context.Context) ([]githubapp.Review, error) { return l.GitHub.PullReviews(ctx, number) })
}

func (l limited) ListComments(ctx context.Context, number int) ([]githubapp.Comment, error) {
	return within(ctx, l.limit, func(ctx context.Context) ([]githubapp.Comment, error) { return l.GitHub.ListComments(ctx, number) })
}

func (l limited) PostComment(ctx context.Context, number int, body string) error {
	_, err := within(ctx, l.limit, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, l.GitHub.PostComment(ctx, number, body)
	})
	return err
}

func (l limited) PostCommentAt(ctx context.Context, number int, body string) (string, error) {
	return within(ctx, l.limit, func(ctx context.Context) (string, error) { return l.GitHub.PostCommentAt(ctx, number, body) })
}

func (l limited) Statuses(ctx context.Context, sha string) ([]githubapp.Status, error) {
	return within(ctx, l.limit, func(ctx context.Context) ([]githubapp.Status, error) { return l.GitHub.Statuses(ctx, sha) })
}

func (l limited) PostStatus(ctx context.Context, sha, statusContext, state, description, url string) error {
	_, err := within(ctx, l.limit, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, l.GitHub.PostStatus(ctx, sha, statusContext, state, description, url)
	})
	return err
}

type limitedUpdater struct {
	Updater
	limit time.Duration
}

func (l limitedUpdater) UpdateBranch(ctx context.Context, number int, sha string) error {
	_, err := within(ctx, l.limit, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, l.Updater.UpdateBranch(ctx, number, sha)
	})
	return err
}

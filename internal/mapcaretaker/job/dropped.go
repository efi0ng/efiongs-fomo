package job

import (
	"context"
	"fmt"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/mapcaretaker"
)

// DroppedPull is a pull request as a rerun reads it from GitHub: who opened it, its branch and description, the caretaker App's own
// login, and the SHA of its first commit (the caretaker's own, before any update merge), "" when that could not be told.
type DroppedPull struct {
	Author, App, Branch, Body, First string
}

// PullReader reads pull request number of repo ("owner/name") as the App whose id and key file are given.
type PullReader func(ctx context.Context, repo, clientID, keyFile string, number int) (DroppedPull, error)

// pullRead is the token's grants: the pull request and its commits, read only.
var pullRead = githubapp.Permissions{"pull_requests": "read", "contents": "read", "metadata": "read"}

// ReadPull is PullReader through GitHub's API, with a token that only reads.
func ReadPull(ctx context.Context, repo, clientID, keyFile string, number int) (DroppedPull, error) {
	c := &githubapp.Client{ClientID: clientID, KeyFile: keyFile, Repo: repo, Permissions: pullRead}
	var out DroppedPull
	pull, err := c.Pull(ctx, number)
	if err != nil {
		return out, err
	}
	out.Author, out.Branch, out.Body = pull.User.Login, pull.Head.Ref, pull.Body
	if out.App, err = c.BotLogin(ctx); err != nil {
		return out, err
	}
	commits, err := c.PullCommits(ctx, number)
	if err != nil {
		return out, err
	}
	out.First = firstCommit(commits)
	return out, nil
}

// firstCommit is the one commit of the pull request that is not a merge and whose parent the pull request does not hold; "" when there is
// not exactly one.
func firstCommit(commits []githubapp.Commit) string {
	in := map[string]bool{}
	for _, c := range commits {
		in[c.SHA] = true
	}
	first := ""
	for _, c := range commits {
		if len(c.Parents) == 1 && !in[c.Parents[0]] {
			if first != "" {
				return ""
			}
			first = c.SHA
		}
	}
	return first
}

// dropped reads the dropped pull request for the first pass. Any reason it cannot be used is said in the job's output, and the pass
// then runs from scratch: a rerun never fails for its priming.
func (r *runner) dropped(ctx context.Context, clone string, settings mapcaretaker.Settings, k keys) *mapcaretaker.Dropped {
	n := r.o.Dropped
	if n == 0 {
		return nil
	}
	from, why := r.readDropped(ctx, clone, settings, k)
	if why != "" {
		r.d.Say(r.clean(fmt.Sprintf("map caretaker job: pull request #%d gives no starting point, the pass runs from scratch: %s", n, why)))
		return nil
	}
	r.d.Say(fmt.Sprintf("map caretaker job: the pass starts from pull request #%d", n))
	return from
}

func (r *runner) readDropped(ctx context.Context, clone string, s mapcaretaker.Settings, k keys) (*mapcaretaker.Dropped, string) {
	repo, err := githubapp.RepoFromRemote(r.o.Repo)
	if err != nil {
		return nil, err.Error()
	}
	pull, err := r.d.Pull(ctx, repo, k.clientID, k.keyFile, r.o.Dropped)
	if err != nil {
		return nil, "it could not be read: " + err.Error()
	}
	if why := mapcaretaker.OwnPull(s, r.o.Card, pull.Author, pull.App, pull.Branch, pull.Body); why != "" {
		return nil, why
	}
	if pull.First == "" {
		return nil, "its first commit could not be told from its commits"
	}
	diff, err := r.firstCommitDiff(ctx, clone, s, pull.First)
	if err != nil {
		return nil, "its first commit could not be fetched: " + err.Error()
	}
	return &mapcaretaker.Dropped{PR: r.o.Dropped, Diff: diff, Findings: pull.Body}, ""
}

// firstCommitDiff fetches the pull request's kept head (GitHub keeps refs/pull/<n>/head after the branch is deleted), then the first commit
// itself and the head deeper while the first commit's parent is missing (bounded), and gives the diff of the card, of the cards a split
// added and of the index. The fetch only adds objects: the clone stays checked out at the new master, which is the only tree anything reads.
func (r *runner) firstCommitDiff(ctx context.Context, clone string, s mapcaretaker.Settings, first string) (string, error) {
	git := func(args ...string) (string, error) { return r.d.Git(ctx, clone, r.gitEnv(), args...) }
	head := fmt.Sprintf("refs/pull/%d/head", r.o.Dropped)
	// The diff needs the first commit and its parent. A head that is an update merge can hold the first commit without its parent at
	// depth 2, so each step is tried only while the parent is missing: the first commit itself, then the head deeper, then no more.
	for _, step := range [][]string{{"2", head}, {"2", first}, {"100", head}} {
		if _, err := git("fetch", "-q", "--depth", step[0], "origin", step[1]); err != nil {
			return "", err
		}
		if _, err := git("rev-parse", "--verify", "-q", first+"^"); err == nil {
			break
		}
	}
	card, index, dir := s.CardPath(r.o.Card), s.IndexPath(), s.CardDir+"/"
	listed, err := git("diff", "--name-status", "--no-renames", first+"^", first, "--", dir, index)
	if err != nil {
		return "", err
	}
	paths := []string{card, index}
	for _, line := range strings.Split(listed, "\n") {
		if f := strings.Fields(line); len(f) == 2 && f[0] == "A" && f[1] != card && f[1] != index {
			paths = append(paths, f[1])
		}
	}
	return git(append([]string{"diff", "-U0", first + "^", first, "--"}, paths...)...)
}

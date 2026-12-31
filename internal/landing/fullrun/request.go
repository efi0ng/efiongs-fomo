// Package fullrun is a run of the whole suite on one commit of the target, asked for with a tag on GitHub and run on the
// project's product box, so that a release line that needs a full pass can have one. It makes no release and commits
// nothing.
package fullrun

import (
	"context"
	"fmt"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/release"
)

// RequestTag is the lightweight tag on GitHub that asks for the run: it points at the commit to test.
const RequestTag = "full-run-request"

// Request pushes the request tag on a commit of GitHub's target ("" is its tip), fetched first; helper is
// release.PushTag's. It returns whether the request was made and the words to say.
func Request(ctx context.Context, git landing.Git, repo, target, commit, helper string) (bool, string) {
	code, url := git(ctx, repo, "remote", "get-url", "origin")
	if code != 0 {
		return false, fmt.Sprintf("%s has no origin to ask through: %s", repo, url)
	}
	code, listing := git(ctx, repo, "ls-remote", url, "refs/tags/"+RequestTag)
	if code != 0 {
		return false, "GitHub could not be read: " + listing
	}
	if strings.TrimSpace(listing) != "" {
		return false, fmt.Sprintf("A full run is already requested, and they are run one at a time: ask again once the tag %s is gone.", RequestTag)
	}
	if code, text := git(ctx, repo, "fetch", "-q", url, "refs/heads/"+target); code != 0 {
		return false, fmt.Sprintf("GitHub's %s could not be fetched: %s", target, text)
	}
	code, tip := git(ctx, repo, "rev-parse", "--verify", "-q", "FETCH_HEAD^{commit}")
	if code != 0 {
		return false, fmt.Sprintf("GitHub's %s could not be read.", target)
	}
	sha := tip
	if commit != "" {
		if code, sha = git(ctx, repo, "rev-parse", "--verify", "-q", commit+"^{commit}"); code != 0 {
			return false, fmt.Sprintf("%s has no commit %s.", repo, commit)
		}
	}
	switch on, err := landing.IsAncestor(ctx, git, repo, sha, tip); {
	case err != nil:
		return false, fmt.Sprintf("No full run was asked for: %v.", err)
	case !on:
		return false, fmt.Sprintf("The commit %s is not on %s, so no full run was asked for.", sha, target)
	}
	if problem := release.PushTag(ctx, git, repo, url, sha, RequestTag, helper); problem != "" {
		return false, problem
	}
	return true, fmt.Sprintf("Full run requested for %s. The runner takes it at its next free moment.", sha)
}

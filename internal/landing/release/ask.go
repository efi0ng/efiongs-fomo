package release

import (
	"context"
	"fmt"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
)

// Already is what a second request is told.
const Already = "A %s release is already requested; the runner takes it at its next free moment."

// Request pushes the request tag on GitHub's target, fetched first: git pushes only a commit the checkout has, and a
// checkout is normally behind the target. The tag goes to origin's fetch url over https with helper as the credential
// helper (empty: the checkout's own); the reads keep the checkout's own ssh command. It returns whether the request was
// made and the words to say.
func Request(ctx context.Context, git landing.Git, repo, target string, line Line, helper string) (bool, string) {
	code, url := git(ctx, repo, "remote", "get-url", "origin")
	if code != 0 {
		return false, fmt.Sprintf("%s has no origin to ask through: %s", repo, url)
	}
	master, tagRef := "refs/heads/"+target, "refs/tags/"+RequestTag
	code, listing := git(ctx, repo, "ls-remote", url, master, tagRef)
	if code != 0 {
		return false, "GitHub could not be read: " + listing
	}
	found := refs(listing)
	if _, ok := found[tagRef]; ok {
		return false, fmt.Sprintf(Already, line.Name)
	}
	sha, ok := found[master]
	if !ok {
		return false, fmt.Sprintf("GitHub has no %s.", target)
	}
	if code, text := git(ctx, repo, "fetch", "-q", url, master); code != 0 {
		return false, fmt.Sprintf("GitHub's %s could not be fetched: %s", target, text)
	}
	if problem := PushTag(ctx, git, repo, url, sha, RequestTag, helper); problem != "" {
		return false, problem
	}
	name := strings.ToUpper(line.Name[:1]) + line.Name[1:]
	return true, fmt.Sprintf("%s release requested for %s at %s. The runner takes it at its next free moment.", name, target, sha[:7])
}

// PushTag puts a lightweight tag on sha at origin's url over https, with helper as the credential helper (empty: the
// checkout's own). It returns why it could not, or "".
func PushTag(ctx context.Context, git landing.Git, repo, url, sha, tag, helper string) string {
	args := []string{}
	if helper != "" {
		args = append(args, "-c", githubapp.CredentialKey+"=", "-c", githubapp.CredentialKey+"="+helper)
	}
	args = append(args, "push", "-q", githubapp.HTTPSURL(url), sha+":refs/tags/"+tag)
	if code, text := git(ctx, repo, args...); code != 0 {
		return "The request could not be sent to GitHub: " + text
	}
	return ""
}

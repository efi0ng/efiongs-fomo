package githubapp

import (
	"context"
	"encoding/base64"
	"os"
	"regexp"
	"strings"

	"github.com/efi0ng/efiongs-fomo/command"
)

// Push runs "git push origin <branch>" from checkout as the App. The token travels in the child's environment as
// git config (never on the command line, where ps shows it) and is redacted from git's output. It returns git's
// output; a failed push is an error naming that output.
func (c *Client) Push(ctx context.Context, checkout, branch string) (string, error) {
	return c.gitPush(ctx, checkout, []string{"origin", branch})
}

// RefPush is one ref of PushRefs: Src (a commit or local ref) goes to the remote ref Dst; an empty Src deletes Dst.
type RefPush struct {
	Src, Dst string
	// Lease, when set, is the commit the remote Dst must still be at: a push finds it moved and refuses. A delete
	// of a branch the daemon landed leases the landed head, so a push made since is left.
	Lease string
}

func (r RefPush) spec() string { return r.Src + ":" + r.Dst }

// PushRefs pushes the refs of checkout's origin as the App, to the https form of its url (the clone may fetch over
// ssh). With atomic, all of them are updated or none is.
func (c *Client) PushRefs(ctx context.Context, checkout string, atomic bool, refs ...RefPush) (string, error) {
	out, err := command.Context(ctx, "git", "-C", checkout, "remote", "get-url", "origin").Output()
	if err != nil {
		return "", &APIError{Message: "origin has no url in " + checkout}
	}
	args := []string{}
	if atomic {
		args = append(args, "--atomic")
	}
	for _, r := range refs {
		if r.Lease != "" {
			args = append(args, "--force-with-lease="+r.Dst+":"+r.Lease)
		}
	}
	args = append(args, HTTPSURL(strings.TrimSpace(string(out))))
	for _, r := range refs {
		args = append(args, r.spec())
	}
	return c.gitPush(ctx, checkout, args)
}

func (c *Client) gitPush(ctx context.Context, checkout string, args []string) (string, error) {
	token, err := c.Token(ctx)
	if err != nil {
		return "", err
	}
	auth := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + token))
	cmd := command.Context(ctx, "git", append([]string{"-C", checkout, "push"}, args...)...)
	cmd.Env = append(os.Environ(),
		"GIT_CONFIG_COUNT=2",
		"GIT_CONFIG_KEY_0=http.https://github.com/.extraheader", "GIT_CONFIG_VALUE_0=AUTHORIZATION: basic "+auth,
		"GIT_CONFIG_KEY_1=credential.helper", "GIT_CONFIG_VALUE_1=")
	out, err := cmd.CombinedOutput()
	text := strings.TrimSpace(strings.NewReplacer(token, "***", auth, "***").Replace(string(out)))
	if err != nil {
		return text, &APIError{Message: "git push: " + text}
	}
	return text, nil
}

var sshForm = regexp.MustCompile(`^(?:ssh://)?git@github\.com[:/](.+)$`)

// HTTPSURL is url as https: GitHub's ssh forms (git@github.com:o/r.git, ssh://git@github.com/o/r.git) become
// https://github.com/o/r.git; any other url is kept.
func HTTPSURL(url string) string {
	if m := sshForm.FindStringSubmatch(url); m != nil {
		return "https://github.com/" + m[1]
	}
	return url
}

// OriginRepo is "owner/name" of checkout's origin remote.
func OriginRepo(ctx context.Context, checkout string) (string, error) {
	out, err := command.Context(ctx, "git", "-C", checkout, "config", "--get", "remote.origin.url").Output()
	if err != nil {
		return "", &APIError{Message: "origin has no url in " + checkout}
	}
	return RepoFromRemote(string(out))
}

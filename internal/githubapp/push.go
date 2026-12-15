package githubapp

import (
	"context"
	"encoding/base64"
	"os"
	"os/exec"
	"strings"
)

// Push runs "git push origin <branch>" from checkout as the App. The token travels in the child's environment as
// git config (never on the command line, where ps shows it) and is redacted from git's output. It returns git's
// output; a failed push is an error naming that output.
func (c *Client) Push(ctx context.Context, checkout, branch string) (string, error) {
	token, err := c.Token(ctx)
	if err != nil {
		return "", err
	}
	auth := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + token))
	cmd := exec.CommandContext(ctx, "git", "-C", checkout, "push", "origin", branch)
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

// OriginRepo is "owner/name" of checkout's origin remote.
func OriginRepo(ctx context.Context, checkout string) (string, error) {
	out, err := exec.CommandContext(ctx, "git", "-C", checkout, "config", "--get", "remote.origin.url").Output()
	if err != nil {
		return "", &APIError{Message: "origin has no url in " + checkout}
	}
	return RepoFromRemote(string(out))
}

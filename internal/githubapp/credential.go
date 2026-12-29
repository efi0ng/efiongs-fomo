package githubapp

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

func askedKeys(request string) map[string]string {
	asked := map[string]string{}
	for _, line := range strings.Split(strings.ReplaceAll(request, "\r\n", "\n"), "\n") {
		if k, v, ok := strings.Cut(line, "="); ok {
			asked[k] = v
		}
	}
	return asked
}

// A dot component ("..") passes the pattern but names no repository; refused too (stricter than the Python helper).
var repoPath = regexp.MustCompile(`^[\w.-]+/[\w.-]+$`)

// ValidRepo is whether repo names a repository as "owner/name".
func ValidRepo(repo string) bool {
	return repoPath.MatchString(repo) && !strings.Contains(repo, "../") && !strings.HasPrefix(repo, "./") && !strings.HasSuffix(repo, "/.") && !strings.HasSuffix(repo, "/..")
}

// CredentialTarget is the repository and permissions a "credential get" is answered for; ok is false for no answer.
// named is the --repo option (it wins, contents write only); else the path git sends under credential.useHttpPath
// ("owner/name", a final ".git" dropped), a malformed one getting no answer; with no path key, own, the checkout's
// repository. A push to own may change workflows; any other repository gets contents write alone.
func CredentialTarget(request, named, own string) (repo string, perms Permissions, ok bool) {
	path, hasPath := askedKeys(request)["path"]
	repo = named
	if repo == "" && hasPath {
		repo = strings.TrimSuffix(path, ".git")
		if !ValidRepo(repo) {
			return "", nil, false
		}
	}
	if repo == "" {
		return own, PushOwn, true
	}
	if strings.EqualFold(repo, own) && named == "" {
		return repo, PushOwn, true
	}
	return repo, PushNamed, true
}

// CredentialAnswer is git's credential protocol "get": the App's token as the password for https github.com, else
// nothing (git asks the next helper). The token is minted only for that host.
func CredentialAnswer(ctx context.Context, c *Client, request string) (string, error) {
	asked := askedKeys(request)
	if asked["protocol"] != "https" || asked["host"] != "github.com" {
		return "", nil
	}
	token, err := c.Token(ctx)
	if err != nil {
		return "", err
	}
	return "username=x-access-token\npassword=" + token + "\n", nil
}

// HelperCommand is the value of credential.https://github.com.helper: git runs it through sh, and the binary
// finds the App in settingsCheckout.
func HelperCommand(binary, settingsCheckout string) string {
	return fmt.Sprintf(`!"%s" plan credential --settings-from "%s"`, filepath.ToSlash(binary), filepath.ToSlash(settingsCheckout))
}

// CredentialKey is the git config key the helper is set under.
const CredentialKey = "credential.https://github.com.helper"

// ForGitHub is whether a credential request is for https github.com, the only host the App answers; a caller checks
// it before it loads settings, so another host costs no refusal.
func ForGitHub(request string) bool {
	asked := askedKeys(request)
	return asked["protocol"] == "https" && asked["host"] == "github.com"
}

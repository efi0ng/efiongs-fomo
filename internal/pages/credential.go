package pages

import (
	"context"
	"errors"
	"io"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
)

// Credential is the built-in helper's answer to git's operation op: a token for repo from the App that the settings
// checkout names, for "get" of https github.com; nothing for "store", "erase" and any other host. The token is for
// that repository alone.
func Credential(ctx context.Context, op, repo, settingsFrom string, request io.Reader, env Env) (string, error) {
	if op != "get" {
		return "", nil
	}
	text, err := io.ReadAll(request)
	if err != nil {
		return "", err
	}
	if !githubapp.ForGitHub(string(text)) {
		return "", nil
	}
	src := env.source(settingsFrom)
	app, err := githubapp.LoadSettings(settingsFrom, src.Environ, src.Home)
	if err != nil {
		return "", err
	}
	c := &githubapp.Client{ClientID: app.ClientID, KeyFile: app.KeyFile, Repo: repo, Permissions: githubapp.PushNamed}
	reply, err := githubapp.CredentialAnswer(ctx, c, string(text))
	if err != nil {
		// The App's error labels carry the repository's API path; the address stays out of every output.
		return "", errors.New(strings.ReplaceAll(err.Error(), repo, "<repository>"))
	}
	return reply, nil
}

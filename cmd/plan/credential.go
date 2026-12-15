package main

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
)

// runCredential is git's credential helper: it answers "get" for https github.com with the App's token and says
// nothing to "store" and "erase". The App is found in the settings checkout (--settings-from, else the checkout the
// helper runs in); the token is asked for that request's repository only.
func runCredential(args []string, e env) int {
	flags := flag.NewFlagSet("credential", flag.ContinueOnError)
	flags.SetOutput(e.stderr)
	from := flags.String("settings-from", "", "the checkout that holds the App's settings")
	named := flags.String("repo", "", "the repository the token is for (owner/name)")
	if err := flags.Parse(args); err != nil {
		return exitUsage
	}
	if op := flags.Arg(0); op != "get" {
		return exitDone // store and erase: nothing to keep
	}
	request, err := io.ReadAll(e.stdin)
	if err != nil {
		fmt.Fprintln(e.stderr, "plan credential:", err)
		return exitFailed
	}
	reply, err := answer(context.Background(), e, string(request), *from, *named)
	if err != nil {
		fmt.Fprintln(e.stderr, "plan credential:", err)
		return exitFailed
	}
	fmt.Fprint(e.stdout, reply)
	return exitDone
}

// target is the repository and permissions the request is answered for. The repository that may change workflows is the
// origin of git's current folder (the worktree being pushed from), not the settings checkout's: the settings checkout
// only holds the App.
func target(ctx context.Context, e env, request, named string) (string, githubapp.Permissions, bool) {
	own, _ := githubapp.OriginRepo(ctx, e.cwd)
	repo, perms, ok := githubapp.CredentialTarget(request, named, own)
	return repo, perms, ok && repo != ""
}

func answer(ctx context.Context, e env, request, from, named string) (string, error) {
	if !githubapp.ForGitHub(request) {
		return "", nil
	}
	if from == "" {
		from = e.cwd
	}
	repo, perms, ok := target(ctx, e, request, named)
	if !ok {
		return "", nil
	}
	settings, err := githubapp.LoadSettings(from, e.environ, e.home)
	if err != nil {
		return "", err
	}
	c := &githubapp.Client{ClientID: settings.ClientID, KeyFile: settings.KeyFile, Repo: repo, Permissions: perms}
	return githubapp.CredentialAnswer(ctx, c, request)
}

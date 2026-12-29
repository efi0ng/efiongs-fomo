package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/machinedir"
)

// asApp is one `as-app` command line.
type asApp struct {
	repo, from string
	perms      githubapp.Permissions
	program    string
	args       []string
}

var allowed = regexp.MustCompile(`^([a-z_]+)=(read|write|admin)$`)

var levels = map[string]int{"read": 1, "write": 2, "admin": 3}

// parseAsApp reads the flags before "--" and the program after it. --allow only ever adds: a level below the one
// already granted leaves the higher.
func parseAsApp(args []string, cwd string) (asApp, error) {
	a := asApp{perms: maps.Clone(githubapp.ReadWrite)}
	i := slices.Index(args, "--")
	if i < 0 || i == len(args)-1 {
		return a, errors.New("name the program after --")
	}
	a.program, a.args = args[i+1], args[i+2:]
	flags := flag.NewFlagSet("as-app", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&a.repo, "repo", "", "the repository the token is for (owner/name)")
	flags.StringVar(&a.from, "settings-from", cwd, "the checkout that holds the App's settings")
	flags.Func("allow", "a permission beside the default ones (name=read, write or admin)", func(v string) error {
		m := allowed.FindStringSubmatch(v)
		if m == nil {
			return errors.New("want NAME=read, NAME=write or NAME=admin")
		}
		if levels[m[2]] > levels[a.perms[m[1]]] {
			a.perms[m[1]] = m[2]
		}
		return nil
	})
	if err := flags.Parse(args[:i]); err != nil {
		return a, err
	}
	if flags.NArg() > 0 {
		return a, fmt.Errorf("%q is before --", flags.Arg(0))
	}
	if !githubapp.ValidRepo(a.repo) {
		return a, errors.New("--repo OWNER/NAME is required")
	}
	return a, nil
}

// runAsApp runs a program as the identity's App, with a token for one repository in its environment. The exit code is
// the program's.
func runAsApp(args []string, e env) int {
	a, err := parseAsApp(args, e.cwd)
	if err != nil {
		fmt.Fprintf(e.stderr, "plan as-app: %v\n%s\n", err, usage)
		return exitUsage
	}
	code, err := startAsApp(context.Background(), e, a)
	if err != nil {
		fmt.Fprintln(e.stderr, "plan as-app:", err)
		return exitFailed
	}
	return code
}

// startAsApp finds the program first, so a mistyped one asks GitHub for nothing. No error it gives holds the token,
// the key file's path or the client id, whatever GitHub or the system put in theirs.
func startAsApp(ctx context.Context, e env, a asApp) (int, error) {
	program, err := e.lookPath(a.program)
	if err != nil {
		return 0, fmt.Errorf("cannot start %s: %w", a.program, err)
	}
	settings, err := githubapp.LoadSettings(a.from, e.environ, e.home)
	if err != nil {
		return 0, err
	}
	c := &githubapp.Client{ClientID: settings.ClientID, KeyFile: settings.KeyFile, Repo: a.repo, Permissions: a.perms, BaseURL: e.api}
	var token string
	hide := func(err error) error {
		text := err.Error()
		for _, v := range []struct{ value, shown string }{
			{token, "***"}, {settings.KeyFile, "(GITHUB_AGENT_APP_KEY_FILE)"}, {settings.ClientID, "(GITHUB_AGENT_CLIENT_ID)"},
		} {
			if v.value != "" {
				text = strings.ReplaceAll(text, v.value, v.shown)
			}
		}
		return errors.New(text)
	}
	if token, err = c.Token(ctx); err != nil {
		return 0, hide(err)
	}
	login, err := c.BotLogin(ctx)
	if err != nil {
		return 0, hide(err)
	}
	fmt.Fprintf(e.stderr, "plan as-app: running as %s on %s\n", login, a.repo)
	code, err := e.start(program, a.args, appEnviron(e.goos, e.environ, token, a.repo))
	if err != nil {
		return 0, hide(fmt.Errorf("cannot start %s: %w", program, err))
	}
	return code, nil
}

// appEnviron is the caller's environment with the App's token and repository in place of any it held, in every
// spelling the system takes as the same name, and without the path of the App's key.
func appEnviron(goos string, environ []string, token, repo string) []string {
	set := []string{"GH_TOKEN=" + token, "GITHUB_TOKEN=" + token, "GH_REPO=" + repo}
	drop := map[string]bool{}
	for _, name := range []string{"GH_TOKEN", "GITHUB_TOKEN", "GH_REPO", "GITHUB_AGENT_APP_KEY_FILE"} {
		drop[machinedir.Fold(goos, name)] = true
	}
	out := slices.DeleteFunc(slices.Clone(environ), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return drop[machinedir.Fold(goos, name)]
	})
	return append(out, set...)
}

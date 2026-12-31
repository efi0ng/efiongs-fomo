package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/landing/queue"
	"github.com/efi0ng/efiongs-fomo/internal/landing/release"
	"github.com/efi0ng/efiongs-fomo/internal/planconf"
)

const requestUsage = `usage: landing request-release LINE [--repo DIR]

Asks the landing daemon for the release of LINE, a release line of the project's [daemon] table made on request: the
tag release-request goes to GitHub on the tip of the target branch, fetched first. The daemon takes it at its next free
moment, releases exactly that commit and deletes the tag. Only the owner asks for a release; an agent never runs this.
--repo DIR  the checkout whose origin is GitHub and whose factory.toml holds the line (default: the current folder)
exit status: 0 requested, 1 not requested (the reason is printed), 2 usage`

// setReleaseHooks gives the loop the project's releases: one after a landing (for the lines made at landing) and the
// answer to a request (for the line made on request).
func setReleaseHooks(loop *daemon.Loop, e daemon.Entry, host daemon.Host, facts queue.Facts, settings landing.Settings, pusher *githubapp.Client) {
	log := passLog(e, host, facts.Target, settings, func(text string) { loop.Say(text) })
	env := landing.NewEnv(settings, e.Checkout, e.Dir, nil, func(text string) { loop.Say(text) })
	rel := release.Releaser{
		Git: func(ctx context.Context, dir string, args ...string) (int, string) {
			ctx, cancel := context.WithTimeout(ctx, daemon.CallLimit)
			defer cancel()
			return landing.ExecGit(ctx, dir, args...)
		},
		Push: pusher, Work: e.Work, Target: facts.Target, Lines: facts.Releases, Now: time.Now, Ensure: env.EnsureClone,
		Prefix: e.LogPrefix, Say: func(text string) { loop.Say(text) }, Name: settings.BotName, Email: settings.BotEmail,
		Passes: log,
	}
	if s := host.LogStore; s != nil {
		rel.Store = landing.Cistore{Program: s.Program, Config: s.Config, Secrets: s.Secrets, Run: landing.ExecRunner}
	}
	for _, l := range facts.Releases {
		if l.When == release.AtLanding {
			loop.Hooks.Release = landingHook(rel)
			break
		}
	}
	if _, ok := release.RequestLine(facts.Releases); ok {
		loop.Hooks.ServeRequest = rel.ServeRequest
	}
	setFullRunHook(loop, e, facts, log, pusher)
}

// landingHook turns a release after a landing into the loop's hook. A tag that was made is given back with the error of
// a later line, so the landing is recorded as released: the tag is on GitHub whatever came after.
func landingHook(rel interface {
	AfterLanding(ctx context.Context, commit string) (string, error)
}) func(ctx context.Context, commit string) (*queue.ReleaseEntry, error) {
	return func(ctx context.Context, commit string) (*queue.ReleaseEntry, error) {
		tag, err := rel.AfterLanding(ctx, commit)
		if tag == "" {
			return nil, err
		}
		return &queue.ReleaseEntry{Tag: tag}, err
	}
}

// runRequestRelease is `landing request-release`.
func runRequestRelease(args []string, out, errs io.Writer) int {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprintln(out, requestUsage)
		return 0
	}
	fs := flag.NewFlagSet("landing request-release", flag.ContinueOnError)
	fs.SetOutput(errs)
	repo := fs.String("repo", ".", "the checkout whose origin is GitHub")
	name := ""
	if len(args) > 0 && len(args[0]) > 0 && args[0][0] != '-' {
		name, args = args[0], args[1:]
	}
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 || name == "" {
		fmt.Fprintln(errs, requestUsage)
		return landing.ExitUsage
	}
	daemonTable, err := queue.LoadDaemon(*repo)
	if err != nil {
		fmt.Fprintln(errs, err)
		return landing.ExitUsage
	}
	line, ok := release.RequestLine(daemonTable.Release)
	if !ok || line.Name != name {
		fmt.Fprintf(errs, "landing request-release: %q is not a release line made on request in %s\n%s\n", name, filepath.Join(*repo, "factory.toml"), requestUsage)
		return landing.ExitUsage
	}
	plan, err := planconf.Load(*repo)
	if err != nil {
		fmt.Fprintln(errs, err)
		return landing.ExitUsage
	}
	ok, words := release.Request(context.Background(), landing.ExecGit, *repo, plan.Base, line, appHelper(*repo))
	fmt.Fprintln(out, words)
	if !ok {
		return 1
	}
	return 0
}

// appHelper is the credential helper that signs the tag push in as the App: the checkout's launcher, which is fomo.exe on Windows.
// "" when it has neither, so git uses whatever sign-in the machine has.
func appHelper(repo string) string {
	for _, name := range []string{"fomo", "fomo.exe"} {
		if launcher := filepath.Join(repo, ".fomo-bin", name); fileExists(launcher) {
			return githubapp.HelperCommand(launcher, repo)
		}
	}
	return ""
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

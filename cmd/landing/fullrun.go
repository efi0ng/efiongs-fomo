package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/boxjob"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/landing/fullrun"
	"github.com/efi0ng/efiongs-fomo/internal/landing/passes"
	"github.com/efi0ng/efiongs-fomo/internal/landing/queue"
	"github.com/efi0ng/efiongs-fomo/internal/landing/release"
	"github.com/efi0ng/efiongs-fomo/internal/planconf"
)

const fullRunUsage = `usage: landing request-full-run [COMMIT] [--repo DIR]

Asks the landing daemon for a run of the whole suite on COMMIT, a commit of the target branch (default: its tip, fetched
first): the tag full-run-request goes to GitHub on it. The daemon runs one at a time on the project's product box, within
the whole suite's spend cap, and deletes the tag when the run has ended. A full run has the box's copy of the product to
itself: it waits while a test, a suite or a check of the box runs, and they wait while it runs. It accepts no failure as
known flaky and makes no release: a release line with full_pass = true then finds its pass. The owner or a session may ask.
To cancel a request that has not started, delete the tag (git push origin :refs/tags/full-run-request).
--repo DIR  the checkout whose origin is GitHub and whose factory.toml holds such a line (default: the current folder)
exit status: 0 requested, 1 not requested (the reason is printed), 2 usage`

// daemonGit is git for the daemon's own calls, each within its limit.
func daemonGit(ctx context.Context, dir string, args ...string) (int, string) {
	ctx, cancel := context.WithTimeout(ctx, daemon.CallLimit)
	defer cancel()
	return landing.ExecGit(ctx, dir, args...)
}

// passLog is the project's passes, kept by its central daemon in its own clone and the log store.
func passLog(e daemon.Entry, host daemon.Host, target string, settings landing.Settings, say func(string)) passes.Log {
	env := landing.NewEnv(settings, e.Checkout, e.Dir, nil, say)
	log := passes.Log{Git: daemonGit, Work: e.Work, Target: target, Prefix: e.LogPrefix, Ensure: env.EnsureClone}
	if s := host.LogStore; s != nil {
		log.Store = landing.Cistore{Program: s.Program, Config: s.Config, Secrets: s.Secrets, Run: landing.ExecRunner}
	}
	return log
}

// setFullRunHook serves the requested full runs of a project with a release line that needs a full pass.
func setFullRunHook(loop *daemon.Loop, e daemon.Entry, facts queue.Facts, log passes.Log, pusher release.Pusher) {
	if !release.NeedsFullPass(facts.Releases) || loop.Box == nil {
		return
	}
	server := fullrun.Server{Passes: log, Push: pusher, Dir: e.Dir, Box: loop.Box.Jobs, Kind: boxjob.SuiteKind(e.Box), Release: loop.Box.Release,
		Records: loop.Box.Records, LogPrefix: e.LogPrefix, Now: time.Now, Hold: loop.Hold}
	loop.Hooks.FullRun = server.Serve
}

// runRequestFullRun is `landing request-full-run`.
func runRequestFullRun(args []string, out, errs io.Writer) int {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprintln(out, fullRunUsage)
		return 0
	}
	fs := flag.NewFlagSet("landing request-full-run", flag.ContinueOnError)
	fs.SetOutput(errs)
	repo := fs.String("repo", ".", "the checkout whose origin is GitHub")
	commit := ""
	if len(args) > 0 && len(args[0]) > 0 && args[0][0] != '-' {
		commit, args = args[0], args[1:]
	}
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 {
		fmt.Fprintln(errs, fullRunUsage)
		return landing.ExitUsage
	}
	table, err := queue.LoadDaemon(*repo)
	if err != nil {
		fmt.Fprintln(errs, err)
		return landing.ExitUsage
	}
	if !release.NeedsFullPass(table.Release) {
		fmt.Fprintln(errs, "landing request-full-run: no release line of this project has full_pass = true, so its daemon serves no full run")
		return landing.ExitUsage
	}
	plan, err := planconf.Load(*repo)
	if err != nil {
		fmt.Fprintln(errs, err)
		return landing.ExitUsage
	}
	ok, words := fullrun.Request(context.Background(), landing.ExecGit, *repo, plan.Base, commit, appHelper(*repo))
	fmt.Fprintln(out, words)
	if !ok {
		return 1
	}
	return 0
}

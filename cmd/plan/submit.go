package main

import (
	"context"
	"flag"
	"fmt"
	"path/filepath"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/planconf"
	"github.com/efi0ng/efiongs-fomo/internal/plansubmit"
)

func runSubmit(args []string, e env) int {
	flags := flag.NewFlagSet("submit", flag.ContinueOnError)
	flags.SetOutput(e.stderr)
	target := flags.String("target", "", "the branch the PR asks to merge into (default: [plan] base)")
	review := flags.String("review-file", "", "Markdown put in the PR description as it is (none: `Review: not made`)")
	draft := flags.Bool("draft", false, "open the PR as a draft with no review asked; the next submit marks it ready")
	from := flags.String("settings-from", "", "the checkout that holds the App's settings")
	if err := flags.Parse(reorder(args, "draft")); err != nil {
		return exitUsage
	}
	if flags.NArg() != 1 {
		fmt.Fprintln(e.stderr, usage)
		return exitUsage
	}
	main, err := mainCheckout(e.cwd)
	var cfg planconf.Plan
	if err == nil {
		cfg, err = planconf.Load(main)
	}
	if err == nil && *from != "" {
		*from, err = filepath.Abs(*from)
	}
	if err != nil {
		fmt.Fprintf(e.stderr, "Not made: %v\n", err)
		return exitFailed
	}
	settings := *from
	if settings == "" && cfg.SettingsCheckout != "" {
		settings = planconf.Under(main, cfg.SettingsCheckout)
	}
	if settings == "" {
		settings = main
	}
	if *target == "" {
		*target = cfg.Base
	}
	if *review != "" {
		if *review, err = filepath.Abs(*review); err != nil {
			fmt.Fprintf(e.stderr, "Not made: %v\n", err)
			return exitFailed
		}
	}
	return plansubmit.Run(context.Background(), plansubmit.Options{
		Main: main, Plan: flags.Arg(0), Target: *target, ReviewFile: *review, Draft: *draft, Config: cfg,
		Connect: func(ctx context.Context) (plansubmit.GitHub, string, error) {
			return connect(ctx, e, main, settings, *draft)
		},
		Stdout: e.stdout, Stderr: e.stderr,
	})
}

// app is the push and the PR as the GitHub App: the push may change workflow files, the PR call asks no more than it needs.
type app struct{ push, prs *githubapp.Client }

func (a app) Push(ctx context.Context, checkout, branch string) (string, error) {
	return a.push.Push(ctx, checkout, branch)
}

func (a app) Submit(ctx context.Context, in githubapp.SubmitInput) (githubapp.SubmitResult, error) {
	return a.prs.Submit(ctx, in)
}

func connect(ctx context.Context, e env, main, settings string, draft bool) (plansubmit.GitHub, string, error) {
	s, err := githubapp.LoadSettings(settings, e.environ, e.home)
	if err != nil {
		return nil, "", err
	}
	repo, err := githubapp.OriginRepo(ctx, main)
	if err != nil {
		return nil, "", err
	}
	client := func(p githubapp.Permissions) *githubapp.Client {
		return &githubapp.Client{ClientID: s.ClientID, KeyFile: s.KeyFile, Repo: repo, Permissions: p}
	}
	return app{push: client(githubapp.PushOwn), prs: client(githubapp.ForSubmit(draft))}, s.OwnerLogin, nil
}

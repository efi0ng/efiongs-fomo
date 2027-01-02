package main

import (
	"context"
	"flag"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/efi0ng/efiongs-fomo/command"
	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/planconf"
	"github.com/efi0ng/efiongs-fomo/internal/plansubmit"
	"github.com/efi0ng/efiongs-fomo/internal/planworktree"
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
	main, err := planworktree.MainCheckout(e.cwd)
	var cfg planconf.Plan
	tree := ""
	if err == nil {
		// Run from the plan's worktree, the branch's own [plan] table is the one submitted with, as its own code is:
		// a branch that changes the table, or a main checkout behind origin, never submits with another's.
		root := main
		if tree = planTree(e.cwd, flags.Arg(0)); tree != "" {
			root = tree
		}
		cfg, err = planconf.Load(root)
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
		Main: main, Tree: tree, Plan: flags.Arg(0), Target: *target, ReviewFile: *review, Draft: *draft, Config: cfg,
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

func (a app) Ready(ctx context.Context, branch string) (bool, error) {
	return plansubmit.MarkDraftReady(ctx, a.prs, branch)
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

// planTree is the top of the worktree holding dir when its branch is wip/<plan>, else "".
func planTree(dir, plan string) string {
	branch, err := command.New("git", "-C", dir, "symbolic-ref", "--quiet", "--short", "HEAD").Output()
	if err != nil || strings.TrimSpace(string(branch)) != "wip/"+plan {
		return ""
	}
	top, err := command.New("git", "-C", dir, "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return ""
	}
	return filepath.Clean(strings.TrimSpace(string(top)))
}

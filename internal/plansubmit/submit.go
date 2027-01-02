// Package plansubmit is `plan submit`: it checks a plan's worktree, runs the project's commands, pushes the plan's
// branch as the GitHub App and opens or updates its PR. The project's facts are the [plan] table of its factory.toml.
package plansubmit

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	starter "github.com/efi0ng/efiongs-fomo/command"
	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/planconf"
	"github.com/efi0ng/efiongs-fomo/internal/planworktree"
	"github.com/efi0ng/efiongs-fomo/internal/secretfile"
)

// Exit statuses besides a command's own: 0 done, 1 refused or failed, 3 only the PR description's edit failed.
const (
	ExitDone       = 0
	ExitRefused    = 1
	ExitBodyNotSet = 3
)

// GitHub is what a submit asks of GitHub: the draft's end, the push and the PR.
type GitHub interface {
	Ready(ctx context.Context, branch string) (bool, error)
	Push(ctx context.Context, checkout, branch string) (string, error)
	Submit(ctx context.Context, in githubapp.SubmitInput) (githubapp.SubmitResult, error)
}

// MarkDraftReady takes the branch's open PR out of draft and says whether it did; with no open draft it does nothing. It
// refuses a draft with auto-merge on: were the push after it to fail, the old commit could merge by itself.
func MarkDraftReady(ctx context.Context, c *githubapp.Client, branch string) (bool, error) {
	pr, err := c.OpenPRFor(ctx, branch)
	if err != nil || pr == nil || !pr.Draft {
		return false, err
	}
	if pr.AutoMerge != nil {
		return false, fmt.Errorf("PR #%d is a draft with auto-merge on: turn auto-merge off, then submit again", pr.Number)
	}
	if err := c.MarkReady(ctx, pr.NodeID); err != nil {
		return false, err
	}
	return true, nil
}

// Options is one submit. Connect is called once the commands have passed, so a missing App setting refuses a submit
// that would have run its checks for nothing last.
type Options struct {
	Main       string // the main checkout, absolute
	Tree       string // the plan's worktree when the caller knows it (its [plan] table is Config); else found from Main
	Plan       string
	Target     string // the branch the PR asks to merge into
	ReviewFile string
	Draft      bool
	Config     planconf.Plan
	Connect    func(ctx context.Context) (gh GitHub, owner string, err error)
	Stdout     io.Writer // the commands' output and the result
	Stderr     io.Writer // refusals and notes
}

// Run is the whole submit; it returns the exit status. A refusal is printed as "Not made: <why>".
func Run(ctx context.Context, o Options) int {
	fetched := false
	err := o.run(ctx, &fetched)
	// Last, so the output of the commands and the PR message never bury it; a run refused before its fetch has none.
	defer func() {
		if fetched {
			planworktree.WarnMainCheckout(o.Stderr, o.Main, o.Config.Base)
		}
	}()
	if err != nil {
		var stop stopped
		if errors.As(err, &stop) {
			return stop.code
		}
		fmt.Fprintf(o.Stderr, "Not made: %v\n", err)
		return ExitRefused
	}
	return ExitDone
}

// stopped is a command's own failure: its exit code is the submit's.
type stopped struct{ code int }

func (s stopped) Error() string { return fmt.Sprintf("a command exited with %d", s.code) }

func (o Options) run(ctx context.Context, fetched *bool) error {
	issue, err := Issue(o.Plan)
	if err != nil {
		return err
	}
	review, hasReview := "", false
	if o.ReviewFile != "" {
		data, err := os.ReadFile(o.ReviewFile)
		if err != nil {
			return fmt.Errorf("no review file %s", o.ReviewFile)
		}
		review, hasReview = string(data), true
	}
	tree := o.Tree
	if tree == "" {
		tree = filepath.Join(planconf.Under(o.Main, o.Config.Worktrees), o.Plan)
	}
	branch := "wip/" + o.Plan
	if err := checkTree(tree, branch); err != nil {
		return err
	}
	commands, err := o.expand(tree, branch)
	if err != nil {
		return err
	}
	remote := "origin/" + o.Target
	if out, err := git(tree, "fetch", "origin", fmt.Sprintf("+refs/heads/%s:refs/remotes/%s", o.Target, remote)); err != nil {
		return fmt.Errorf("%s could not be fetched: %s", remote, out)
	}
	*fetched = true
	if !o.Draft {
		// The fork point, not the target's tip: a card reworded on the target since is not this branch's change.
		fork, err := git(tree, "merge-base", "HEAD", remote)
		if err != nil {
			return fmt.Errorf("no common ancestor of HEAD and %s: %s", remote, fork)
		}
		changed, err := ChangedInvariants(tree, fork)
		if err != nil {
			return err
		}
		if missing := MissingFromReview(changed, review); len(missing) > 0 {
			return errors.New(Refusal(missing))
		}
	}
	for _, argv := range commands {
		cmd := starter.Context(ctx, argv[0], argv[1:]...)
		cmd.Dir, cmd.Stdout, cmd.Stderr = tree, o.Stdout, o.Stderr
		if err := cmd.Run(); err != nil {
			var exit *exec.ExitError
			if errors.As(err, &exit) {
				fmt.Fprintf(o.Stderr, "Not made: %s exited with %d\n", argv[0], exit.ExitCode())
				return stopped{exit.ExitCode()}
			}
			return fmt.Errorf("%s could not run: %v", argv[0], err)
		}
	}
	gh, owner, err := o.Connect(ctx)
	if err != nil {
		return err
	}
	readied := false
	if !o.Draft && !onOrigin(tree, branch) {
		// Before the push: GitHub names the push's check run by the draft state it sees, and a push to a draft followed by
		// ready starts two runs on one commit, of which a later `check (draft)` blocks the merge for good.
		if readied, err = gh.Ready(ctx, branch); err != nil {
			return err
		}
	}
	if out, err := gh.Push(ctx, tree, branch); err != nil {
		reason := strings.TrimPrefix(err.Error(), "git push: ")
		if readied {
			return fmt.Errorf("push failed: %v\nThe PR is no longer a draft and is still on its old commit, with auto-merge off: run submit again to finish it", reason)
		}
		return fmt.Errorf("push failed: %v", reason)
	} else if out != "" {
		fmt.Fprintln(o.Stdout, out)
	}
	title, body := o.prText(tree, remote, issue, review, hasReview)
	result, err := gh.Submit(ctx, githubapp.SubmitInput{
		Plan: o.Plan, Base: o.Target, Title: title, Body: body, Owner: owner, Draft: o.Draft, DraftMarker: o.Config.PR.DraftMarker,
	})
	if err != nil {
		return err
	}
	fmt.Fprintln(o.Stdout, result.Message)
	if result.BodyErr != nil {
		fmt.Fprintf(o.Stderr, "PR description not updated: %v\n", result.BodyErr)
		return stopped{ExitBodyNotSet}
	}
	return nil
}

// onOrigin says whether origin's branch is already at the tree's commit; false when it cannot tell.
func onOrigin(tree, branch string) bool {
	head, err := git(tree, "rev-parse", "HEAD")
	if err != nil {
		return false
	}
	ref := "refs/heads/" + branch
	out, err := git(tree, "ls-remote", "origin", ref)
	return err == nil && strings.Contains(out, head+"\t"+ref)
}

// prText builds the PR text. The branch is pushed by now, so a failure to read its changes never stops the PR: it is
// one line and no note on the checks' own config.
func (o Options) prText(tree, remote, issue, review string, hasReview bool) (string, string) {
	var config []string
	if len(o.Config.PR.CheckConfig) > 0 {
		out, err := git(tree, "diff", "--name-only", "--no-renames", remote+"...HEAD")
		if err != nil {
			fmt.Fprintln(o.Stdout, "The check-config list could not be read; the PR names no change to the checks' own config.")
		} else {
			config = ChangedCheckConfig(strings.Split(out, "\n"), o.Config.PR.CheckConfig)
		}
	}
	return Text(o.Plan, issue, review, hasReview, o.Draft, o.Config.PR, config)
}

// checkTree refuses a tree that is missing, dirty or not on the plan's branch.
func checkTree(tree, branch string) error {
	if st, err := os.Stat(tree); err != nil || !st.IsDir() {
		return fmt.Errorf("%s is not a folder", tree)
	}
	on, err := git(tree, "branch", "--show-current")
	if err != nil {
		return fmt.Errorf("%s is not a git worktree: %s", tree, on)
	}
	if on != branch {
		return fmt.Errorf("%s is on %q, not %s", tree, on, branch)
	}
	if dirty, err := git(tree, "status", "--porcelain"); err != nil || dirty != "" {
		return fmt.Errorf("%s has uncommitted changes", tree)
	}
	return nil
}

// expand is the argument lists to run, in order, with every placeholder replaced; a step a draft skips is left out.
// A bad placeholder refuses the submit before anything runs.
func (o Options) expand(tree, branch string) ([][]string, error) {
	root := o.Main
	if o.Tree != "" {
		root = o.Tree // the key table beside the [plan] table it came with
	}
	classes, err := o.Config.KeyClasses(root)
	if err != nil {
		return nil, err
	}
	values := map[string]string{}
	if data, err := os.ReadFile(filepath.Join(tree, ".env")); err == nil {
		if values, err = secretfile.Parse(string(data), filepath.Join(tree, ".env")); err != nil {
			return nil, err
		}
	}
	ex := planconf.Expander{
		Vars:    map[string]string{"plan": o.Plan, "branch": branch, "target": o.Target, "worktree": tree},
		Env:     values,
		Classes: classes, KeyClass: o.Config.KeyClass,
	}
	var all [][]string
	for i, c := range o.Config.Submit {
		argv := c.For(o.Draft)
		if argv == nil {
			continue
		}
		out := make([]string, len(argv))
		for j, arg := range argv {
			if out[j], err = ex.Expand(arg); err != nil {
				return nil, fmt.Errorf("[plan] submit[%d]: %w", i, err)
			}
		}
		all = append(all, out)
	}
	return all, nil
}

func git(dir string, args ...string) (string, error) {
	out, err := starter.New("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

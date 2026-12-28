package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/command"
	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
)

// The newest runs one call shows, and the log lines it shows of a failed step.
const (
	runsShown = 10
	logLines  = 40
)

// runReader is what the report reads from GitHub.
type runReader interface {
	WorkflowRuns(context.Context, githubapp.RunQuery) ([]githubapp.WorkflowRun, error)
	RunJobs(ctx context.Context, run int64) ([]githubapp.Job, error)
	StepLogEnd(ctx context.Context, job int64, step githubapp.Step, max int) ([]string, error)
}

// runRuns shows the workflow runs of a branch (the current one by default) or a commit. It only reads, with a token
// that can do nothing else, and exits 0 whatever the runs' results.
func runRuns(args []string, e env) int {
	flags := flag.NewFlagSet("runs", flag.ContinueOnError)
	flags.SetOutput(e.stderr)
	branch := flags.String("branch", "", "the branch (default: the current one)")
	commit := flags.String("commit", "", "a commit, instead of a branch")
	repo := flags.String("repo", "", "the repository (owner/name; default: the origin of the current folder)")
	from := flags.String("settings-from", e.cwd, "the checkout that holds the App's settings")
	lines := flags.Int("lines", logLines, "how many lines of a failed step's log to show")
	if err := flags.Parse(args); err != nil {
		return exitUsage
	}
	if flags.NArg() > 0 || *lines < 1 || (*branch != "" && *commit != "") {
		fmt.Fprintln(e.stderr, usage)
		return exitUsage
	}
	if err := showRuns(context.Background(), e, *repo, *from, *branch, *commit, *lines); err != nil {
		fmt.Fprintln(e.stderr, "plan runs:", err)
		return exitFailed
	}
	return exitDone
}

func showRuns(ctx context.Context, e env, repo, from, branch, commit string, lines int) error {
	query, err := runQuery(ctx, e.cwd, branch, commit)
	if err != nil {
		return err
	}
	if repo == "" {
		if repo, err = githubapp.OriginRepo(ctx, e.cwd); err != nil {
			return err
		}
	}
	settings, err := githubapp.LoadSettings(from, e.environ, e.home)
	if err != nil {
		return err
	}
	c := &githubapp.Client{ClientID: settings.ClientID, KeyFile: settings.KeyFile, Repo: repo, Permissions: githubapp.ActionsRead}
	// GitHub's 422 to the token request: the installation was never given what it asks for.
	if _, err := c.Token(ctx); err != nil {
		var api *githubapp.APIError
		if errors.As(err, &api) && api.Status == 422 {
			return fmt.Errorf("the App may not read %s's workflow runs: the owner gives it Actions: Read-only and accepts that on the installation (%w)", repo, err)
		}
		return err
	}
	return reportRuns(ctx, c, query, lines, e.stdout)
}

var fullCommit = regexp.MustCompile(`^[0-9a-f]{40}$`)

// runQuery turns the flags into what GitHub can be asked: a branch's name or a commit's full id.
func runQuery(ctx context.Context, cwd, branch, commit string) (githubapp.RunQuery, error) {
	q := githubapp.RunQuery{Branch: branch, Commit: commit, Max: runsShown}
	git := func(args ...string) (string, error) {
		out, err := command.Context(ctx, "git", append([]string{"-C", cwd}, args...)...).Output()
		return strings.TrimSpace(string(out)), err
	}
	switch {
	case commit != "" && !fullCommit.MatchString(commit):
		full, err := git("rev-parse", "--verify", "--quiet", "--end-of-options", commit+"^{commit}")
		if err != nil {
			return q, fmt.Errorf("%s is no commit here: give its full id", commit)
		}
		q.Commit = full
	case commit == "" && branch == "":
		current, err := git("symbolic-ref", "--short", "--quiet", "HEAD")
		if err != nil {
			return q, errors.New("no branch is checked out here: name one with --branch, or a commit with --commit")
		}
		q.Branch = current
	}
	return q, nil
}

// reportRuns prints one line for each run, newest first. Under a run that went wrong, or is still going, it prints each
// failed job with its failed step and the end of that step's log; an older commit's run whose workflow ran again since
// gets its line only.
func reportRuns(ctx context.Context, r runReader, q githubapp.RunQuery, lines int, out io.Writer) error {
	runs, err := r.WorkflowRuns(ctx, q)
	if err != nil {
		return err
	}
	of := "branch " + q.Branch
	if q.Commit != "" {
		of = "commit " + q.Commit
	}
	if len(runs) == 0 {
		fmt.Fprintf(out, "No workflow run for %s.\n", of)
		return nil
	}
	fmt.Fprintf(out, "Workflow runs for %s, newest first (at most %d):\n", of, q.Max)
	newest := map[int64]string{} // workflow -> the commit of its newest run
	for _, run := range runs {
		state := run.Status
		if run.Conclusion != "" {
			state = run.Conclusion
		}
		fmt.Fprintf(out, "%s  %s  %.9s  %s  %s  %s\n", state, run.Name, run.HeadSHA, run.Event, run.CreatedAt.UTC().Format(time.RFC3339), run.URL)
		if _, seen := newest[run.WorkflowID]; !seen {
			newest[run.WorkflowID] = run.HeadSHA
		}
		switch run.Conclusion {
		case "success", "skipped", "neutral":
			continue
		}
		if newest[run.WorkflowID] != run.HeadSHA {
			continue
		}
		if err := reportFailedJobs(ctx, r, run, lines, out); err != nil {
			return err
		}
	}
	return nil
}

func reportFailedJobs(ctx context.Context, r runReader, run githubapp.WorkflowRun, lines int, out io.Writer) error {
	jobs, err := r.RunJobs(ctx, run.ID)
	if err != nil {
		return err
	}
	if len(jobs) == 0 && run.Status == "completed" {
		fmt.Fprintln(out, "  no job started: the run's page says why")
	}
	for _, job := range jobs {
		if !job.Failed() {
			continue
		}
		step, found := job.FailedStep()
		name := step.Name
		if !found {
			name = "none named"
		}
		fmt.Fprintf(out, "  job: %s (%s)\n  failed step: %s\n", job.Name, job.Conclusion, name)
		// A log that is gone (GitHub keeps it for a time) or not there yet hides nothing of the rest.
		end, err := r.StepLogEnd(ctx, job.ID, step, lines)
		if err != nil {
			fmt.Fprintf(out, "  log: not read (%v)\n", err)
			continue
		}
		fmt.Fprintln(out, "  end of its log:")
		for _, line := range end {
			fmt.Fprintln(out, "    "+line)
		}
	}
	return nil
}

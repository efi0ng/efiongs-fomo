package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/gitfixture"
	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
)

type fakeRuns struct {
	runs []githubapp.WorkflowRun
	jobs map[int64][]githubapp.Job
	logs map[int64][]string
}

func (f fakeRuns) WorkflowRuns(context.Context, githubapp.RunQuery) ([]githubapp.WorkflowRun, error) {
	return f.runs, nil
}

func (f fakeRuns) RunJobs(_ context.Context, run int64) ([]githubapp.Job, error) {
	return f.jobs[run], nil
}

func (f fakeRuns) StepLogEnd(_ context.Context, job int64, _ githubapp.Step, _ int) ([]string, error) {
	if lines, ok := f.logs[job]; ok {
		return lines, nil
	}
	return nil, errors.New("410")
}

func report(t *testing.T, f fakeRuns) string {
	t.Helper()
	var out bytes.Buffer
	if err := reportRuns(context.Background(), f, githubapp.RunQuery{Branch: "wip/x", Max: 10}, 5, &out); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestRunsShowTheFailedStepAndItsLog(t *testing.T) {
	failed := func(id int64, step string) githubapp.Job {
		return githubapp.Job{ID: id, Name: "job-" + step, Conclusion: "failure", Steps: []githubapp.Step{{Name: step, Conclusion: "failure"}}}
	}
	out := report(t, fakeRuns{
		runs: []githubapp.WorkflowRun{
			{ID: 1, Name: "Image", Status: "in_progress", HeadSHA: "new", WorkflowID: 1},
			{ID: 2, Name: "Check", Status: "completed", Conclusion: "failure", HeadSHA: "new", WorkflowID: 2},
			{ID: 3, Name: "Check", Status: "completed", Conclusion: "failure", HeadSHA: "old", WorkflowID: 2},
			{ID: 4, Name: "Broken", Status: "completed", Conclusion: "startup_failure", HeadSHA: "new", WorkflowID: 3},
		},
		jobs: map[int64][]githubapp.Job{
			1: {failed(10, "push-image"), {ID: 11, Name: "still-going", Status: "in_progress"}},
			2: {failed(20, "unit-tests"), {ID: 21, Name: "fine", Conclusion: "success"}},
			3: {failed(30, "old-step")},
		},
		logs: map[int64][]string{10: {"denied: no such image"}},
	})
	for _, want := range []string{
		"in_progress  Image", "failed step: push-image", "    denied: no such image", // a failure shows before the run ends
		"failure  Check  new", "failed step: unit-tests", "log: not read (410)", // a log that is gone hides nothing else
		"failure  Check  old", "startup_failure  Broken", "no job started",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
	for _, not := range []string{"old-step", "fine", "still-going"} {
		if strings.Contains(out, not) {
			t.Errorf("%q in:\n%s", not, out)
		}
	}
	if out := report(t, fakeRuns{}); out != "No workflow run for branch wip/x.\n" {
		t.Errorf("no run: %q", out)
	}
}

func TestRunQueryIsTheCurrentBranchOrAFullCommit(t *testing.T) {
	p := gitfixture.New(t, map[string]string{"x": "y"}, nil)
	ctx := context.Background()
	head := strings.TrimSpace(gitfixture.Git(t, p.Main, "rev-parse", "HEAD"))
	if q, err := runQuery(ctx, p.Main, "", ""); err != nil || q.Branch != "main" || q.Commit != "" {
		t.Errorf("no flag: %+v, %v", q, err)
	}
	if q, err := runQuery(ctx, p.Main, "", head[:8]); err != nil || q.Commit != head {
		t.Errorf("a short id: %+v, %v", q, err)
	}
	if _, err := runQuery(ctx, p.Main, "", "nothere"); err == nil {
		t.Error("an unknown commit is taken")
	}
	gitfixture.Git(t, p.Main, "checkout", "-q", "--detach")
	if _, err := runQuery(ctx, p.Main, "", ""); err == nil {
		t.Error("no branch and no error")
	}
	if code, _, _ := runPlan(t, p.Main, "", "runs", "--branch", "a", "--commit", "b"); code != 2 {
		t.Errorf("both flags: code %d", code)
	}
}

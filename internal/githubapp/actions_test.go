package githubapp

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

func at(clock string) time.Time {
	t, err := time.Parse(time.RFC3339, "2026-12-28T"+clock+"Z")
	if err != nil {
		panic(err)
	}
	return t
}

// The runs are asked by branch or by commit, with a token that can only read actions, and the jobs of every page come back.
func TestWorkflowRunsAndJobsAreReadWithAReadOnlyToken(t *testing.T) {
	s := newStub(t)
	s.json("GET /repos/o/r/actions/runs", 200, map[string]any{"total_count": 1, "workflow_runs": []map[string]any{
		{"id": 5, "name": "Check", "status": "completed", "conclusion": "failure", "head_sha": "abc", "workflow_id": 9},
		{"id": 4, "name": "Check", "status": "in_progress", "conclusion": nil, "head_sha": "abc", "workflow_id": 9}}})
	c := s.client(t, ActionsRead)
	runs, err := c.WorkflowRuns(ctx, RunQuery{Branch: "wip/a&b", Max: 10})
	if err != nil || len(runs) != 2 || runs[0].ID != 5 || runs[0].Conclusion != "failure" || runs[1].Conclusion != "" {
		t.Fatalf("%+v, %v", runs, err)
	}
	if _, err := c.WorkflowRuns(ctx, RunQuery{Commit: "abc", Max: 10}); err != nil {
		t.Fatal(err)
	}
	asked := s.requests()
	if asked[0].Target != "/repos/o/r/actions/runs?branch=wip%2Fa%26b&per_page=10" || asked[1].Target != "/repos/o/r/actions/runs?head_sha=abc&per_page=10" {
		t.Errorf("asked %q and %q", asked[0].Target, asked[1].Target)
	}
	for _, r := range s.log {
		if strings.HasSuffix(r.Target, "/access_tokens") && !reflect.DeepEqual(r.Body["permissions"], map[string]any{"actions": "read", "metadata": "read"}) {
			t.Errorf("the token asks for %v", r.Body["permissions"])
		}
	}

	s.route("GET /repos/o/r/actions/runs/5/jobs", func(w http.ResponseWriter, _ map[string]any) {
		page := `{"jobs":[{"id":999,"conclusion":"failure"}]}`
		if strings.HasSuffix(s.lastTarget(), "&page=1") {
			page = `{"jobs":[` + strings.TrimSuffix(strings.Repeat(`{"id":1,"conclusion":"success"},`, perPage), ",") + `]}`
		}
		w.Write([]byte(page))
	})
	jobs, err := c.RunJobs(ctx, 5)
	if err != nil || len(jobs) != perPage+1 || jobs[perPage].ID != 999 || !jobs[perPage].Failed() {
		t.Errorf("%d jobs, %v", len(jobs), err)
	}
}

func TestTheFailedStepIsTheFirstFailureElseTheCancelledOne(t *testing.T) {
	steps := []Step{{Name: "a", Conclusion: "success"}, {Name: "b", Conclusion: "cancelled"}, {Name: "c", Conclusion: "failure"}, {Name: "d", Conclusion: "failure"}}
	if s, ok := (Job{Steps: steps}).FailedStep(); !ok || s.Name != "c" {
		t.Errorf("%v %v", s, ok)
	}
	if s, ok := (Job{Steps: steps[:2]}).FailedStep(); !ok || s.Name != "b" {
		t.Errorf("out of time: %v %v", s, ok)
	}
	if _, ok := (Job{Steps: steps[:1]}).FailedStep(); ok {
		t.Error("a job with no failed step names one")
	}
}

const jobLog = "\ufeff2026-12-28T10:00:00.1000000Z setting up\n" +
	"2026-12-28T10:00:05.0000000Z ##[group]Run build\n" +
	"2026-12-28T10:00:06.0000000Z \x1b[31mbad\x1b[0m thing\n" +
	"2026-12-28T10:00:07.1000000Z ##[error]first line of it\n" +
	"second line of it\n" +
	"2026-12-28T10:00:07.2000000Z Post job cleanup.\n" +
	"2026-12-28T10:00:07.3000000Z cleaning\n" +
	"2026-12-28T10:00:09.0000000Z Cleaning up orphan processes\n"

func TestLogEndIsTheFailedStepsOwn(t *testing.T) {
	step := Step{StartedAt: at("10:00:05"), CompletedAt: at("10:00:07")}
	cases := []struct {
		name, log string
		step      Step
		max       int
		want      []string
	}{
		{"up to the error, not the cleanup of the same second", jobLog, step, 10,
			[]string{"##[group]Run build", "bad thing", "##[error]first line of it", "second line of it"}},
		{"the last lines only", jobLog, step, 2, []string{"##[error]first line of it", "second line of it"}},
		{"no step: the end of the whole log", jobLog, Step{}, 1, []string{"Cleaning up orphan processes"}},
		{"a step with no line of its own: the same", jobLog, Step{StartedAt: at("12:00:00"), CompletedAt: at("12:00:01")}, 1, []string{"Cleaning up orphan processes"}},
		{"an error the step went on after is not its end",
			"2026-12-28T10:00:05Z ##[error]early\n2026-12-28T10:00:06Z ##[group]more\n2026-12-28T10:00:07Z ##[error]late\n", step, 1, []string{"##[error]late"}},
		{"a very long line is cut and the next one is read",
			"2026-12-28T10:00:05Z " + strings.Repeat("x", 200<<10) + "\n2026-12-28T10:00:06Z after\n", step, 5,
			[]string{strings.Repeat("x", longestLine) + "...", "after"}},
	}
	for _, c := range cases {
		got, err := logEnd(strings.NewReader(c.log), c.step, c.max)
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %q, %v", c.name, got, err)
		}
	}
}

// GitHub redirects a log read to a signed address on another host: the token does not go there, and a refusal there
// shows neither the address nor the reply.
func TestTheSignedLogAddressAndTheTokenStayPrivate(t *testing.T) {
	var auth string
	status := 200
	store := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		w.WriteHeader(status)
		w.Write([]byte("2026-12-28T10:00:00Z signature-in-reply\n"))
	}))
	defer store.Close()
	s := newStub(t)
	// Another host name for the same machine: the client drops the token only when the host changes.
	address := strings.Replace(store.URL, "127.0.0.1", "localhost", 1) + "/log?sig=SIGNED"
	s.route("GET /repos/o/r/actions/jobs/3/logs", func(w http.ResponseWriter, _ map[string]any) {
		w.Header().Set("Location", address)
		w.WriteHeader(302)
	})
	c := s.client(t, ActionsRead)
	if got, err := c.StepLogEnd(ctx, 3, Step{}, 5); err != nil || len(got) != 1 || auth != "" {
		t.Errorf("%q, %v, authorization sent on: %v", got, err, auth != "")
	}
	status = 403
	_, refused := c.StepLogEnd(ctx, 3, Step{}, 5)
	store.Close()
	_, gone := c.StepLogEnd(ctx, 3, Step{}, 5)
	for _, err := range []error{refused, gone} {
		if err == nil || strings.Contains(err.Error(), "SIGNED") || strings.Contains(err.Error(), "signature") || strings.Contains(err.Error(), stubToken) {
			t.Errorf("error: %v", err)
		}
	}
}

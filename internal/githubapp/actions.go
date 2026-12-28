package githubapp

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// ActionsRead is all a read of the workflow runs needs: the runs, their jobs and their logs, read only.
var ActionsRead = Permissions{"actions": "read", "metadata": "read"}

// WorkflowRun is one GitHub Actions run. Conclusion is empty until Status is "completed".
type WorkflowRun struct {
	ID         int64     `json:"id"`
	Name       string    `json:"name"`
	Event      string    `json:"event"`
	Status     string    `json:"status"`
	Conclusion string    `json:"conclusion"`
	HeadSHA    string    `json:"head_sha"`
	WorkflowID int64     `json:"workflow_id"`
	URL        string    `json:"html_url"`
	CreatedAt  time.Time `json:"created_at"`
}

// Job is one job of a run's latest attempt.
type Job struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	Steps      []Step `json:"steps"`
}

// Step is one step of a job. GitHub gives its times in whole seconds.
type Step struct {
	Name        string    `json:"name"`
	Conclusion  string    `json:"conclusion"`
	StartedAt   time.Time `json:"started_at"`
	CompletedAt time.Time `json:"completed_at"`
}

// Failed is whether the job itself went wrong (not one cancelled or skipped because of another).
func (j Job) Failed() bool {
	return j.Conclusion == "failure" || j.Conclusion == "timed_out" || j.Conclusion == "startup_failure"
}

// FailedStep is the step the job failed at: the first that failed, else the one cancelled when the job ran out of time.
func (j Job) FailedStep() (Step, bool) {
	for _, among := range [][]string{{"failure", "timed_out"}, {"cancelled"}} {
		for _, s := range j.Steps {
			for _, conclusion := range among {
				if s.Conclusion == conclusion {
					return s, true
				}
			}
		}
	}
	return Step{}, false
}

// RunQuery picks the runs: those of a commit (its full id) when Commit is set, else those of a branch.
type RunQuery struct {
	Branch, Commit string
	Max            int // at most 100, GitHub's largest page
}

// WorkflowRuns are the newest runs the query picks, newest first.
func (c *Client) WorkflowRuns(ctx context.Context, q RunQuery) ([]WorkflowRun, error) {
	by := url.Values{"per_page": {fmt.Sprint(q.Max)}}
	if q.Commit != "" {
		by.Set("head_sha", q.Commit)
	} else {
		by.Set("branch", q.Branch)
	}
	var got struct {
		Runs []WorkflowRun `json:"workflow_runs"`
	}
	err := c.call(ctx, "GET", fmt.Sprintf("/repos/%s/actions/runs?%s", c.Repo, by.Encode()), nil, &got)
	return got.Runs, err
}

// RunJobs is every job of the run's latest attempt.
func (c *Client) RunJobs(ctx context.Context, run int64) ([]Job, error) {
	var all []Job
	for page := 1; ; page++ {
		var got struct {
			Jobs []Job `json:"jobs"`
		}
		path := fmt.Sprintf("/repos/%s/actions/runs/%d/jobs?filter=latest&per_page=%d&page=%d", c.Repo, run, perPage, page)
		if err := c.call(ctx, "GET", path, nil, &got); err != nil {
			return nil, err
		}
		all = append(all, got.Jobs...)
		if len(got.Jobs) < perPage {
			return all, nil
		}
	}
}

// StepLogEnd is the last max lines the step wrote in the job's log (of the whole log for a zero step, or when no line
// falls in the step's time). GitHub answers with a redirect to a signed address: neither that address nor a reply's
// text reaches an error.
func (c *Client) StepLogEnd(ctx context.Context, job int64, step Step, max int) ([]string, error) {
	token, err := c.Token(ctx)
	if err != nil {
		return nil, err
	}
	if c.Limit > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.Limit)
		defer cancel()
	}
	path := fmt.Sprintf("/repos/%s/actions/jobs/%d/logs", c.Repo, job)
	req, err := c.request(ctx, "GET", path, token, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, &APIError{Message: "GET " + path + ": no reply from GitHub"}
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, &APIError{Message: fmt.Sprintf("GET %s: %d", path, resp.StatusCode), Status: resp.StatusCode}
	}
	lines, err := logEnd(resp.Body, step, max)
	if err != nil {
		return nil, &APIError{Message: "GET " + path + ": the log could not be read"}
	}
	return lines, nil
}

// logEnd reads a job's log, which has no mark between steps: a line is the step's by its time. The step's times are
// whole seconds, so the next step's first lines can fall in its last one: what follows the last error from the
// next part of the job on is left out.
func logEnd(log io.Reader, step Step, max int) ([]string, error) {
	whole, own := tail{max: max}, tail{max: max}
	var ended []string // own's lines when the step looked over
	failed := false    // an error line since then
	r := bufio.NewReaderSize(log, 64<<10)
	for {
		raw, more, err := r.ReadLine()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		text := string(raw)
		for more && err == nil { // the rest of a very long line is dropped
			_, more, err = r.ReadLine()
		}
		stamp, text, _ := strings.Cut(strings.TrimPrefix(text, "\ufeff"), " ")
		at, bad := time.Parse(time.RFC3339Nano, stamp)
		if bad != nil {
			text = strings.TrimSuffix(stamp+" "+text, " ")
			at = whole.at // a line with no time of its own goes with the one before
		}
		whole.at = at
		text = plain(text)
		whole.add(text)
		if at.Before(step.StartedAt) || !at.Before(step.CompletedAt.Add(time.Second)) {
			continue
		}
		switch {
		case strings.HasPrefix(text, "##[error]"):
			failed, ended = true, nil
		case failed && nextPart(text):
			failed, ended = false, own.copy()
		}
		own.add(text)
	}
	switch {
	case ended != nil:
		return ended, nil
	case len(own.lines) > 0:
		return own.lines, nil
	}
	return whole.lines, nil
}

// nextPart is whether a line opens another step or is the runner's own work at the end of a job.
func nextPart(line string) bool {
	switch line {
	case "Post job cleanup.", "Evaluate and set job outputs", "Cleaning up orphan processes":
		return true
	}
	return strings.HasPrefix(line, "##[group]")
}

// tail keeps the last max lines.
type tail struct {
	max   int
	lines []string
	at    time.Time
}

func (t *tail) add(line string) {
	t.lines = append(t.lines, line)
	if len(t.lines) > t.max {
		t.lines = t.lines[1:]
	}
}

func (t *tail) copy() []string { return append([]string{}, t.lines...) }

var escapes = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]`)

// longestLine is the most characters of a log line that are kept.
const longestLine = 500

// plain is a log line without colours and control characters, cut at longestLine.
func plain(line string) string {
	line = strings.Map(func(r rune) rune {
		if r < ' ' && r != '\t' || r >= 0x7f && r < 0xa0 {
			return -1
		}
		return r
	}, escapes.ReplaceAllString(line, ""))
	if r := []rune(line); len(r) > longestLine {
		line = string(r[:longestLine]) + "..."
	}
	return line
}

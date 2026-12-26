package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/queue"
)

// The slot is one pull request test, kept across passes and restarts by what already exists: the request file
// landing.json, the pending status that names its base and try, and the job service's record. The order of a start is
// the request file, then the pending status, then the job, so a restart finds the test wherever it stopped. A test on a
// product box is the same slot (boxslot.go).

var (
	sha40   = regexp.MustCompile(`^[0-9a-f]{40}$`)
	pending = regexp.MustCompile(`^Testing on ([0-9a-f]{8}(?:[0-9a-f]{32})?) \(try ([1-9][0-9]*)\)$`)
)

// requestFile is landing.json as the daemon writes it: the job's request, and the job kind's own words the monitor and
// the box read ("kind" is the sort of landing, "started" its time).
type requestFile struct {
	landing.Request
	Kind    string `json:"kind"`
	Started string `json:"started"`
	// A product box's test that runs nowhere yet: how often it has waited, when it is asked again ("" while its job is
	// in flight), and the stage words, which the box's jobs write over.
	Waits        int    `json:"waits,omitempty"`
	RetryAt      string `json:"retry_at,omitempty"`
	Stage        string `json:"stage,omitempty"`
	StageStarted string `json:"stage_started,omitempty"`
}

const poolKind = "pod"

// WaitingForKey is what the loop says when the box has no verified deploy key: nothing is tested until it has one.
const WaitingForKey = "PR tests require a box remade with the read-only deploy key"

func (l *Loop) requestPath() string { return filepath.Join(l.Dir, landing.RequestName) }

func (l *Loop) occupied() bool {
	_, err := os.Stat(l.requestPath())
	return err == nil
}

func (l *Loop) commitURL(base string) string {
	return "https://github.com/" + l.Repo + "/commit/" + base
}

func pendingText(r landing.Request) string {
	return fmt.Sprintf("Testing on %s (try %d)", r.Base[:8], r.Try)
}

// statuses are the landing bot's own statuses of the commit, newest first.
func (l *Loop) statuses(ctx context.Context, head string) ([]githubapp.Status, error) {
	rows, err := l.gh.Statuses(ctx, head)
	if err != nil {
		return nil, err
	}
	return queue.OwnedStatuses(rows, l.Facts.Markers.LandingBot), nil
}

// running says a test of this project's kind runs now.
func (l *Loop) running(ctx context.Context) (bool, error) {
	jobs, err := l.Jobs.Running(ctx)
	for _, j := range jobs {
		if j.Kind == l.Kind {
			return true, err
		}
	}
	return false, err
}

func (l *Loop) request(c queue.Candidate, base string, try int) (landing.Request, error) {
	head, branch := c.PR.Head.SHA, c.PR.Head.Ref
	if !sha40.MatchString(head) || !sha40.MatchString(base) {
		return landing.Request{}, errors.New("the PR head or target is not a commit SHA")
	}
	plan, _ := queue.PlanSlug(branch)
	return landing.Request{Job: fmt.Sprintf("pr-test-%s-%d", head, try), Try: try, Head: head, Base: base, Branch: branch,
		PR: c.PR.Number, Plan: plan, Target: l.Facts.Target, AcceptFlaky: !c.LabelAt.IsZero()}, nil
}

// mark notes a new request.
func (l *Loop) mark(r landing.Request) error {
	return l.writeNote(requestFile{Request: r, Kind: poolKind, Started: isoformat(l.Now())})
}

// writeNote writes the request file whole, by a rename of a file of its own: a reader sees the old file or the new, never
// half.
func (l *Loop) writeNote(n requestFile) error {
	data, err := json.Marshal(n)
	if err != nil {
		return err
	}
	temp := l.requestPath() + ".tmp"
	if err := os.WriteFile(temp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(temp, l.requestPath())
}

// isoformat is a time as Python's datetime.isoformat writes it for the monitor and the box: the fraction is six digits, and
// there is none for a whole second.
func isoformat(t time.Time) string {
	t = t.UTC()
	if t.Nanosecond()/1000 == 0 {
		return t.Format("2006-01-02T15:04:05-07:00")
	}
	return t.Format("2006-01-02T15:04:05.000000-07:00")
}

func (l *Loop) resultPath(r landing.Request) string { return r.ResultPath(l.Dir) }

// start asks for one test of the candidate against base: false when the box cannot test at all.
func (l *Loop) start(ctx context.Context, c queue.Candidate, base string) (bool, error) {
	if _, err := landing.VerifiedKey(l.Settings); err != nil && l.Box == nil { // a product box holds its own key and checks it
		l.Say(WaitingForKey)
		return false, nil
	}
	r, err := l.request(c, base, c.Tries()+1)
	if err != nil {
		return false, err
	}
	if err := os.Remove(l.resultPath(r)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	if err := l.mark(r); err != nil {
		return false, err
	}
	if err := l.gh.PostStatus(ctx, r.Head, landing.StatusContext, "pending", pendingText(r), l.commitURL(base)); err != nil {
		return false, err
	}
	if l.Box != nil {
		return true, l.ask(ctx, r)
	}
	_, err = l.Jobs.Start(ctx, r.Job, l.Kind)
	var refused Refused
	var unknown Unknown
	var silent NoAnswer
	switch {
	case err == nil:
	case errors.As(err, &refused), errors.As(err, &unknown):
		return true, l.finish(ctx, r, stopped("The job did not start: "+err.Error(), r.Target, "stopped"))
	case errors.As(err, &silent):
		l.Say(fmt.Sprintf("No answer starting %s: %v", r.Job, err))
	default:
		return true, err
	}
	return true, nil
}

// collect reads a request that occupies the slot and posts its result when the job has ended. It says whether a
// request occupied the slot this pass, even when read and cleared.
func (l *Loop) collect(ctx context.Context) (bool, error) {
	r, ok, err := landing.ReadRequest(l.Dir)
	if err != nil {
		return true, err
	}
	if !ok {
		return false, nil
	}
	history, err := l.statuses(ctx, r.Head)
	if err != nil {
		return true, err
	}
	counted := -1
	for i, s := range history {
		if base, try, ok := l.pendingKey(s); s.State == "pending" && ok && base == r.Base && try == r.Try {
			counted = i
			break
		}
	}
	if counted < 0 {
		// A status read can lag a successful post. Do not discard a job the service knows.
		_, err := l.Jobs.Get(ctx, r.Job)
		var unknown Unknown
		var silent NoAnswer
		switch {
		case errors.As(err, &unknown):
			return true, l.clear(r)
		case err != nil && !errors.As(err, &silent):
			return true, err
		}
		return true, nil
	}
	if counted > 0 {
		if history[0].State == "pending" {
			return true, errors.New("the newest pending status does not match the PR test request")
		}
		return true, l.clear(r)
	}
	if l.Box != nil {
		return true, l.collectBox(ctx, r)
	}
	result, ok, err := l.readJob(ctx, r)
	if err != nil || !ok {
		return true, err
	}
	return true, l.finish(ctx, r, result)
}

// recover is a pending status with no request file (a replacement box): the status's text and link still name the job.
func (l *Loop) recover(ctx context.Context, c queue.Candidate) error {
	base, try, ok := l.pendingKey(c.Statuses[0])
	if !ok {
		return errors.New("the pending PR test status does not name its base and try")
	}
	r, err := l.request(c, base, try)
	if err != nil {
		return err
	}
	if err := l.mark(r); err != nil {
		return err
	}
	_, err = l.collect(ctx)
	return err
}

// pendingKey is the base and try a pending status names. The short form of a base needs the status's link to the full
// commit to be this repository's.
func (l *Loop) pendingKey(s githubapp.Status) (base string, try int, ok bool) {
	m := pending.FindStringSubmatch(s.Description)
	if m == nil {
		return "", 0, false
	}
	try, _ = strconv.Atoi(m[2])
	if sha40.MatchString(m[1]) { // a pending status from before commit links
		return m[1], try, true
	}
	base = s.TargetURL[strings.LastIndex(s.TargetURL, "/")+1:]
	if sha40.MatchString(base) && strings.HasPrefix(base, m[1]) && s.TargetURL == l.commitURL(base) {
		return base, try, true
	}
	return "", 0, false
}

// readJob is the job's result once it ended; false while it runs or the service cannot be asked. A job that ended
// without a result that matches its exit code is a stopped one: only the job's own result counts.
func (l *Loop) readJob(ctx context.Context, r landing.Request) (queue.Result, bool, error) {
	run, err := l.Jobs.Get(ctx, r.Job)
	var unknown Unknown
	var silent NoAnswer
	switch {
	case errors.As(err, &unknown):
		return stopped(err.Error(), r.Target, "stopped"), true, nil
	case errors.As(err, &silent):
		return queue.Result{}, false, nil
	case err != nil:
		return queue.Result{}, false, err
	}
	if run.State == "running" {
		return queue.Result{}, false, nil
	}
	if run.State != "ended" || run.ID != r.Job || run.Kind != l.Kind {
		return stopped(strings.TrimRight(fmt.Sprintf("The test job %s: %s", run.State, run.Error), ": "), r.Target, "stopped"), true, nil
	}
	if data, err := os.ReadFile(l.resultPath(r)); err == nil {
		if result, err := queue.ParseResult(data); err == nil && result.ExitStatus != nil && run.ExitCode != nil && *result.ExitStatus == *run.ExitCode {
			return result, true, nil
		}
	}
	return stopped("The test job ended without a matching result", r.Target, "stopped"), true, nil
}

// stopped is the result of a job that gave none.
func stopped(message, target, outcome string) queue.Result {
	exit := landing.ExitStopped
	return queue.Result{Outcome: outcome, ExitStatus: &exit, Message: message, Kind: poolKind, Target: target,
		FailedTests: []string{}, FlakyAccepted: []string{}, FlakyExpired: []queue.Expired{}, RerunPassed: []string{}, RerunFailed: []string{}}
}

// finish posts a result: the comment, then the status, then the files go. A restart in between finds the comment by
// its trailer and posts nothing twice, and a result's files stay until both are posted.
func (l *Loop) finish(ctx context.Context, r landing.Request, result queue.Result) error {
	state, reason := queue.ResultStatus(result, r.Head, r.Base)
	result.ApprovedHead, result.TestStatus = &r.Head, state
	url, err := l.comment(ctx, r.PR, queue.ResultComment(result, queue.Prior{}, l.Facts.Markers, l.Facts.Target), r.Job)
	if err != nil {
		return err
	}
	if err := l.gh.PostStatus(ctx, r.Head, landing.StatusContext, state, reason, url); err != nil {
		return err
	}
	return l.clear(r)
}

func (l *Loop) clear(r landing.Request) error {
	for _, path := range []string{l.requestPath(), l.resultPath(r)} {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// comment posts the body once for the marker: the landing bot's comment that ends with the marker's trailer is the post.
func (l *Loop) comment(ctx context.Context, number int, body, marker string) (string, error) {
	trailer := fmt.Sprintf("<!-- %s: %s -->", l.Facts.Markers.HeadResult, marker)
	comments, err := l.gh.ListComments(ctx, number)
	if err != nil {
		return "", err
	}
	for _, c := range comments {
		if c.Login == l.Facts.Markers.LandingBot && strings.HasSuffix(c.Body, trailer) {
			return c.URL, nil
		}
	}
	return l.gh.PostCommentAt(ctx, number, body+"\n\n"+trailer)
}

// update brings the candidate's branch up to date with the target; a refusal is a status and a comment, not a failure of the pass.
func (l *Loop) update(ctx context.Context, c queue.Candidate) error {
	number, head := c.PR.Number, c.PR.Head.SHA
	err := l.updater.UpdateBranch(ctx, number, head)
	if err == nil {
		return nil
	}
	code := 0
	var api *githubapp.APIError
	if errors.As(err, &api) {
		code = api.Status
	}
	conflicted := (code == 409 || code == 422) && l.conflicted(ctx, number, head)
	state, reason := queue.UpdateStatus(code, conflicted)
	var previous int64
	if len(c.Statuses) > 0 {
		previous = c.Statuses[0].ID
	}
	outcome := "update_error"
	if conflicted {
		outcome = "merge_conflict"
	}
	body := queue.ResultComment(queue.Result{Outcome: outcome, Message: reason + ": " + err.Error(), ApprovedHead: &head, TestStatus: state},
		queue.Prior{}, l.Facts.Markers, l.Facts.Target)
	url, err := l.comment(ctx, number, body, fmt.Sprintf("update-%s-%d", head, previous))
	if err != nil {
		return err
	}
	return l.gh.PostStatus(ctx, head, landing.StatusContext, state, reason, url)
}

func (l *Loop) conflicted(ctx context.Context, number int, head string) bool {
	current, err := l.gh.Pull(ctx, number)
	return err == nil && current.Head.SHA == head && current.Mergeable != nil && !*current.Mergeable
}

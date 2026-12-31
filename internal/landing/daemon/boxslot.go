package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/jobs"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/boxjob"
	"github.com/efi0ng/efiongs-fomo/internal/landing/queue"
)

// The slot's job on the project's product box. The request travels as the start's arguments, the box's stage words are written into the note here, and the record is read from the log store. A box that
// cannot run the test yet (another release, its clone held, no answer) is waited for: the pending status stays, so no
// try is used and nothing is posted, the note holds the slot, and the test is asked again with a new job id, later each
// time. Whatever the box says is untrusted data.

// ProductBox is what a loop needs of the box its project's test runs on.
type ProductBox struct {
	Jobs      *BoxJobs
	Records   Records
	LogPrefix string // the project's place in the log store, where the run's record is copied for those who read history
	// Release is the Factory release this daemon runs, which the box must run too; "" when it has none noted.
	Release func() string
	// Commits are a pull request's own commits, which say its head's first parent.
	Commits func(ctx context.Context, number int) ([]githubapp.Commit, error)
	// Passes notes what an accepted record shows of the trees that passed; nil notes nothing.
	Passes Passes
}

// Passes is the record of the trees whose whole suite passed (a passes.Log).
type Passes interface {
	Test(ctx context.Context, req landing.Request, record []byte) error
	Suite(ctx context.Context, record []byte) error
}

// Records is what the daemon reads and writes of the log store for a box's run: a landing.Cistore.
type Records interface {
	Get(ctx context.Context, key string) (text string, ok bool, err error)
	Put(ctx context.Context, key, text string) error
}

// A wait's first retry is after firstWait and each next one twice later, up to lastWait.
const (
	firstWait = time.Minute
	lastWait  = 4 * time.Minute
)

const (
	waitingWords  = "waiting for the product box: " // the Monitor adds its minutes to a stage that starts "waiting for "
	noAnswerWords = "it does not answer"
)

// note is the request file as the daemon wrote it, ok false when there is none.
func (l *Loop) note() (n requestFile, ok bool) {
	data, err := os.ReadFile(l.requestPath())
	return n, err == nil && json.Unmarshal(data, &n) == nil
}

// waiting says the slot holds a test that runs nowhere yet, so it keeps back neither a stop nor an update.
func (l *Loop) waiting() bool {
	n, ok := l.note()
	return ok && n.RetryAt != ""
}

// hear writes the box's newest stage words into the note and gives the end it has heard of the slot's job.
func (l *Loop) hear() *boxjob.End {
	n, ok := l.note()
	if !ok {
		return nil
	}
	stage, end := l.Box.Jobs.Heard(n.Job)
	if stage != nil {
		percent := -1
		if stage.Percent != nil {
			percent = *stage.Percent
		}
		landing.WriteStage(l.requestPath(), landing.StageState{Stage: stage.Stage, Started: stage.Started, Percent: percent})
	}
	return end
}

// boxRequest is the request with what the box cannot read for itself. A head whose parent cannot be read is sent with
// none: its test then runs every check.
func (l *Loop) boxRequest(ctx context.Context, r landing.Request) boxjob.Request {
	req := boxjob.Request{Request: r, Release: l.Box.Release(), Started: l.Now().UTC().Truncate(time.Second)}
	parent, err := l.firstParent(ctx, r)
	if err == nil && parent != "" {
		var history []githubapp.Status
		if history, err = l.gh.Statuses(ctx, parent); err == nil {
			if base, ok := landing.TestedBase(history, l.Facts.Markers.LandingBot); ok {
				req.Parent, req.ParentPassed = parent, base
			}
		}
	}
	if err != nil {
		l.Say(fmt.Sprintf("PR #%d: what its head's parent passed cannot be read, so every check runs: %v", r.PR, err))
	}
	return req
}

func (l *Loop) firstParent(ctx context.Context, r landing.Request) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, CallLimit)
	defer cancel()
	commits, err := l.Box.Commits(ctx, r.PR)
	for _, c := range commits {
		if c.SHA == r.Head && len(c.Parents) > 0 && sha40.MatchString(c.Parents[0]) {
			return c.Parents[0], nil
		}
	}
	return "", err
}

// ask starts the request's job on the product box.
func (l *Loop) ask(ctx context.Context, r landing.Request) error {
	_, err := l.Jobs.Start(ctx, r.Job, l.Kind, l.boxRequest(ctx, r).Args()...)
	var refused Refused
	var unknown Unknown
	var silent NoAnswer
	switch {
	case err == nil:
		return nil
	case errors.As(err, &silent): // it may have started: the next pass asks for this id before any new one
		l.Say(fmt.Sprintf("No answer starting %s: %v", r.Job, err))
		return l.wait(r, noAnswerWords, "")
	case errors.As(err, &refused) && strings.Contains(refused.Reason, jobs.ArgumentNotAllowed):
		return l.behind(ctx, r, "it runs an older Factory release")
	case errors.As(err, &refused), errors.As(err, &unknown):
		return l.finish(ctx, r, stopped("The job did not start: "+err.Error(), r.Target, "stopped"))
	}
	return err
}

// behind waits because the box and the daemon run different releases, and does what can end that: it asks the box for its
// update and makes the daemon's look for a release due. Neither changes the wait.
func (l *Loop) behind(ctx context.Context, r landing.Request, why string) error {
	if l.Hooks.LookForRelease != nil {
		l.Hooks.LookForRelease()
	}
	done := ""
	if l.Hooks.UpdateBox != nil {
		if err := l.Hooks.UpdateBox(ctx); err != nil {
			l.Say(fmt.Sprintf("PR #%d: the product box could not be asked for its update: %v", r.PR, err))
		} else {
			done = "; its update was asked for"
		}
	}
	return l.wait(r, why, done)
}

// wait keeps the slot for a later try and says why, in the note and the log, which also says what was done about it.
// The words' clock runs while they stay.
func (l *Loop) wait(r landing.Request, why, done string) error {
	n, ok := l.note()
	if !ok {
		return errors.New("the slot's note cannot be read")
	}
	n.Waits++
	delay := min(firstWait<<min(n.Waits-1, 8), lastWait)
	n.RetryAt = isoformat(l.Now().Add(delay))
	if words := waitingWords + why; n.Stage != words {
		n.Stage, n.StageStarted = words, isoformat(l.Now())
	}
	l.Say(fmt.Sprintf("PR #%d waits for the product box, %s%s; it is asked again in %s", r.PR, why, done, delay))
	return l.writeNote(n)
}

// collectBox reads the slot's job from the product box and posts its result once it has run. A job the box has no record
// of, or one that ran nothing, is waited for and asked again.
func (l *Loop) collectBox(ctx context.Context, r landing.Request) error {
	n, ok := l.note()
	if !ok {
		return errors.New("the slot's note cannot be read")
	}
	waiting := n.RetryAt != ""
	run, err := l.Jobs.Get(ctx, r.Job)
	if err == nil && waiting && run.State == "running" { // it did start: noted before the job's words are written into the note
		n.RetryAt = ""
		if err := l.writeNote(n); err != nil {
			return err
		}
	}
	end := l.hear() // after the answer: what the job said before it ended has arrived with it
	var unknown Unknown
	var silent NoAnswer
	why, otherRelease := "", false
	switch {
	case errors.As(err, &silent):
		if waiting {
			return nil
		}
		return l.wait(r, noAnswerWords, "")
	case errors.As(err, &unknown):
		why = "it has no record of the job"
	case err != nil:
		return err
	case run.State == "running":
		return nil
	case run.State != "ended" || run.ID != r.Job || run.Kind != l.Kind:
		return l.finish(ctx, r, stopped(strings.TrimRight(fmt.Sprintf("The test job %s: %s", run.State, run.Error), ": "), r.Target, "stopped"))
	case waitWhy(run, end) != "":
		why, otherRelease = waitWhy(run, end), end != nil && end.Wait == boxjob.OtherRelease
	default:
		result, err := l.boxResult(ctx, r, run, end)
		if err != nil {
			return err
		}
		return l.finish(ctx, r, result)
	}
	// A test can already wait when its job's word of another release is first heard, its start's answer lost: a wait that
	// has not this one's words has not acted on it.
	if otherRelease && (!waiting || n.Stage != waitingWords+why) {
		return l.behind(ctx, r, why)
	}
	if !waiting {
		return l.wait(r, why, "")
	}
	return l.retry(ctx, n, r)
}

// waitWhy is why a product box's ended job ran nothing and is waited for, "" when it ran.
func waitWhy(run Job, end *boxjob.End) string {
	switch {
	case end != nil && end.Wait == boxjob.OtherRelease:
		return "it runs another Factory release"
	case end != nil && end.Wait == boxjob.CloneBusy:
		return "another job holds its clone"
	case run.ExitCode != nil && *run.ExitCode == boxjob.ExitWait:
		return "it could not run the job yet"
	}
	return ""
}

// retry asks for the test again once its time has come, under a new job id: the service gives an id it knows its old
// record back. Nothing is asked while a job of this kind runs there.
func (l *Loop) retry(ctx context.Context, n requestFile, r landing.Request) error {
	if at, err := time.Parse(time.RFC3339Nano, n.RetryAt); l.Stopping() || (err == nil && l.Now().Before(at)) {
		return nil
	}
	pr, err := l.gh.Pull(ctx, r.PR)
	if err != nil {
		return err
	}
	if pr.State != "open" || pr.Head.SHA != r.Head || pr.Base.Ref != r.Target {
		l.Say(fmt.Sprintf("PR #%d moved on while its test waited, so the wait ends", r.PR))
		return l.clear()
	}
	release, holding := l.hold()
	if holding {
		return nil
	}
	defer release()
	running, err := l.Jobs.Running(ctx)
	var silent NoAnswer
	if errors.As(err, &silent) {
		return nil
	} else if err != nil {
		return err
	}
	for _, j := range running {
		if j.Kind != l.Kind {
			continue
		}
		if req, err := boxjob.ParseArgs(j.Args); err == nil && req.Head == r.Head && req.Base == r.Base { // ours, under an id this note lost
			n.Job, n.RetryAt = j.ID, ""
			return l.writeNote(n)
		}
		return nil
	}
	r.Job = fmt.Sprintf("pr-test-%s-%d-w%d", r.Head, r.Try, n.Waits)
	n.Request, n.RetryAt = r, ""
	if err := l.writeNote(n); err != nil {
		return err
	}
	return l.ask(ctx, r)
}

// boxResult is the result of a job that ran: what its end carries when the run never started or its record was not
// saved, else the record in the run's folder of the log store. A missed end leaves the run id to the job service's
// record of the arguments. Only a document that matches the job's exit status counts, the job's own word of how it ended.
func (l *Loop) boxResult(ctx context.Context, r landing.Request, run Job, end *boxjob.End) (queue.Result, error) {
	var runID string
	var data []byte
	if end != nil {
		runID, data = end.RunID, end.Result
	}
	if runID == "" {
		if req, err := boxjob.ParseArgs(run.Args); err == nil {
			runID = req.RunID()
		}
	}
	if data == nil && runID != "" {
		text, found, err := l.Box.Records.Get(ctx, boxjob.RecordKey(runID))
		if err != nil {
			return queue.Result{}, fmt.Errorf("the record of %s cannot be read: %w", r.Job, err)
		}
		if found {
			data = []byte(text)
		}
	}
	unmatched := stopped("The test job ended without a matching result", r.Target, "stopped")
	if boxjob.CheckResult(data) != nil {
		return unmatched, nil
	}
	result, err := queue.ParseResult(data)
	if err != nil || result.ExitStatus == nil || run.ExitCode == nil || *result.ExitStatus != *run.ExitCode {
		return unmatched, nil
	}
	if result.RunID != nil && runID != "" { // under the id it was read by, never one the document chooses
		if err := l.Box.Records.Put(ctx, landing.RecordKey(l.Box.LogPrefix, runID, false), string(data)); err != nil {
			l.Say(fmt.Sprintf("the record of %s could not be copied for the history: %v", r.Job, err))
		}
		if l.Box.Passes != nil {
			if err := l.Box.Passes.Test(ctx, r, data); err != nil {
				l.Say(fmt.Sprintf("what %s shows of a full pass could not be noted, so a release may need one more full run: %v", r.Job, err))
			}
		}
	}
	return result, nil
}

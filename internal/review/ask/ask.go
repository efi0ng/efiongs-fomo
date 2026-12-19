// Package ask is a review asked of the answering service on a pull request, for a machine with no pool login: it posts
// one request (the plan key and the head), waits for the service's answers, and on a result reads the record from the
// CI bucket with the machine's read key. It runs nothing of the review and holds no key but the read key's.
package ask

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/review/prmarker"
)

// Exit statuses. 1 is every end where a pod may have been paid; 3 only where nothing was.
const (
	ExitRan     = 0 // a result, with its record kept
	ExitFailed  = 1 // "not run" after "started", no answer in time, or a record that could not be read
	ExitUsage   = 2
	ExitRefused = 3 // refused, "not run" before "started", or never started
)

// The waits: the start window runs from the request, the answer window from "started".
const (
	StartWithin  = 30 * time.Minute
	AnswerWithin = 90 * time.Minute
	PollEvery    = time.Minute
)

// Clock is the time the waits run on.
type Clock interface {
	Now() time.Time
	After(d time.Duration) <-chan time.Time
}

// Deps are the pull request, the bucket, the clock and where lines are said.
type Deps struct {
	PR    prmarker.PR
	Store Store
	Clock Clock
	Say   func(line string)
}

// Job is one ask. Head is a full commit id.
type Job struct {
	Marker      prmarker.Marker
	PR          int
	Plan, Head  string
	ConfigFile  string // for the command that fetches a record again
	ResultPath  string // where the result goes; a head whose result exists is not asked again
	RecordDir   string // the record goes to <RecordDir>/<run id>/
	StorePrefix string
}

// Run asks and waits; the exit status says how it ended.
func Run(ctx context.Context, d Deps, j Job) int {
	if _, err := os.Stat(j.ResultPath); err == nil {
		return d.refused(fmt.Sprintf("%s already exists: a paid run is not repeated for a head", j.ResultPath))
	}
	comments, err := d.PR.ListComments(ctx, j.PR)
	if err != nil {
		return d.refused(fmt.Sprintf("the comments of PR #%d cannot be read, so a paid run for this head cannot be ruled out: %v", j.PR, err))
	}
	if why := used(comments, j); why != "" {
		return d.refused(why)
	}
	since, at, taken, code := d.request(ctx, j, comments)
	if code >= 0 {
		return code
	}
	return d.wait(ctx, j, since, at, taken)
}

// used is why the head is not asked for again: its run or its start is on the PR.
func used(comments []githubapp.Comment, j Job) string {
	a := j.Marker.Answered(comments, j.Head)
	switch {
	case a.Cost != nil:
		return fmt.Sprintf("PR #%d already has a result for this head (run %s): a paid run is not repeated for a head. Its record: review ask --fetch %s --config %s --result FILE",
			j.PR, a.Cost.RunID, a.Cost.RunID, j.ConfigFile)
	case a.Started:
		return fmt.Sprintf("PR #%d says this head's review was started: a paid run is not repeated for a head", j.PR)
	}
	return ""
}

// request takes up the request standing for the head (one this command posted before and nobody answered), else posts
// one. since is where its answers start in the comments, at when its start window began, taken the comment id of the
// request taken up (0 for one just posted: wait pins it once it shows); code is -1 to go on.
func (d Deps) request(ctx context.Context, j Job, comments []githubapp.Comment) (since int, at time.Time, taken int64, code int) {
	if i, ok := j.Marker.LastRequest(comments, j.Head); ok && !j.Marker.AnsweredRequest(comments[i+1:], j.Head, comments[i].ID).NotRun {
		at = comments[i].CreatedAt
		if at.IsZero() {
			at = d.Clock.Now()
		}
		d.Say(fmt.Sprintf("review: waiting on the request already on PR #%d for %s", j.PR, j.Head[:7]))
		return i + 1, at, comments[i].ID, -1
	}
	if err := d.PR.PostComment(ctx, j.PR, j.Marker.RequestText(j.Plan, j.Head)); err != nil {
		return 0, at, 0, d.refused(fmt.Sprintf("the request could not be posted on PR #%d: %v", j.PR, err))
	}
	d.Say(fmt.Sprintf("review: asked on PR #%d for %s; the answering service replies there; a Ctrl+C leaves the request standing", j.PR, j.Head[:7]))
	return len(comments), d.Clock.Now(), 0, -1
}

// wait polls the comments after since for the answer to the request pinned: its own, whatever newer requests of the head
// come, so another command's refusal is not taken for this one's. A request just posted is pinned when it first shows.
func (d Deps) wait(ctx context.Context, j Job, since int, at time.Time, pinned int64) int {
	var started bool
	var startedAt time.Time
	unreachable := false
	for {
		comments, err := d.PR.ListComments(ctx, j.PR)
		switch {
		case err != nil:
			if !unreachable {
				d.Say("review: GitHub did not answer; trying again")
			}
			unreachable = true
		default:
			unreachable = false
			after := comments[min(since, len(comments)):]
			if pinned == 0 {
				if i, ok := j.Marker.FirstRequest(after, j.Head); ok {
					pinned = after[i].ID
				}
			}
			a := j.Marker.AnsweredRequest(after, j.Head, pinned)
			if a.Started && !started {
				started, startedAt = true, a.StartedAt
				if startedAt.IsZero() {
					startedAt = d.Clock.Now()
				}
				d.Say("review: started")
			}
			switch {
			case a.Cost != nil:
				d.Say("review: answered")
				return d.answered(ctx, j, *a.Cost)
			case a.NotRun && started:
				return d.failed(orNone(a.Reason))
			case a.NotRun:
				return d.refused(orNone(a.Reason))
			}
		}
		now := d.Clock.Now()
		switch {
		case started && now.Sub(startedAt) > AnswerWithin:
			return d.failed(fmt.Sprintf("no answer within 90 minutes of the start; a pod may have been paid; the request stays on PR #%d", j.PR))
		case !started && now.Sub(at) > StartWithin:
			return d.refused(fmt.Sprintf("not started within 30 minutes; the request stays on PR #%d", j.PR))
		}
		select {
		case <-ctx.Done():
			if started {
				return d.failed(fmt.Sprintf("interrupted; the review was started and the request stays on PR #%d", j.PR))
			}
			return d.refused(fmt.Sprintf("interrupted; the request stays on PR #%d, and the same command waits on it", j.PR))
		case <-d.Clock.After(PollEvery):
		}
	}
}

// answered is the end of a run that leased a pod: a result with its record, or a run that did not run.
func (d Deps) answered(ctx context.Context, j Job, cost prmarker.Cost) int {
	if !cost.Ran {
		return d.failed(fmt.Sprintf("the run %s did not finish; a pod was paid, and the PR comment has its cost", cost.RunID))
	}
	res, err := Fetch(ctx, d.Store, j.StorePrefix, cost.RunID, j.RecordDir, j.ResultPath)
	if err != nil {
		return d.failed(fmt.Sprintf("the review ran (run %s) but its record is not here: %v. Fetch it again with: review ask --fetch %s --config %s --result %s",
			cost.RunID, err, cost.RunID, j.ConfigFile, j.ResultPath))
	}
	d.Say(res.Summary())
	d.Say("review: result in " + j.ResultPath + ", record " + filepath.Join(j.RecordDir, cost.RunID))
	return ExitRan
}

func (d Deps) refused(why string) int {
	d.Say("review: not run (" + why + ")")
	return ExitRefused
}

func (d Deps) failed(why string) int {
	d.Say("review: not run (" + why + ")")
	return ExitFailed
}

func orNone(reason string) string {
	if reason == "" {
		return "the answering service gave no reason"
	}
	return reason
}

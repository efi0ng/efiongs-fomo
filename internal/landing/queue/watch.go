package queue

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
)

// Exit codes of a pull request watch: one line is printed and one of these is returned.
const (
	ExitLanded    = 0 // merged
	ExitNotLanded = 1 // closed, or the tests failed
	ExitWaiting   = 2 // still waiting when the time ran out, or the tests passed and the owner has not approved
	ExitStopped   = 3 // the watch cannot tell: an error that waiting will not change, or a bad reply
)

// The watch's clocks: how often it asks, how long a test has to start, how long it has to finish once pending, and how
// long it keeps asking through an error of GitHub's.
const (
	PollEvery = 60 * time.Second
	StartWait = 30 * time.Minute
	RunWait   = time.Hour
	APIGrace  = 5 * time.Minute
)

// farFuture is the cap of a watch with none.
var farFuture = time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)

// Source is what a watch reads: a pull request and the statuses of a commit.
type Source interface {
	Pull(ctx context.Context, number int) (githubapp.Pull, error)
	Statuses(ctx context.Context, sha string) ([]githubapp.Status, error)
}

// Watcher watches one pull request's current head for its test result. It does not wait for the owner's approval.
type Watcher struct {
	Source Source
	Bot    string // the landing bot: only its statuses count
	Now    func() time.Time
	Sleep  func(ctx context.Context, d time.Duration)
	// SetIdle, when set, is told true while the watch only waits for a test to start, and false while one runs and
	// when the watch ends.
	SetIdle func(idle bool)
}

// Verdict is the one line a watch prints and the status it exits with.
type Verdict struct {
	Code int
	Line string
}

// malformed is a reply that is not what the watch reads; waiting does not change it.
type malformed struct{ what string }

func (m malformed) Error() string { return m.what }

func (w Watcher) idle(idle bool) {
	if w.SetIdle != nil {
		w.SetIdle(idle)
	}
}

func earliest(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}

// permanent says the error is a 4xx that waiting will not change (not a timeout, a rate limit or a busy GitHub).
func permanent(err error) bool {
	var api *githubapp.APIError
	if !errors.As(err, &api) || api.Status < 400 || api.Status >= 500 || api.Status == 408 || api.Status == 429 {
		return false
	}
	return !(api.Status == 403 && strings.Contains(strings.ToLower(api.Message), "rate limit"))
}

func closedResult(pr githubapp.Pull) (Verdict, bool) {
	if pr.Merged() {
		return Verdict{ExitLanded, "landed " + pr.MergeCommitSHA}, true
	}
	if pr.State == "closed" {
		return Verdict{ExitNotLanded, "closed"}, true
	}
	return Verdict{}, false
}

// statusResult is the result the landing bot's statuses of the head give, if they give one: none while a test is
// pending, or after an error of the test machinery that is about to be tried again.
func statusResult(pr githubapp.Pull, history []githubapp.Status) (Verdict, bool, error) {
	if len(history) == 0 {
		return Verdict{}, false, nil
	}
	latest := history[0]
	if latest.State == "pending" || (latest.State == "error" && Retry(Candidate{PR: pr, Statuses: history})) {
		return Verdict{}, false, nil
	}
	if latest.State == "success" {
		return Verdict{ExitWaiting, "still waiting: awaiting approval"}, true, nil
	}
	detail := latest.Description
	if detail == "" {
		detail = latest.State
	}
	if latest.TargetURL != "" {
		detail += " " + latest.TargetURL
	}
	switch latest.State {
	case "failure":
		return Verdict{ExitNotLanded, "not landed: " + detail}, true, nil
	case "error":
		return Verdict{ExitStopped, "pr_watch: STOPPED: " + detail}, true, nil
	}
	return Verdict{}, false, malformed{"unknown commit status: " + latest.State}
}

// observe reads the head's statuses: the new deadline and the result, if the statuses (or the time) give one.
func (w Watcher) observe(ctx context.Context, pr githubapp.Pull, startBy, limit time.Time) (time.Time, *Verdict, error) {
	rows, err := w.Source.Statuses(ctx, pr.Head.SHA)
	if err != nil {
		return time.Time{}, nil, err
	}
	history := OwnedStatuses(rows, w.Bot)
	var pending *githubapp.Status
	for i := range history {
		if history[i].State == "pending" {
			pending = &history[i]
			break
		}
	}
	w.idle(pending == nil)
	runBy := startBy
	if pending != nil {
		runBy = w.Now().Add(RunWait - w.Now().Sub(pending.CreatedAt))
	}
	deadline := earliest(limit, runBy)
	result, ok, err := statusResult(pr, history)
	if err != nil {
		return deadline, nil, err
	}
	if ok {
		return deadline, &result, nil
	}
	if !w.Now().Before(deadline) {
		waiting := "for tests to start"
		switch {
		case len(history) > 0 && history[0].State == "error":
			waiting = "for test retry"
		case pending != nil:
			waiting = "tests running"
		}
		return deadline, &Verdict{ExitWaiting, "still waiting: " + waiting}, nil
	}
	return deadline, nil, nil
}

// confirm checks a result against the pull request as it is now: the pull request can move while the status endpoint
// answers for the previous head, so a result for a head that is no longer the head is dropped.
func (w Watcher) confirm(ctx context.Context, number int, head string, result Verdict) (*Verdict, error) {
	current, err := w.Source.Pull(ctx, number)
	if err != nil {
		return nil, err
	}
	if closed, ok := closedResult(current); ok {
		return &closed, nil
	}
	if current.Head.SHA == head {
		return &result, nil
	}
	return nil, nil
}

// Watch prints no line itself: it ends on a result, after StartWait waiting for a test to start, or an hour from the
// pending status. timeout caps the whole wait (zero is a snapshot); nil is no cap.
func (w Watcher) Watch(ctx context.Context, number int, timeout *time.Duration) Verdict {
	defer w.idle(false)
	limit := farFuture
	if timeout != nil {
		limit = w.Now().Add(*timeout)
	}
	head, startBy := "", w.Now().Add(StartWait)
	deadline := earliest(limit, startBy)
	w.idle(true)
	for {
		if ctx.Err() != nil {
			return Verdict{ExitStopped, "pr_watch: STOPPED: interrupted"}
		}
		result, again, err := w.once(ctx, number, &head, &startBy, &deadline, limit)
		if err != nil {
			var bad malformed
			var api *githubapp.APIError
			switch {
			case errors.As(err, &bad):
				return Verdict{ExitStopped, "pr_watch: STOPPED: malformed reply (" + bad.what + ")"}
			case errors.As(err, &api) && api.Malformed:
				return Verdict{ExitStopped, "pr_watch: STOPPED: malformed reply (" + api.Message + ")"}
			case permanent(err) || !w.Now().Before(deadline.Add(APIGrace)):
				return Verdict{ExitStopped, "pr_watch: STOPPED: " + err.Error()}
			}
		} else if result != nil {
			return *result
		} else if again {
			continue
		}
		wait := PollEvery
		if remaining := deadline.Sub(w.Now()); remaining > 0 && remaining < PollEvery {
			wait = remaining
		}
		w.Sleep(ctx, wait)
	}
}

// once is one look: the pull request, then its head's statuses. again is true when a result was found but the pull
// request moved on, so it looks again at once.
func (w Watcher) once(ctx context.Context, number int, head *string, startBy, deadline *time.Time, limit time.Time) (result *Verdict, again bool, err error) {
	pr, err := w.Source.Pull(ctx, number)
	if err != nil {
		return nil, false, err
	}
	if closed, ok := closedResult(pr); ok {
		return &closed, false, nil
	}
	if pr.Head.SHA != *head {
		*head, *startBy = pr.Head.SHA, w.Now().Add(StartWait)
		*deadline = earliest(limit, *startBy)
		w.idle(true)
	}
	next, found, err := w.observe(ctx, pr, *startBy, limit)
	if err != nil {
		return nil, false, err
	}
	*deadline = next
	if found == nil {
		return nil, false, nil
	}
	confirmed, err := w.confirm(ctx, number, *head, *found)
	return confirmed, confirmed == nil && err == nil, err
}

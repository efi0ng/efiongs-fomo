package audit

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule/suite"
	"github.com/efi0ng/efiongs-fomo/internal/mapcaretaker"
)

// entry is a [[caretaker]] entry's loop over the rig's schedule: GitHub holds what the fake forge holds.
type entry struct {
	*rig
	reviews map[int][]githubapp.Review
	events  map[int][]githubapp.Event
	loop    *daemon.CaretakerLoop
}

const landingBot, projectOwner = "landing[bot]", "boss"

func newEntry(t *testing.T) *entry {
	e := &entry{rig: newRig(t), reviews: map[int][]githubapp.Review{}, events: map[int][]githubapp.Event{}}
	e.restartEntry()
	return e
}

func (e *entry) restartEntry() {
	e.restart()
	e.task.Suffix = " (widgets)"
	l := daemon.NewCaretakerLoop("acme/widgets", e, time.Second)
	l.Now = func() time.Time { return e.now }
	l.Say = func(line string) { e.said = append(e.said, line) }
	l.Sweeps = e.s.Tick
	l.Rules = daemon.CaretakerRules{Target: "main", Owner: projectOwner, Prefix: "wip/audit-", CannotLand: e.task.CannotLand,
		Limits: &daemon.AuditLanding{Records: e.task, GitHub: e, Target: "main", Now: func() time.Time { return e.now },
			Settings: mapcaretaker.Settings{BranchPrefix: "wip/audit-", CardDir: "docs/map", PrinciplesCard: "principles.md"}}}
	e.loop = l
}

func (e *entry) BotLogin(context.Context) (string, error)          { return landingBot, nil }
func (e *entry) BranchSHA(context.Context, string) (string, error) { return "main-head", nil }
func (e *entry) OpenPulls(context.Context) ([]githubapp.Pull, error) {
	var open []githubapp.Pull
	for _, p := range e.forge.pulls {
		var pr githubapp.Pull
		pr.Number, pr.State, pr.Head.SHA, pr.Head.Ref, pr.Head.Repo.FullName, pr.Base.Ref = p.Number, "open", p.Head, p.Branch, "acme/widgets", "main"
		open = append(open, pr)
	}
	return open, nil
}
func (e *entry) Pull(ctx context.Context, n int) (githubapp.Pull, error) {
	open, _ := e.OpenPulls(ctx)
	for _, p := range open {
		if p.Number == n {
			return p, nil
		}
	}
	return githubapp.Pull{}, fmt.Errorf("no open #%d", n)
}
func (e *entry) PullReviews(_ context.Context, n int) ([]githubapp.Review, error) {
	return e.reviews[n], nil
}
func (e *entry) PullEvents(_ context.Context, n int) ([]githubapp.Event, error) {
	return e.events[n], nil
}
func (e *entry) EnableAutoMerge(context.Context, string, string) error { return nil }
func (e *entry) Approve(_ context.Context, n int, head, _ string) error {
	e.review(n, landingBot, "APPROVED", head)
	return nil
}
func (e *entry) PullCommits(context.Context, int) ([]githubapp.Commit, error) {
	return []githubapp.Commit{{SHA: "abc123", Parents: []string{"0"}}}, nil
}
func (e *entry) PullFiles(context.Context, int) ([]githubapp.PullFile, error) {
	return []githubapp.PullFile{{Name: "docs/map/a.md", Status: "modified"}}, nil
}
func (e *entry) OnBranch(context.Context, string, string) (bool, error) { return true, nil }

func (e *entry) review(n int, login, state, head string) {
	r := githubapp.Review{ID: int64(len(e.reviews[n]) + 1), State: state, CommitID: head, SubmittedAt: e.now}
	r.User.Login = login
	e.reviews[n] = append(e.reviews[n], r)
}

func (e *entry) pass() {
	e.t.Helper()
	if err := e.loop.Pass(context.Background()); err != nil {
		e.t.Fatal(err)
	}
}

// card is day n's run: the schedule starts the job, the job opens pull request pr, and the passes after approve it.
func (e *entry) card(n, pr int) {
	e.t.Helper()
	e.at(n, 3, 0)
	e.pass()
	if _, going := e.jobs.jobs[jobID(n)]; !going {
		e.t.Fatalf("day %d: no job started (%v, said %v)", n, e.store.results(), e.said)
	}
	e.forge.pulls = []Pull{{Number: pr, Branch: "wip/audit-20261219", Head: "abc123"}}
	e.leave(Answer{Card: "a.md", CostUSD: ptr(0.5), Result: pass(pr)})
	j, zero := e.jobs.jobs[jobID(n)], 0
	j.State, j.ExitCode = "ended", &zero
	e.jobs.jobs[j.ID] = j
	e.now = e.now.Add(time.Minute)
	e.pass()
	if len(e.reviews[pr]) != 1 || e.reviews[pr][0].CommitID != "abc123" {
		e.t.Fatalf("day %d: reviews %v, want one approval (said %v)", n, e.reviews[pr], e.said)
	}
}

// wait passes d later, and once more when the schedule looks again.
func (e *entry) wait(d time.Duration) {
	e.t.Helper()
	e.now = e.now.Add(d)
	e.pass()
	e.now = e.now.Add(Recheck)
	e.pass()
}

func TestAnEntrysApprovedPullRequestStillOpenSixHoursLaterIsClosedAsAFailedRun(t *testing.T) {
	e := newEntry(t)
	e.card(1, 41)
	e.wait(5 * time.Hour)
	e.restartEntry() // the time is the review's: a restart does not start the six hours again
	if len(e.forge.closed) != 0 {
		t.Fatalf("closed after five hours: %v", e.forge.closed)
	}
	e.wait(time.Hour)
	if len(e.forge.closed) != 1 || !strings.Contains(e.forge.closed[0], "still open 6 hours after") {
		t.Fatalf("closed %v (said %v)", e.forge.closed, e.said)
	}
	if want := []string{"ok", "failed"}; !reflect.DeepEqual(e.store.results(), want) {
		t.Fatalf("records %v, want %v", e.store.results(), want)
	}
	e.card(2, 42)
	e.wait(6 * time.Hour)
	if got := e.tracker.titles(); !reflect.DeepEqual(got, []string{"Map caretaker stopped (widgets)"}) {
		t.Fatalf("filed %v after two such runs", got)
	}
}

func TestAPullRequestTheOwnerEverAskedToChangeIsNeverClosedForItsAge(t *testing.T) {
	for name, set := range map[string]func(e *entry){
		"standing": func(e *entry) { e.review(41, projectOwner, "CHANGES_REQUESTED", "abc123") },
		"withdrawn by an approval": func(e *entry) {
			e.review(41, projectOwner, "CHANGES_REQUESTED", "abc123")
			e.review(41, projectOwner, "APPROVED", "abc123")
		},
		"dismissed": func(e *entry) {
			e.review(41, projectOwner, "DISMISSED", "abc123")
			ev := githubapp.Event{Event: "review_dismissed"}
			ev.DismissedReview.ReviewID, ev.DismissedReview.State = 2, "changes_requested"
			e.events[41] = []githubapp.Event{ev}
		},
		// reported for its age, then asked and withdrawn, and the close reads the pull request before the loop does
		"asked between the report and the close": func(e *entry) {
			e.now = e.now.Add(6 * time.Hour)
			e.task.remoteAt = e.now
			e.pass()
			e.review(41, projectOwner, "CHANGES_REQUESTED", "abc123")
			e.review(41, projectOwner, "APPROVED", "abc123")
			e.forge.pulls[0].EverAsked = true
		},
		// reported for its age, then asked and withdrawn before the schedule acted on the report
		"asked after it was reported": func(e *entry) {
			e.now = e.now.Add(6 * time.Hour)
			e.task.remoteAt = e.now // the schedule's next read is ten minutes off
			e.pass()
			e.review(41, projectOwner, "CHANGES_REQUESTED", "abc123")
			e.pass()
			e.review(41, projectOwner, "APPROVED", "abc123")
		},
	} {
		e := newEntry(t)
		e.card(1, 41)
		set(e)
		e.wait(24 * time.Hour)
		e.wait(time.Hour)
		if len(e.forge.closed) != 0 {
			t.Errorf("%s: closed %v", name, e.forge.closed)
		}
	}
}

// Two repositories file into one team and both have a card a.md: each is stopped or skips it only by its own titles.
func TestAnEntrysIssuesStopAndSkipOnlyItsOwn(t *testing.T) {
	other := []suite.Issue{{Identifier: "X-1", Title: "Map caretaker stopped (gadgets)"}, {Identifier: "X-2", Title: "Map caretaker stopped"},
		{Identifier: "X-3", Title: "Map caretaker could not shorten a.md (gadgets)"}, {Identifier: "X-4", Title: "Map caretaker could not shorten a.md"}}
	e := newEntry(t)
	e.tracker.open = other
	e.card(1, 41)
	if got := e.jobs.args[0][1]; got != "a.md" {
		t.Fatalf("others' issues made it run %s", got)
	}
	mine := newEntry(t)
	mine.tracker.open = []suite.Issue{{Identifier: "X-5", Title: "Map caretaker could not shorten a.md (widgets)"}}
	mine.pass()
	if got := mine.jobs.args[0][1]; got != "b.md" {
		t.Fatalf("its own issue did not skip the card: it ran %s", got)
	}
	dropped := newEntry(t)
	dropped.at(1, 3, 0)
	dropped.pass()
	left := pass(41)
	left.Dropped = []string{"c.md"}
	dropped.finish(1, &Answer{Card: "a.md", Result: left})
	if got := dropped.tracker.titles(); !reflect.DeepEqual(got, []string{"Map caretaker could not shorten c.md (widgets)"}) {
		t.Fatalf("filed %v", got)
	}
}

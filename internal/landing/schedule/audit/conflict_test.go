package audit

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule"

	"github.com/efi0ng/efiongs-fomo/internal/landing/queue"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule/suite"
)

// noRerun leaves the card a.md with an open issue, so that a conflict's rerun does not start: these tests are about the
// record, the rerun has its own tests.
func noRerun(r *rig) {
	r.tracker.open = append(r.tracker.open, suite.Issue{Identifier: "FOMO-HELD", Title: shortenTitle + "a.md"})
}

// conflictAt is day n's audit whose pull request #40+n then conflicts, by either form.
func conflictAt(r *rig, n int, reported bool) {
	r.run(n, &Answer{Card: "a.md", CostUSD: ptr(0.5), Result: pass(40 + n)})
	conflicts(r, n, reported)
}

// conflicts is day n's pull request conflicting at 03:30, after its audit ended.
func conflicts(r *rig, n int, reported bool) {
	p := Pull{Number: 40 + n, Branch: "wip/audit-20261219", Head: "h", Mergeable: ptr(false)}
	if reported {
		p.Mergeable = nil
		r.task.CannotLand(p.Number, p.Head, queue.ConflictReason)
	}
	r.forge.pulls = []Pull{p}
	r.at(n, 3, 30)
	r.tick()
}

// Claim 1: a conflict, whether GitHub says it or the merge side reports the daemon's "Merge conflict" status, is closed and
// recorded conflict with its pull request, branch, head and card, once, also when the close fails and the daemon restarts.
func TestAConflictedPullRequestIsRecordedConflictOnceWhicheverWayItIsSeen(t *testing.T) {
	for name, reported := range map[string]bool{"GitHub marks it unmergeable": false, "the merge side reports Merge conflict": true} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			noRerun(r)
			r.forge.closeErr = errors.New("GitHub is down")
			conflictAt(r, 1, reported)
			r.forge.closeErr = nil
			r.restart()
			if reported {
				r.task.CannotLand(41, "h", queue.ConflictReason)
			}
			r.at(1, 3, 45)
			r.tick()
			recs := r.store.records()
			if want := []string{"ok", "conflict"}; !reflect.DeepEqual(r.store.results(), want) || len(r.forge.closed) != 1 {
				t.Fatalf("results %v, closed %q", r.store.results(), r.forge.closed)
			}
			c := recs[1]
			if c["pr"] != float64(41) || c["branch"] != "wip/audit-20261219" || c["head"] != "h" || c["card"] != "a.md" {
				t.Errorf("the conflict record %v", c)
			}
		})
	}
}

// Claim 2 (must catch: two conflicts stopped the caretaker): conflicts leave the failure count where it was, and their ok
// runs are not a good run that would reset it.
func TestConflictsDoNotCountTowardTheTwoFailuresThatStopTheCaretaker(t *testing.T) {
	r := newRig(t)
	noRerun(r)
	r.run(1, &Answer{Card: "a.md", CostUSD: ptr(0.5), Result: pass(41)})
	r.forge.pulls = []Pull{{Number: 41, Branch: "wip/audit-x", Head: "h"}}
	r.task.CannotLand(41, "h", "landing/tests failed")
	r.at(1, 3, 30)
	r.tick()
	conflictAt(r, 2, false)
	conflictAt(r, 3, true)
	if got := r.tracker.titles(); len(got) != 0 {
		t.Fatalf("filed %v after one failure and two conflicts (records %v)", got, r.store.results())
	}
	r.run(4, &Answer{Card: "a.md", CostUSD: ptr(0.5), Result: pass(44)})
	r.forge.pulls = []Pull{{Number: 44, Branch: "wip/audit-x", Head: "h"}}
	r.task.CannotLand(44, "h", "landing/tests failed")
	r.at(4, 3, 30)
	r.tick()
	if got := r.tracker.titles(); !reflect.DeepEqual(got, []string{"Map caretaker stopped"}) {
		t.Errorf("a second real failure filed %v", got)
	}
}

// Claim 3: runs whose pull requests all conflicted are no good run, so the "no good run" issue is filed on time; a run whose
// pull request did not conflict is one.
func TestARunWhosePullRequestConflictedIsNoGoodRun(t *testing.T) {
	r := newRig(t)
	noRerun(r)
	r.task.NoOKDays = 3
	for n := 1; n <= 3; n++ {
		conflictAt(r, n, n%2 == 0)
	}
	r.at(4, 3, 0)
	r.task.Look(context.Background(), r.now)
	if got := r.tracker.titles(); !reflect.DeepEqual(got, []string{"Map caretaker has had no good run for 3 days"}) {
		t.Fatalf("filed %v", got)
	}
	good := newRig(t)
	good.task.NoOKDays = 3
	for n := 1; n <= 3; n++ {
		good.run(n, &Answer{Card: "a.md", CostUSD: ptr(0.5), Result: pass(40 + n)})
	}
	good.at(4, 3, 0)
	good.task.Look(context.Background(), good.now)
	if got := good.tracker.titles(); len(got) != 0 {
		t.Errorf("good runs filed %v", got)
	}
}

// Claim 4 (must catch: an alarm that never fires): at the day's most (a run and its conflict, four times), the records of the
// configured days are all read, so that 15 days with no good run file the issue.
func TestTheNoGoodRunIssueIsFiledAtTheMostRunsADay(t *testing.T) {
	r := newRig(t)
	r.task.NoOKDays = 15
	for n := 1; n <= 15; n++ {
		for slot := range RerunsADay + 1 {
			at := day1.AddDate(0, 0, n-1).Add(time.Duration(slot) * time.Hour)
			pr := 40 + n*10 + slot
			put := func(at time.Time, result string, extra map[string]any) {
				if err := schedule.PutRecord(context.Background(), r.store, ".", "audit", schedule.NewRecord("audit", daemon.TaskAudit, 1, at, &at, result, extra)); err != nil {
					t.Fatal(err)
				}
			}
			put(at, resultOK, map[string]any{"pr": pr})
			put(at.Add(time.Minute), resultConflict, map[string]any{"pr": pr, "card": "a.md"})
		}
	}
	r.at(16, 3, 0)
	r.task.Look(context.Background(), r.now)
	if got := r.tracker.titles(); !reflect.DeepEqual(got, []string{"Map caretaker has had no good run for 15 days"}) {
		t.Fatalf("filed %v", got)
	}
}

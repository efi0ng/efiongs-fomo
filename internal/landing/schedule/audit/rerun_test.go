package audit

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule/suite"
)

// conflictOn is day 1's audit of a.md whose pull request #41 conflicts at 03:30; the same pass starts its rerun.
func conflictOn(t *testing.T) *rig {
	t.Helper()
	r := newRig(t)
	conflictAt(r, 1, false)
	r.now = r.now.Add(time.Second)
	r.tick() // the rerun's record must sort after the conflict's
	return r
}

// after is the day's time at 03:30 plus the minutes: the daemon's passes are at least ten minutes apart for the task's reads.
func (r *rig) after(minutes int) {
	r.now = day1.Add(30*time.Minute + time.Duration(minutes)*time.Minute)
	r.tick()
}

// Claim 1 (must catch: a rerun that never starts, or starts under the day's job id): the conflict's card runs again in the
// same pass, past the day's mark and period, with the pull request's number, under a job id and claim of its own.
func TestAConflictStartsItsCardAgainTheSameDayUnderItsOwnJobAndClaim(t *testing.T) {
	r := conflictOn(t)
	if want := []string{"audit-run-20261219", "audit-run-20261219-rerun-1"}; !reflect.DeepEqual(r.jobs.ids, want) {
		t.Fatalf("jobs %v, want %v (said %v)", r.jobs.ids, want, r.said)
	}
	if got := r.jobs.args[1]; len(got) != 3 || got[1] != "a.md" || got[2] != "41" {
		t.Errorf("the rerun's arguments %v, want the run id, a.md and 41", got)
	}
	if want := []string{"ok", "conflict", "running"}; !reflect.DeepEqual(r.store.results(), want) {
		t.Fatalf("results %v", r.store.results())
	}
	run := r.store.records()[2]
	if run["rerun"] != float64(41) || run["again"] != true || run["task"] != daemon.TaskAudit || run["job"] != "audit-run-20261219-rerun-1" {
		t.Errorf("the rerun's record %v", run)
	}
	claims := 0
	for key := range r.store.objects {
		if strings.HasPrefix(key, "sweep-days/audit/2026-12-19") {
			claims++
		}
	}
	if claims != 2 {
		t.Errorf("%d claims for the day, want the day's and the rerun's", claims)
	}
	r.after(1)
	r.after(30)
	if len(r.jobs.ids) != 2 {
		t.Errorf("the rerun running or ended started more: %v", r.jobs.ids)
	}
}

// Claim 2 (must catch: unbounded paid passes) and 3: three reruns a UTC day, whatever they end as (lost and refused count),
// counted from the records so a restarted daemon sees the same; no fourth starts.
func TestAtMostThreeRerunsStartADayWhateverTheyEndAsAndAfterARestart(t *testing.T) {
	r := conflictOn(t) // rerun 1 running
	delete(r.jobs.jobs, "audit-run-20261219-rerun-1")
	r.after(15) // lost: the conflict is still the newest with no run after it
	r.jobs.err = daemon.Refused{Reason: "no pod is free"}
	r.after(30) // rerun 2 turned away after its claim
	r.jobs.err = nil
	r.restart()
	r.after(45) // rerun 3, on a restarted daemon that counted from the records
	if want := []string{"audit-run-20261219", "audit-run-20261219-rerun-1", "audit-run-20261219-rerun-3"}; !reflect.DeepEqual(r.jobs.ids, want) {
		t.Fatalf("jobs %v, want %v (said %v)", r.jobs.ids, want, r.said)
	}
	delete(r.jobs.jobs, "audit-run-20261219-rerun-3")
	for n := 60; n <= 200; n += 20 {
		r.after(n)
		if n == 100 {
			r.restart()
		}
	}
	if len(r.jobs.ids) != 3 {
		t.Errorf("a fourth rerun started: %v (results %v)", r.jobs.ids, r.store.results())
	}
	if want := []string{"ok", "conflict", "lost", "refused", "lost"}; !reflect.DeepEqual(r.store.results(), want) {
		t.Errorf("results %v, want %v", r.store.results(), want)
	}
}

// Claim 3: a conflict not rerun the day it happened (an update held the projects) is due at once the next UTC day and is that
// day's run: the day's own job id and claim, and no rerun slot used.
func TestAConflictLeftOverIsTheNextDaysRunAndUsesNoSlot(t *testing.T) {
	r := newRig(t)
	r.run(1, &Answer{Card: "a.md", CostUSD: ptr(0.5), Result: pass(41)})
	r.s.Hold = func() (func(), bool) { return nil, true }
	conflicts(r, 1, false)
	r.after(15)
	if len(r.jobs.ids) != 1 {
		t.Fatalf("a rerun started under the update hold: %v", r.jobs.ids)
	}
	r.s.Hold = nil
	r.at(2, 3, 0)
	r.tick()
	if want := []string{"audit-run-20261219", "audit-run-20261220"}; !reflect.DeepEqual(r.jobs.ids, want) {
		t.Fatalf("jobs %v, want %v (said %v)", r.jobs.ids, want, r.said)
	}
	if got := r.jobs.args[1]; len(got) != 3 || got[1] != "a.md" || got[2] != "41" {
		t.Errorf("the day's run took the arguments %v", got)
	}
	if rec := r.store.records()[2]; rec["rerun"] != float64(41) || rec["again"] != nil {
		t.Errorf("the day's run record %v", rec)
	}
	if used := r.task.rerunsOn(r.now); used != 0 {
		t.Errorf("the day's run used %d rerun slots", used)
	}
}

// Claim 4: a stop issue, an open issue on the card, an open caretaker pull request and the update's hold each hold a rerun.
func TestAnyHoldKeepsARerunFromStarting(t *testing.T) {
	holds := map[string]func(r *rig){
		"a stop issue": func(r *rig) {
			r.tracker.open = append(r.tracker.open, suite.Issue{Identifier: "X", Title: stoppedTitle})
		},
		"an open issue on the card": func(r *rig) { noRerun(r) },
		"an open caretaker pull": func(r *rig) {
			r.forge.pulls = []Pull{{Number: 50, Branch: "wip/audit-other", Head: "o", Mergeable: ptr(true)}}
		},
		"the update holding projects": func(r *rig) { r.s.Hold = func() (func(), bool) { return nil, true } },
	}
	for name, hold := range holds {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			r.run(1, &Answer{Card: "a.md", CostUSD: ptr(0.5), Result: pass(41)})
			conflicts(r, 1, false)
			hold(r)
			r.after(15)
			if len(r.jobs.ids) != 1 {
				t.Errorf("a rerun started under %s: %v (said %v)", name, r.jobs.ids, r.said)
			}
		})
	}
}

// Claim 5 (must catch: a rerun that never starts): a rerun's claim left with no record (a crash between the claim and the
// record) is waited for, then passed over: the day's next rerun is claimed and starts.
func TestAClaimWithNoRecordDoesNotBlockTheRestOfTheDay(t *testing.T) {
	r := newRig(t)
	conflictAt(r, 1, false)
	conflict := r.now
	r.store.objects[schedule.ClaimKey("audit", "2026-12-19-rerun-"+schedule.RunID(conflict)+"-1.json")] = `{"sweep":"audit"}`
	r.after(1)
	r.after(14)
	if want := []string{"audit-run-20261219", "audit-run-20261219-rerun-2"}; !reflect.DeepEqual(r.jobs.ids, want) {
		t.Fatalf("jobs %v, want %v (said %v)", r.jobs.ids, want, r.said)
	}
}

// Claim 6 (must catch: an extra paid pass): on a UTC day with no attempt, a conflict carried over inside a multi-day period is
// that day's run: the day's job id, no rerun slot.
func TestAConflictInsideAMultiDayPeriodIsTheDaysRunNotAnExtraPass(t *testing.T) {
	r := newRig(t)
	r.days = 3
	r.restart()
	r.run(1, &Answer{Card: "a.md", CostUSD: ptr(0.5), Result: pass(41)})
	r.s.Hold = func() (func(), bool) { return nil, true }
	conflicts(r, 1, false)
	r.s.Hold = nil
	r.at(2, 3, 0)
	r.tick()
	if want := []string{"audit-run-20261219", "audit-run-20261220"}; !reflect.DeepEqual(r.jobs.ids, want) {
		t.Fatalf("jobs %v, want %v (said %v)", r.jobs.ids, want, r.said)
	}
	if used := r.task.rerunsOn(r.now); used != 0 {
		t.Errorf("the day's run used %d rerun slots", used)
	}
}

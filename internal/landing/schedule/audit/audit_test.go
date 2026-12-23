package audit

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule/suite"
	"github.com/efi0ng/efiongs-fomo/internal/mapcaretaker"
)

func failedAnswer(cause string) *Answer {
	return &Answer{Card: "a.md", CostUSD: ptr(0.8), Result: &mapcaretaker.Result{Status: mapcaretaker.StatusFailed, Cause: mapcaretaker.CauseChecks, Reason: cause}}
}

// Claim 1: each way an audit ends leaves its record, and the job is started with the run's id and the card.
func TestEachWayAnAuditEndsLeavesItsRecord(t *testing.T) {
	r := newRig(t)
	r.run(1, &Answer{Card: "a.md", CostUSD: ptr(0.75), Result: pass(41)})
	r.run(2, failedAnswer("a check fails"))
	r.run(3, &Answer{Card: "a.md", NoPod: "every pod is leased", CostUSD: ptr(0.0)})
	r.run(4, &Answer{Card: "a.md", Refused: "no model login"})
	r.at(5, 3, 0)
	r.tick() // day 5 starts, then the service forgets the job
	delete(r.jobs.jobs, jobID(5))
	r.tick()
	if want := []string{"ok", "failed", "refused", "refused", "lost"}; !reflect.DeepEqual(r.store.results(), want) {
		t.Fatalf("results %v, want %v (said %v)", r.store.results(), want, r.said)
	}
	recs := r.store.records()
	okWant := map[string]any{"sweep": "audit", "result": "ok", "cost_usd": 0.75, "link": "https://example.test/pull/1", "ref": "wip/audit-20261219",
		"branch": "wip/audit-20261219", "pr": float64(41), "head": "abc123", "card": "a.md", "cards": []any{"docs/map/a.md"},
		"reviewed": []any{"docs/map/a.md"}, "harness": "opencode", "model": "m", "model_usd": 0.3, "job": jobID(1), "period_days": float64(1)}
	for k, want := range okWant {
		if !reflect.DeepEqual(recs[0][k], want) {
			t.Errorf("ok record %s = %#v, want %#v", k, recs[0][k], want)
		}
	}
	if recs[1]["cause"] != "checks: a check fails" || recs[1]["cost_usd"] != 0.8 {
		t.Errorf("failed record %v", recs[1])
	}
	if recs[2]["reason"] != "no pod: every pod is leased" || recs[2]["cost_usd"] != 0.0 || recs[3]["reason"] != "no model login" {
		t.Errorf("refused records %v %v", recs[2], recs[3])
	}
	if got := r.jobs.args[0]; len(got) != 2 || got[0] != "20261219-030000" || got[1] != "a.md" {
		t.Errorf("the first job's arguments %v", got)
	}
}

// Claim 2 and 3: two paid failures file one issue and stop the audit, also after a restart; runs that prove nothing do not
// count; the count starts again once the issue is closed.
func TestTwoPaidFailuresFileOneIssueAndStopTheAuditUntilItCloses(t *testing.T) {
	r := newRig(t)
	r.run(1, failedAnswer("first"))
	r.at(2, 3, 0)
	r.tick() // day 2
	delete(r.jobs.jobs, jobID(2))
	r.tick() // lost: not counted
	r.run(3, &Answer{NoPod: "none free"})
	if len(r.tracker.created) != 0 {
		t.Fatalf("a failure and runs that prove nothing filed %v", r.tracker.titles())
	}
	r.run(4, failedAnswer("second"))
	if got := r.tracker.titles(); !reflect.DeepEqual(got, []string{"Map caretaker stopped"}) {
		t.Fatalf("filed %v, want the stop once", got)
	}
	text := r.tracker.created[0].Text
	for _, want := range []string{"failed 2 times in a row", "checks: first", "checks: second", "sweeps/audit/"} {
		if !strings.Contains(text, want) {
			t.Errorf("the issue's text lacks %q: %s", want, text)
		}
	}
	started := len(r.jobs.args)
	for _, restart := range []bool{false, true} {
		if restart {
			r.restart()
		}
		r.at(5, 3, 0)
		r.tick()
		r.tick()
		if len(r.jobs.args) != started || len(r.tracker.created) != 1 {
			t.Fatalf("restart %v: started %d jobs (was %d), filed %v", restart, len(r.jobs.args), started, r.tracker.titles())
		}
	}
	r.tracker.close("FOMO-A")
	r.at(5, 3, 15)
	r.tick()
	r.tick()
	if len(r.jobs.args) != started+1 {
		t.Fatalf("the closed issue did not let the audit go on: %v", r.said)
	}
	r.finish(5, failedAnswer("third"))
	r.at(5, 5, 0)
	r.tick()
	if len(r.tracker.created) != 1 {
		t.Errorf("one failure after the stop filed again: %v", r.tracker.titles())
	}
}

// Claim 4: an audit pull request that can merge or waits for the owner holds the next audit; one that cannot land is
// closed once with a comment and its branch, counts as a failed run, and one the merge side reports is closed too.
func TestAnAuditPullRequestThatCannotLandIsClosedOnceAndCountedBeforeTheNextAudit(t *testing.T) {
	r := newRig(t)
	r.forge.pulls = []Pull{
		{Number: 7, Branch: "wip/audit-a", Head: "h7", Mergeable: ptr(true)},
		{Number: 8, Branch: "wip/audit-b", Head: "h8", Mergeable: ptr(false), ChangesRequested: true},
		{Number: 9, Branch: "wip/audit-c", Head: "h9"},
	}
	r.at(1, 3, 0)
	r.tick()
	r.tick()
	if len(r.jobs.args) != 0 || len(r.forge.closed) != 0 {
		t.Fatalf("started %v, closed %v", r.jobs.args, r.forge.closed)
	}
	r.forge.pulls[0].Mergeable = ptr(false)
	r.task.CannotLand(9, "h9", "landing/tests failed")
	r.at(1, 3, 11)
	r.tick()
	want := []string{
		"#7 wip/audit-a: Closed: it conflicts with the target. Its card runs again.",
		"#9 wip/audit-c: Replaced by the next audit: it could not land (landing/tests failed).",
	}
	if !reflect.DeepEqual(r.forge.closed, want) {
		t.Fatalf("closed %q, want %q", r.forge.closed, want)
	}
	recs := r.store.records()
	if len(recs) != 2 || recs[0]["result"] != "conflict" || recs[0]["pr"] != float64(7) || recs[0]["head"] != "h7" || recs[1]["result"] != "failed" ||
		recs[0]["cause"] != "pull request #7 could not land: GitHub cannot merge it (a conflict)" {
		t.Fatalf("records %v", recs)
	}
	if len(r.tracker.titles()) != 0 { // one failed run and a conflict are not two failures in a row
		t.Errorf("filed %v", r.tracker.titles())
	}
	r.at(1, 3, 30)
	r.tick()
	r.tick()
	if len(r.forge.closed) != 2 || len(r.jobs.args) != 0 {
		t.Errorf("closed again or started while the owner's pull request waits: %q, %v", r.forge.closed, r.jobs.args)
	}
}

// Claim 5: a card an open issue of the audit names is left out of the choice, whichever of the two titles it has.
func TestACardWithAnOpenIssueIsSkipped(t *testing.T) {
	r := newRig(t)
	r.tracker.open = []suite.Issue{
		{Identifier: "FOMO-1", Title: "Map caretaker could not shorten docs/map/a.md"},
		{Identifier: "FOMO-2", Title: "Map caretaker left out its edit to docs/map/b.md: acceptance check failed"},
		{Identifier: "FOMO-3", Title: "Something else about c.md"},
	}
	r.cards.cards = []string{"a.md", "b.md", "c.md"}
	r.at(1, 3, 0)
	r.tick()
	if got := r.jobs.args; len(got) != 1 || got[0][1] != "c.md" {
		t.Fatalf("started %v, asked %v", got, r.cards.asked)
	}
	if want := []string{"a.md", "b.md"}; !reflect.DeepEqual(r.cards.asked[0], want) {
		t.Errorf("skipped %v, want %v", r.cards.asked[0], want)
	}
}

// Claim 6: GitHub and the tracker are read once in ten minutes, however many passes there are.
func TestGitHubAndTheTrackerAreReadAtMostEveryTenMinutes(t *testing.T) {
	r := newRig(t)
	r.forge.pulls = []Pull{{Number: 1, Branch: "wip/audit-a", Mergeable: ptr(true)}} // holds the audit: every pass looks, none starts
	for minute := 0; minute < 10; minute++ {
		r.at(1, 3, minute)
		r.tick()
		r.tick()
	}
	if r.forge.reads != 1 || r.tracker.opens != 1 {
		t.Fatalf("in ten minutes: %d reads of pull requests, %d of issues", r.forge.reads, r.tracker.opens)
	}
	r.at(1, 3, 10)
	r.tick()
	if r.forge.reads != 2 || r.tracker.opens != 2 {
		t.Errorf("after ten minutes: %d and %d", r.forge.reads, r.tracker.opens)
	}
}

// Claim 7: no audit that ended ok for the set days files one issue with the last reason, whatever the runs ended as, and the audit goes on.
func TestDaysWithNoGoodAuditFileOneIssueAndDoNotStopTheAudit(t *testing.T) {
	r := newRig(t)
	r.task.NoOKDays = 3
	for n := 1; n <= 3; n++ {
		r.run(n, &Answer{NoPod: "every pod is leased"})
	}
	if len(r.tracker.created) != 0 {
		t.Fatalf("filed after 2 days: %v", r.tracker.titles())
	}
	r.at(4, 3, 0)
	r.tick()
	r.tick()
	if got := r.tracker.titles(); !reflect.DeepEqual(got, []string{"Map caretaker has had no good run for 3 days"}) {
		t.Fatalf("filed %v (said %v)", got, r.said)
	}
	if text := r.tracker.created[0].Text; !strings.Contains(text, "no pod: every pod is leased") || !strings.Contains(text, "does not stop it") {
		t.Errorf("the text %q", text)
	}
	if len(r.jobs.args) != 4 {
		t.Errorf("the audit did not go on: %d jobs", len(r.jobs.args))
	}
	r.at(4, 3, 20)
	r.tick()
	r.tick()
	if len(r.tracker.created) != 1 {
		t.Errorf("filed again: %v", r.tracker.titles())
	}
}

// A card left out files one issue under the old title for its reason, none a second while it is open.
func TestACardLeftOutFilesOneIssueWithTheOldTitle(t *testing.T) {
	r := newRig(t)
	r.cards.cards = []string{"a.md", "b.md", "c.md"}
	left := pass(41)
	left.Dropped = []string{"docs/map/a.md"}
	left.LeftOut = []mapcaretaker.LeftOut{{What: "card", Why: "the acceptance check failed: a name vanished; 1 in all"}}
	r.run(1, &Answer{Card: "a.md", Result: left})
	short := pass(42)
	short.Dropped = []string{"docs/map/b.md"}
	short.LeftOut = []mapcaretaker.LeftOut{{What: "card", Why: "over the word limit (900 body words; the limit is 800)"}}
	r.run(2, &Answer{Card: "b.md", Result: short})
	r.run(3, &Answer{Card: "b.md", Result: short})
	want := []string{"Map caretaker left out its edit to docs/map/a.md: acceptance check failed", "Map caretaker could not shorten docs/map/b.md"}
	if got := r.tracker.titles(); !reflect.DeepEqual(got, want) {
		t.Fatalf("filed %q, want %q", got, want)
	}
	if got := r.store.records()[0]["dropped_issues"]; !reflect.DeepEqual(got, map[string]any{"docs/map/a.md": "FOMO-A"}) {
		t.Errorf("the record names %v", got)
	}
}

// A pull request is recorded only by a finished ok record that names its branch and number; any run still going defers it.
func TestAPullRequestIsRecordedOnlyByAFinishedOKRecordThatNamesItsBranchAndNumber(t *testing.T) {
	r := newRig(t)
	ask := func(branch string, number int) (daemon.AuditRecord, daemon.Standing) {
		rec, standing, err := r.task.Recorded(context.Background(), r.now, branch, number)
		if err != nil {
			t.Fatal(err)
		}
		return rec, standing
	}
	r.at(1, 3, 0)
	r.tick()
	if _, standing := ask("wip/audit-20261219", 41); standing != daemon.AuditRunning {
		t.Fatalf("a run is going: standing %v", standing)
	}
	r.finish(1, &Answer{Card: "a.md", CostUSD: ptr(0.75), Result: pass(41)})
	if rec, standing := ask("wip/audit-20261219", 41); standing != daemon.AuditRecordedOK || rec.Head != "abc123" || rec.Card != "a.md" {
		t.Errorf("the ok record: %+v %v", rec, standing)
	}
	for name, c := range map[string]struct {
		branch string
		number int
	}{"another branch": {"wip/audit-20261220", 41}, "another number": {"wip/audit-20261219", 42}} {
		if _, standing := ask(c.branch, c.number); standing != daemon.NotRecorded {
			t.Errorf("%s: standing %v", name, standing)
		}
	}
	r.run(2, failedAnswer("a check fails"))
	if _, standing := ask("wip/audit-20261219", 41); standing != daemon.AuditRecordedOK {
		t.Errorf("a later failure undid the record: %v", standing)
	}
}

// The audit's own safety nets: the inactivity issue needs no first attempt, replaced pull requests count in a row, a
// record the store refused is written when it is back, and a reason is of the head it was given for.
func TestAnAuditThatNeverStartsStillFilesTheInactivityIssue(t *testing.T) {
	r := newRig(t)
	r.task.NoOKDays = 3
	r.task.Look(context.Background(), day1)
	r.task.Look(context.Background(), day1.AddDate(0, 0, 3))
	if got := r.tracker.titles(); !reflect.DeepEqual(got, []string{"Map caretaker has had no good run for 3 days"}) {
		t.Fatalf("filed %v", got)
	}
}

func TestTwoAuditsInARowThatCannotLandStopTheAuditDespiteTheirOKRecords(t *testing.T) {
	r := newRig(t)
	for n := 1; n <= 2; n++ {
		r.run(n, &Answer{Card: "a.md", CostUSD: ptr(0.5), Result: pass(40 + n)})
		r.forge.pulls = []Pull{{Number: 40 + n, Branch: "wip/audit-x", Head: "h"}}
		r.task.CannotLand(40+n, "h", "landing/tests failed")
		r.at(n, 3, 30)
		r.tick()
	}
	if got := r.tracker.titles(); !reflect.DeepEqual(got, []string{"Map caretaker stopped"}) {
		t.Fatalf("filed %v (records %v)", got, r.store.results())
	}
}

func TestAReplacedPullRequestsFailedRecordIsWrittenOnceTheStoreIsBack(t *testing.T) {
	r := newRig(t)
	r.run(1, &Answer{Card: "a.md", CostUSD: ptr(0.5), Result: pass(41)})
	r.forge.pulls = []Pull{{Number: 41, Branch: "wip/audit-x", Head: "h", Mergeable: ptr(false)}}
	r.store.failPut = true
	r.at(1, 3, 30)
	r.tick()
	r.store.failPut = false
	r.at(1, 3, 45)
	r.tick()
	if want := []string{"ok", "conflict"}; !reflect.DeepEqual(r.store.results(), want) || len(r.forge.closed) != 1 {
		t.Fatalf("results %v, closed %v", r.store.results(), r.forge.closed)
	}
}

func TestEveryRecordOfTheCaretakerCarriesItsTaskForTheMonitor(t *testing.T) {
	r := newRig(t)
	r.run(1, &Answer{Card: "a.md", CostUSD: ptr(0.5), Result: pass(41)})
	r.forge.pulls = []Pull{{Number: 41, Branch: "wip/audit-x", Head: "h", Mergeable: ptr(false)}}
	r.at(1, 3, 30)
	r.tick() // the task's own "conflict" record, beside the scheduler's "ok" one
	recs := r.store.records()
	if len(recs) != 2 {
		t.Fatalf("records %v", recs)
	}
	for _, rec := range recs {
		if rec["task"] != "map-caretaker" || rec["sweep"] != "audit" {
			t.Errorf("a %v record of the sweep %v has the task %v", rec["result"], rec["sweep"], rec["task"])
		}
	}
}

func TestAReasonOfAnOldHeadDoesNotCloseThePullRequestPushedSince(t *testing.T) {
	r := newRig(t)
	r.forge.pulls = []Pull{{Number: 7, Branch: "wip/audit-a", Head: "old"}}
	r.at(1, 3, 0)
	r.tick()
	r.task.CannotLand(7, "old", "its tests failed")
	r.forge.pulls[0].Head = "new"
	r.at(1, 3, 11)
	r.tick()
	if len(r.forge.closed) != 0 {
		t.Fatalf("closed %q on the reason of the head before", r.forge.closed)
	}
}

func TestTheInactivityIssueIsFiledWhileGitHubCannotBeRead(t *testing.T) {
	r := newRig(t)
	r.task.NoOKDays = 3
	r.forge.down = errors.New("unavailable")
	r.task.Look(context.Background(), day1)
	r.task.Look(context.Background(), day1.AddDate(0, 0, 3))
	if got := r.tracker.titles(); !reflect.DeepEqual(got, []string{"Map caretaker has had no good run for 3 days"}) {
		t.Fatalf("filed %v", got)
	}
	if r.task.Due(context.Background(), day1.AddDate(0, 0, 3)) {
		t.Error("the audit started with GitHub unread")
	}
}

func TestAnOpenStopIssueHoldsTheAuditWhenItsRecordWasNeverWritten(t *testing.T) {
	r := newRig(t)
	r.tracker.open = []suite.Issue{{Identifier: "FOMO-X", Title: stoppedTitle}}
	r.task.Look(context.Background(), day1)
	if r.task.Due(context.Background(), day1) {
		t.Fatal("the audit is due with its stop issue open")
	}
	r.tracker.close("FOMO-X")
	r.at(1, 3, 20)
	r.task.Look(context.Background(), r.now)
	if !r.task.Due(context.Background(), r.now) {
		t.Error("the audit stayed held after the stop issue closed")
	}
}

func TestTheInactivityDaysCountFromWhenTheLastGoodAuditEndedNotStarted(t *testing.T) {
	r := newRig(t)
	r.task.NoOKDays = 3
	r.at(1, 23, 59)
	r.tick()
	r.at(2, 0, 2) // the run crosses midnight
	r.finish(1, &Answer{Card: "a.md", CostUSD: ptr(0.5), Result: pass(41)})
	r.task.Look(context.Background(), day1.AddDate(0, 0, 3).Add(-3*time.Hour)) // three days after it started, two after it ended
	if got := r.tracker.titles(); len(got) != 0 {
		t.Fatalf("filed %v before three days since the audit ended", got)
	}
}

func TestAPullRequestChangedSinceItWasReadIsNotClosed(t *testing.T) {
	for name, change := range map[string]func(*Pull){
		"the owner asked changes": func(p *Pull) { p.ChangesRequested = true },
		"it was pushed to":        func(p *Pull) { p.Head = "h2" },
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			r.forge.pulls = []Pull{{Number: 7, Branch: "wip/audit-a", Head: "h7", Mergeable: ptr(false)}}
			r.forge.afterRead = func() { change(&r.forge.pulls[0]) }
			r.at(1, 3, 0)
			r.tick()
			if len(r.forge.closed) != 0 || len(r.store.records()) != 0 {
				t.Fatalf("closed %q, records %v", r.forge.closed, r.store.results())
			}
		})
	}
}

func TestAFailedCloseAfterTheRecordIsRetriedAfterARestartWithoutCountingTwice(t *testing.T) {
	r := newRig(t)
	r.run(1, &Answer{Card: "a.md", CostUSD: ptr(0.5), Result: pass(41)})
	r.forge.pulls = []Pull{{Number: 41, Branch: "wip/audit-x", Head: "h", Mergeable: ptr(false)}}
	r.forge.closeErr = errors.New("GitHub is down")
	r.at(1, 3, 30)
	r.tick()
	if want := []string{"ok", "conflict"}; !reflect.DeepEqual(r.store.results(), want) || len(r.forge.pulls) != 1 {
		t.Fatalf("results %v, open %v", r.store.results(), r.forge.pulls)
	}
	r.forge.closeErr = nil
	r.restart()
	r.at(1, 3, 45)
	r.tick()
	if want := []string{"ok", "conflict"}; !reflect.DeepEqual(r.store.results(), want) || len(r.forge.closed) != 1 {
		t.Fatalf("results %v, closed %v", r.store.results(), r.forge.closed)
	}
}

func TestAPullRequestWhoseFailedRunCannotBeRecordedStaysOpenUntilItCan(t *testing.T) {
	r := newRig(t)
	r.run(1, &Answer{Card: "a.md", CostUSD: ptr(0.5), Result: pass(41)})
	r.forge.pulls = []Pull{{Number: 41, Branch: "wip/audit-x", Head: "h", Mergeable: ptr(false)}}
	r.store.failPut = true
	r.at(1, 3, 30)
	r.tick()
	if len(r.forge.closed) != 0 {
		t.Fatalf("closed %q with no record of it", r.forge.closed)
	}
}

func TestAnAuditScheduleOfNoDaysClosesAndFilesNothing(t *testing.T) {
	r := newRig(t)
	r.task.Days, r.task.NoOKDays = 0, 3
	r.forge.pulls = []Pull{{Number: 7, Branch: "wip/audit-a", Head: "h7", Mergeable: ptr(false)}}
	r.task.Look(context.Background(), day1)
	r.task.Look(context.Background(), day1.AddDate(0, 0, 3))
	if len(r.forge.closed) != 0 || len(r.tracker.created) != 0 {
		t.Fatalf("closed %q, filed %v", r.forge.closed, r.tracker.titles())
	}
}

func TestAPullRequestWhoseResultNeverReachedTheScheduleIsReplacedADayLater(t *testing.T) {
	r := newRig(t)
	r.forge.pulls = []Pull{
		{Number: 7, Branch: "wip/audit-a", Head: "h7", Mergeable: ptr(true), Opened: day1.Add(-25 * time.Hour)},
		{Number: 8, Branch: "wip/audit-b", Head: "h8", Mergeable: ptr(true), Opened: day1.Add(-25 * time.Hour), Approved: true},
	}
	r.at(1, 3, 0)
	r.tick()
	if len(r.forge.closed) != 1 || !strings.HasPrefix(r.forge.closed[0], "#7 ") || !strings.Contains(r.forge.closed[0], "never reached the schedule") {
		t.Fatalf("closed %q: want only #7, the owner approved #8", r.forge.closed)
	}
	r.restart()
	r.at(1, 3, 30)
	r.tick()
	if got := r.store.results(); !reflect.DeepEqual(got, []string{"failed"}) {
		t.Errorf("records %v: the failed run is counted once", got)
	}
}

func TestAPullRequestOpenedTodayOrNamedByAnOKRecordIsNotReplacedAsLost(t *testing.T) {
	r := newRig(t)
	r.run(1, &Answer{Card: "a.md", CostUSD: ptr(0.5), Result: pass(41)})
	r.forge.pulls = []Pull{
		{Number: 41, Branch: "wip/audit-20261219", Head: "h", Mergeable: ptr(true), Opened: day1.Add(-48 * time.Hour)},
		{Number: 42, Branch: "wip/audit-y", Head: "h", Mergeable: ptr(true), Opened: day1.Add(-time.Hour)},
	}
	r.at(1, 3, 30)
	r.tick()
	if len(r.forge.closed) != 0 {
		t.Fatalf("closed %q", r.forge.closed)
	}
}

package suite

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/quality"
)

const run1, run2 = "20261219-030005-aaaa", "20261220-030005-bbbb"

func TestAGreenRunIsRecordedAndNothingIsFiled(t *testing.T) {
	r := newRig(t)
	r.run(doc(run1, "verified"))
	if got := r.sweepResults(); len(got) != 1 || got[0] != "green" {
		t.Errorf("the run's record says %v", got)
	}
	attempt := r.store.objects["scheduled/attempts/2026-12-19.json"]
	if !strings.Contains(attempt, `"day": "2026-12-19"`) || !strings.Contains(attempt, `"head": "`+head1+`"`) {
		t.Errorf("the day's attempt is %q", attempt)
	}
	r.tick()
	if len(r.tracker.created)+len(r.tracker.comments) != 0 || len(r.jobs.started) != 1 {
		t.Errorf("a green run files nothing and a day has one run: %v %v", r.tracker.created, r.jobs.started)
	}
}

func TestARedRunFilesOneIssueAndKeepsItsRecords(t *testing.T) {
	r := newRig(t)
	r.lostSave = true
	line := r.run(doc(run1, "suite_red"))
	wantTitle := "Scheduled full suite red: main at 1111111"
	if len(r.tracker.created) != 1 || r.tracker.created[0] != wantTitle {
		t.Fatalf("issues filed %q; said %q", r.tracker.created, line)
	}
	if text := r.tracker.issues[0].Text; !strings.Contains(text, "failed on the rerun too:\n\n- `t/a.t::one`") || !strings.Contains(text, run1) {
		t.Errorf("the issue says %q", text)
	}
	if f := r.filingOf(run1); f["issue"] != "ACME-1" {
		t.Errorf("the filing record is %v", f)
	}
	if !strings.Contains(r.store.objects["scheduled/"+run1+"/job.json"], `"scheduled": true`) {
		t.Errorf("the red run's own record is not on the log store")
	}
	for range 3 { // more passes and a restart change nothing
		r.tick()
	}
	r.restart()
	r.tick()
	if len(r.tracker.created) != 1 || len(r.tracker.comments) != 0 || len(r.jobs.started) != 1 {
		t.Errorf("one run, one issue: %v %v %v", r.tracker.created, r.tracker.comments, r.jobs.started)
	}
	if got := r.sweepResults(); got[0] != "red" {
		t.Errorf("the record's word is %v", got)
	}
}

func TestARedStaticCheckOrTimeGateIsRecordedAndNotFiled(t *testing.T) {
	for _, outcome := range []string{"static_red", "gate_red"} {
		r := newRig(t)
		line := r.run(doc(run1, outcome))
		if len(r.tracker.created) != 0 || !strings.Contains(line, "recorded, not filed") {
			t.Errorf("%s: filed %v; said %q", outcome, r.tracker.created, line)
		}
		if got := r.sweepResults(); got[0] != outcome {
			t.Errorf("%s: the record says %v", outcome, got)
		}
		r.at(20, 3) // a verdict for this head: no run while it is unmoved
		if r.tick(); len(r.jobs.started) != 1 {
			t.Errorf("%s: a verdict for the head started another run", outcome)
		}
	}
}

func TestARedWithNoReadableResultIsNoVerdictAndIsNotFiled(t *testing.T) {
	r := newRig(t)
	d := doc(run1, "suite_red")
	d.ResultRead = ptr(false)
	line := r.run(d)
	if len(r.tracker.created) != 0 || !strings.Contains(line, "no readable result, so no verdict") {
		t.Errorf("filed %v; said %q", r.tracker.created, line)
	}
	r.tick()
	if len(r.jobs.started) != 1 {
		t.Errorf("the day's attempt is used up")
	}
	r.at(20, 3) // the head has not moved, but no verdict was reached for it
	r.tick()
	if len(r.jobs.started) != 2 {
		t.Errorf("the next day did not try again: %v", r.jobs.started)
	}
}

func TestARedWithNoTestThatFailedTwiceIsFiledAsOneTheSuiteCouldNotJudge(t *testing.T) {
	r := newRig(t)
	d := doc(run1, "suite_red")
	d.RerunRC, d.Message = ptr(124), "the rerun timed out"
	r.run(d)
	if len(r.tracker.issues) != 1 || !strings.Contains(r.tracker.issues[0].Text, "could not judge `main` at `1111111`") ||
		!strings.Contains(r.tracker.issues[0].Text, "Cause: the rerun timed out") {
		t.Errorf("issues %+v", r.tracker.issues)
	}
}

func TestAnAnswerAnEarlierRunLeftIsNotThisRunsAnswer(t *testing.T) {
	r := newRig(t)
	old := doc("20261218-030005-old0", "verified")
	r.answer(map[string]any{"started": "2026-12-18T03:00:06.000000+00:00", "head": head1, "code": 0, "result": old})
	r.tick()
	r.jobs.end(r.jobs.started[0], 1) // the job ended without leaving an answer of its own
	line := r.tick()
	if got := r.sweepResults(); len(got) != 1 || got[0] != "unknown" || !strings.Contains(line, "unknown") {
		t.Errorf("the earlier run's green stood in for this run's answer: %v %q", got, line)
	}
	r.at(20, 3)
	if r.tick(); len(r.jobs.started) != 2 {
		t.Errorf("no verdict was reached, so the next day runs again: %v", r.jobs.started)
	}
}

func TestARunByHandIsNeitherAVerdictNorAnAttempt(t *testing.T) {
	r := newRig(t)
	hand := doc("20261219-020000-hand", "verified")
	hand.Scheduled = false
	r.record(hand)
	handRed := doc("20261219-020500-han2", "suite_red")
	handRed.Scheduled = false
	r.record(handRed)
	r.run(doc(run1, "verified"))
	if len(r.jobs.started) != 1 || len(r.tracker.created) != 0 {
		t.Errorf("a hand-run verdict for the head kept the day's run away, or its red was filed: %v %v", r.jobs.started, r.tracker.created)
	}
}

func TestAnUnmovedTargetLeavesTheDayOpenForALaterLanding(t *testing.T) {
	r := newRig(t)
	prior := doc("20261218-030005-prev", "verified")
	r.record(prior)
	r.tick()
	if len(r.jobs.started) != 0 || len(r.store.creates) != 0 {
		t.Fatalf("an unmoved target started a run or claimed the day: %v %v", r.jobs.started, r.store.creates)
	}
	r.now = r.now.Add(5 * time.Minute)
	r.tick()
	if r.source.headCalls != 1 {
		t.Errorf("the target is looked at again within 10 minutes: %d fetches", r.source.headCalls)
	}
	r.at(19, 5)
	r.source.head = head2 // a landing since
	r.tick()
	if len(r.jobs.started) != 1 || !r.store.has("scheduled/attempts/2026-12-19.json") {
		t.Errorf("a landing later in the day got no run: %v", r.jobs.started)
	}
}

func TestTheHourAndTheDayAreUTCWhateverTheHostsZone(t *testing.T) {
	zone := time.FixedZone("east", 5*3600)
	r := newRig(t)
	r.now = time.Date(2026, 12, 19, 7, 30, 0, 0, zone) // 02:30 UTC
	r.tick()
	if len(r.jobs.started) != 0 {
		t.Fatalf("started before the hour in UTC")
	}
	r.now = time.Date(2026, 12, 19, 8, 0, 0, 0, zone) // 03:00 UTC
	r.tick()
	if len(r.jobs.started) != 1 {
		t.Fatalf("not started at the hour in UTC: %v", r.said)
	}
	west := newRig(t)
	west.now = time.Date(2026, 12, 19, 23, 30, 0, 0, time.FixedZone("west", -5*3600)) // 04:30 UTC on the 20th
	west.tick()
	if !west.store.has("scheduled/attempts/2026-12-20.json") {
		t.Errorf("the day is the UTC day: %v", west.store.with("scheduled/attempts/"))
	}
}

func TestADayAnotherHostTookIsNotRunHere(t *testing.T) {
	r := newRig(t)
	r.store.objects["scheduled/attempts/2026-12-19.json"] = "{}\n"
	r.tick()
	r.tick()
	if len(r.jobs.started) != 0 {
		t.Errorf("a day another host took ran here: %v", r.jobs.started)
	}
}

func TestAFilingThatFailsIsTriedAgainFromTheRecordAndNeverByANewRun(t *testing.T) {
	r := newRig(t)
	r.tracker.down = errors.New("Linear is down")
	r.run(doc(run1, "suite_red"))
	if f := r.filingOf(run1); f["issue"] != nil || !strings.Contains(f["note"].(string), "not filed: Linear is down") {
		t.Fatalf("the failed filing is recorded as %v", f)
	}
	r.tick()
	r.tracker.down = nil
	r.tick()
	if f := r.filingOf(run1); f["issue"] != "ACME-1" || len(r.tracker.created) != 1 || len(r.jobs.started) != 1 {
		t.Errorf("filed again from the record: %v, issues %v, jobs %v", f, r.tracker.created, r.jobs.started)
	}
}

func TestALastingTrackerFailureDoesNotHoldBackTheNextDaysRun(t *testing.T) {
	r := newRig(t)
	r.tracker.down = errors.New("Linear is down")
	r.run(doc(run1, "suite_red"))
	r.at(20, 3)
	r.source.head = head2
	r.tick()
	if len(r.jobs.started) != 2 {
		t.Errorf("the pending filing held the next day's run back: %v", r.jobs.started)
	}
}

func TestAnIssueWhoseReceiptCouldNotBeStoredIsNotFiledAgain(t *testing.T) {
	r := newRig(t)
	r.store.putErr = func(key string) error {
		if strings.HasSuffix(key, "filing.json") {
			return errors.New("the log store refused")
		}
		return nil
	}
	r.run(doc(run1, "suite_red"))
	r.tick()
	r.tick()
	if len(r.tracker.created) != 1 || len(r.tracker.comments) != 0 {
		t.Fatalf("filed again while only the receipt's write failed: %v %v", r.tracker.created, r.tracker.comments)
	}
	r.restart() // the receipt held in memory is gone: the issue itself says the run was filed
	r.tick()
	r.tick()
	if len(r.tracker.created) != 1 || len(r.tracker.comments) != 0 {
		t.Errorf("filed again after a restart: %v %v", r.tracker.created, r.tracker.comments)
	}
	r.store.putErr = nil
	r.tick()
	if f := r.filingOf(run1); f["issue"] != "ACME-1" || len(r.tracker.created) != 1 {
		t.Errorf("the receipt is written once the store answers: %v %v", f, r.tracker.created)
	}
}

func TestARestartBetweenTheRunAndItsFilingFilesFromTheRecordWithoutANewRun(t *testing.T) {
	r := newRig(t)
	r.tracker.down = errors.New("Linear is down")
	r.run(doc(run1, "suite_red"))
	r.restart()
	r.tracker.down = nil
	r.tick()
	if len(r.jobs.started) != 1 || len(r.tracker.created) != 1 || r.filingOf(run1)["issue"] != "ACME-1" {
		t.Errorf("jobs %v, issues %v, filing %v", r.jobs.started, r.tracker.created, r.filingOf(run1))
	}

	// the daemon stopped after the job ended and before its record was settled: the job's own record is already there
	s := newRig(t)
	d := doc(run1, "suite_red")
	s.tick()
	s.record(d)
	s.leave(d)
	s.restart()
	s.tick()
	s.tick()
	if len(s.jobs.started) != 1 || len(s.tracker.created) != 1 {
		t.Errorf("jobs %v, issues %v: %v", s.jobs.started, s.tracker.created, s.said)
	}
	if got := s.sweepResults(); len(got) != 1 || got[0] != "red" {
		t.Errorf("the taken-up run is settled as %v", got)
	}
}

func TestKnownFlakyEntriesCountAsOfTheDayTheRunWasJudged(t *testing.T) {
	r := newRig(t)
	r.task.Now = func() time.Time { return time.Date(2026, 12, 30, 3, 0, 0, 0, time.UTC) }
	r.source.flaky = []quality.Flaky{
		{Test: "t/a.t::one", Date: "2026-11-10"}, // excuses through 2026-12-08
		{Test: "t/b.t::two", Date: "2026-10-20"}, // excused through 2026-11-17: no longer on the judging day
	}
	d := doc(run1, "suite_red")
	d.StartedUTC, d.Commit = "2026-12-01T03:00:05Z", ptr("cccccccdddddddddddddddddddddddddddddddd")
	d.FailedTests, d.RerunFailed = []string{"t/a.t::one", "t/b.t::two"}, []string{"t/a.t::one", "t/b.t::two"}
	r.tracker.down = errors.New("Linear is down")
	r.run(d)
	r.at(25, 4) // the filing happens long after both entries ended
	r.tracker.down = nil
	r.tick()
	text := r.tracker.issues[0].Text
	if !strings.Contains(text, "failed on the rerun too:\n\n- `t/b.t::two`\n\n") || !strings.Contains(text, "Known flaky, so not named as escaped: `t/a.t::one`") {
		t.Errorf("the list was judged as of the day of the filing: %q", text)
	}
	if r.source.flakyRef != "cccccccdddddddddddddddddddddddddddddddd" {
		t.Errorf("the list was read at %q, not at the tested commit", r.source.flakyRef)
	}
}

func TestTheIssueTextAndTitleAreTodaysWhenTheListOrALandingsScopeCannotBeRead(t *testing.T) {
	r := newRig(t)
	r.record(doc("20261217-030005-grn0", "verified")) // the last green, at head1: the target has moved since
	r.source.head = head2
	green := doc("20261217-030005-grn0", "verified")
	green.BranchHead = ptr("aaaaaaa0000000000000000000000000000000000")
	r.record(green)
	r.source.flakyErr = errors.New("no such commit")
	r.source.merges = []Merge{{Plan: "acme-7-first", RunID: "20261218-1-aa"}, {Plan: "acme-8-second", RunID: "20261218-2-bb"}, {Plan: "other-3-third", RunID: "20261218-3-cc"},
		{Plan: "acme-7-again", RunID: "20261218-4-dd"}}
	r.store.objects["jobs/20261218-1-aa.json"] = `{"scope": "full"}`
	r.store.objects["jobs/20261218-2-bb.json"] = `{"scope": "selected", "selected_tests": ["t/b.t"]}`
	d := doc(run1, "suite_red")
	d.BranchHead = ptr(head2)
	r.run(d)
	want := "The scheduled full suite on `main` at `2222222` (run `" + run1 + "` under `scheduled/` on `ci-logs`) failed on the rerun too:\n\n- `t/a.t::one`" +
		"\n\nThe known-flaky list could not be read, so a known-flaky test may be named above." +
		"\n\nLandings since the last green scheduled run (`aaaaaaa`):\n" +
		"- `acme-7-first` (scope full): left out none of the failed tests\n" +
		"- `acme-8-second` (scope selected): left out `t/a.t::one`\n" +
		"- `other-3-third`: scope unknown (no job record)\n" +
		"- `acme-7-again`: scope unknown (no job record)"
	if len(r.tracker.issues) != 1 || !strings.HasSuffix(r.tracker.issues[0].Text, want) {
		t.Errorf("the issue says:\n%s\nwant it to end:\n%s", r.tracker.issues, want)
	}
	if got := strings.Join(r.tracker.related, ","); got != "ACME-1 ACME-7,ACME-1 ACME-8" || r.tracker.created[0] != "Scheduled full suite red: main at 2222222" {
		t.Errorf("relations %q, title %q", got, r.tracker.created)
	}

	s := newRig(t)
	s.record(green)
	s.source.head, s.source.mergeErr = head2, errors.New("git failed")
	s.run(d)
	if text := s.tracker.issues[0].Text; !strings.HasSuffix(text, "(`aaaaaaa`):\nnone recorded") {
		t.Errorf("a history that cannot be read: %q", text)
	}
}

func TestARelationThatFailsDoesNotFailTheFiling(t *testing.T) {
	r := newRig(t)
	g := doc("20261217-030005-grn0", "verified")
	g.BranchHead = ptr("aaaaaaa0000000000000000000000000000000000")
	r.record(g)
	r.source.head = head2
	r.source.merges = []Merge{{Plan: "acme-7-first", RunID: "20261218-1-aa"}}
	r.tracker.relateErr = errors.New("Linear refused the relation")
	d := doc(run1, "suite_red")
	d.BranchHead = ptr(head2)
	r.run(d)
	if f := r.filingOf(run1); f["issue"] != "ACME-1" || len(r.jobs.started) != 1 {
		t.Errorf("the filing is %v", f)
	}
	if !strings.Contains(strings.Join(r.said, "\n"), "ACME-1 could not be related to ACME-7: Linear refused the relation") {
		t.Errorf("said %v", r.said)
	}
}

func TestARedCommentsOnTheOpenIssueInsteadOfFilingAnother(t *testing.T) {
	r := newRig(t)
	r.tracker.issues = []Issue{{Identifier: "ACME-40", Title: "Scheduled full suite red: main at 0000000", Text: "Scheduled full suite red: main at 0000000\nolder text"}}
	r.run(doc(run1, "suite_red"))
	if len(r.tracker.created) != 0 || len(r.tracker.comments) != 1 || !strings.HasPrefix(r.tracker.comments[0], "ACME-40: Red again, run `"+run1+"`.\n\n") {
		t.Errorf("created %v, comments %v", r.tracker.created, r.tracker.comments)
	}
	if f := r.filingOf(run1); f["issue"] != "ACME-40" {
		t.Errorf("the filing is %v", f)
	}
}

// A red whose filing receipt is on the log store is filed, so a job of it settled after a restart files nothing again.
func TestARedWithAStoredReceiptIsNotFiledAgainWhenItsJobSettlesAfterARestart(t *testing.T) {
	r := newRig(t)
	red := doc(run1, "suite_red")
	r.tick() // the job starts
	r.record(red)
	r.store.objects["scheduled/"+run1+"/filing.json"] = `{"issue":"DEMO-1"}`
	r.restart() // before the run is settled
	r.leave(red)
	r.tick()
	if len(r.tracker.created) != 0 {
		t.Fatalf("filed %v despite the stored receipt", r.tracker.created)
	}
}

// A red whose filing record says it was not filed is filed on a restart however many runs came after it.
func TestAnOldRedWhoseFilingWaitsIsFiledAfterMoreRunsThanTheScanHolds(t *testing.T) {
	r := newRig(t)
	old := "20261101-030000-old"
	r.record(doc(old, "suite_red"))
	r.store.objects["scheduled/"+old+"/filing.json"] = `{"issue":null,"note":"not filed: Linear down"}`
	for i := range scan {
		r.record(doc(fmt.Sprintf("20261118-0300%02d-new", i), "verified"))
	}
	r.restart()
	r.tick()
	if len(r.tracker.created) != 1 || r.filingOf(old)["issue"] != "ACME-1" {
		t.Errorf("issues %v, filing %v", r.tracker.created, r.filingOf(old))
	}
}

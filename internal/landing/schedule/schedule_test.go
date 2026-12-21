package schedule

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
)

func equal(t *testing.T, what string, got, want []string) {
	t.Helper()
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("%s: got %v, want %v", what, got, want)
	}
}

func TestTwoSchedulesRunEachOnceInItsPeriodThroughRestarts(t *testing.T) {
	r := newRig(t, sw("daily", 1), sw("sparse", 3))
	for n := 1; n <= 6; n++ {
		r.day(n)
		for pass := 0; pass < 4; pass++ { // passes of a day: starts one, and a restart between some of them
			r.tick()
			for id := range r.jobs.jobs {
				if r.jobs.jobs[id].State == "running" {
					r.jobs.end(id, 0)
				}
			}
			if pass == 1 {
				r.restart()
			}
		}
	}
	equal(t, "jobs", r.jobs.started, []string{
		"daily-run-20261219", "sparse-run-20261219", "daily-run-20261220", "daily-run-20261221", "daily-run-20261222", "sparse-run-20261222",
		"daily-run-20261223", "daily-run-20261224"})
	equal(t, "the daily's results", r.store.results(".", "daily"), []string{"ok", "ok", "ok", "ok", "ok", "ok"})
}

func TestARecordIsWrittenRunningBeforeTheStartAndAfterTheClaim(t *testing.T) {
	r := newRig(t, sw("daily", 1))
	var order []string
	r.store.putErr = func(key string) error { order = append(order, "record"); return nil }
	r.s.Jobs = startSpy{r.jobs, &order}
	r.tick()
	equal(t, "order", order, []string{"record", "start"})
	if r.store.claimsMade != 1 || r.store.results(".", "daily")[0] != "running" {
		t.Errorf("claims %d, results %v", r.store.claimsMade, r.store.results(".", "daily"))
	}
}

type startSpy struct {
	*fakeJobs
	order *[]string
}

func (s startSpy) Start(ctx context.Context, id, kind string, args ...string) (daemon.Job, error) {
	*s.order = append(*s.order, "start")
	return s.fakeJobs.Start(ctx, id, kind, args...)
}

func TestNothingStartsWhenTheClaimOrTheRecordCannotBeWritten(t *testing.T) {
	r := newRig(t, sw("daily", 1))
	r.store.claimErr = errNoStore
	r.tick()
	if len(r.jobs.started) != 0 || len(r.store.puts) != 0 {
		t.Errorf("a failed claim started %v and wrote %v", r.jobs.started, r.store.puts)
	}
	r.store.claimErr = nil
	r.store.putErr = func(string) error { return errNoStore }
	r.tick()
	if len(r.jobs.started) != 0 {
		t.Errorf("a record that could not be written started %v", r.jobs.started)
	}
	r.store.putErr = nil
	r.tick() // the claim stands for the day: no run until the next
	if len(r.jobs.started) != 0 {
		t.Errorf("the day's claim was used again: %v", r.jobs.started)
	}
	r.day(2)
	r.tick()
	equal(t, "next day", r.jobs.started, []string{"daily-run-20261220"})
}

func TestNoDayIsClaimedWhileAnUpdateHoldsTheProjects(t *testing.T) {
	r := newRig(t, sw("daily", 1))
	r.guard.holding = true
	r.tick()
	if r.store.claimsMade != 0 || len(r.jobs.started) != 0 {
		t.Fatalf("claims %d, started %v", r.store.claimsMade, r.jobs.started)
	}
	r.guard.holding = false
	r.tick()
	equal(t, "after the hold", r.jobs.started, []string{"daily-run-20261219"})
}

func TestAnUpdateThatBeginsBetweenTheClaimAndTheStartCostsThatDaysRunOnly(t *testing.T) {
	r := newRig(t, sw("daily", 1))
	asks := 0
	r.guard.takeHold = func() { // the first ask is the check before the claim; the second is the start's
		asks++
		r.guard.holding = asks >= 2
	}
	r.tick()
	if len(r.jobs.started) != 0 {
		t.Fatalf("started %v under a hold", r.jobs.started)
	}
	equal(t, "records", r.store.results(".", "daily"), []string{"refused"})
	if reason := r.store.records(".", "daily")[0]["reason"]; reason != "an update holds the projects" {
		t.Errorf("reason %v", reason)
	}
	r.guard.takeHold, r.guard.holding = nil, false
	r.tick() // the claim of the day stands
	r.day(2)
	r.tick()
	equal(t, "started", r.jobs.started, []string{"daily-run-20261220"})
}

func TestTheGuardIsGivenBackOnEveryWayOutOfAStartAndNoStoreCallIsMadeUnderIt(t *testing.T) {
	for name, set := range map[string]func(*fakeJobs){
		"started":  func(*fakeJobs) {},
		"refused":  func(f *fakeJobs) { f.startErr = daemon.Refused{Reason: "no room"} },
		"no reply": func(f *fakeJobs) { f.startErr = daemon.NoAnswer{Reason: "timed out"} },
		"crash":    func(f *fakeJobs) { f.startPanic = true },
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, sw("daily", 1))
			set(r.jobs)
			r.tick()
			if r.guard.taken < 1 || r.guard.taken != r.guard.gave {
				t.Errorf("the guard was taken %d times and given back %d", r.guard.taken, r.guard.gave)
			}
		})
	}
}

func TestLostAndRefusedRunsLeaveThePeriodFree(t *testing.T) {
	r := newRig(t, sw("sparse", 3))
	r.jobs.startErr = daemon.Refused{Reason: "the service is full"}
	r.tick()
	equal(t, "refused", r.store.results(".", "sparse"), []string{"refused"})
	r.jobs.startErr = nil
	r.day(2) // a period of 3 days has not passed since the refused run, which does not count
	r.tick()
	equal(t, "started", r.jobs.started, []string{"sparse-run-20261220"})

	delete(r.jobs.jobs, "sparse-run-20261220") // the service lost its records
	r.restart()
	r.tick()
	r.tick() // the day's claim is the first start's: the lost run is not run again the same day
	equal(t, "lost", r.store.results(".", "sparse"), []string{"refused", "lost"})
	r.day(3) // the period of 3 days has not passed since that start, which no longer counts
	r.tick()
	equal(t, "started after a lost run", r.jobs.started, []string{"sparse-run-20261220", "sparse-run-20261221"})
}

func TestARunGoingOnAfterARestartIsTakenUpAndAnUnansweredAskLeavesItRunning(t *testing.T) {
	r := newRig(t, sw("daily", 1))
	r.tick()
	r.restart()
	r.jobs.getErr = daemon.NoAnswer{Reason: "timed out"}
	r.tick()
	r.tick()
	equal(t, "still running", r.store.results(".", "daily"), []string{"running"})
	if n := strings.Count(strings.Join(r.said, "\n"), "did not answer"); n != 1 {
		t.Errorf("the missing answer was said %d times: %v", n, r.said)
	}
	r.jobs.getErr = nil
	r.jobs.end("daily-run-20261219", 3)
	r.tick()
	equal(t, "ended", r.store.results(".", "daily"), []string{"failed"})
	if len(r.jobs.started) != 1 {
		t.Errorf("started again: %v", r.jobs.started)
	}
}

func TestAJobThatWasKilledIsFailedAndAnEndedOneIsOkWithItsJobAsTheRef(t *testing.T) {
	r := newRig(t, sw("daily", 1))
	r.tick()
	j := r.jobs.jobs["daily-run-20261219"]
	j.State, j.Error = "killed", "over its time limit"
	r.jobs.jobs[j.ID] = j
	r.tick()
	rec := r.store.records(".", "daily")[0]
	if rec["result"] != "failed" || rec["job_state"] != "killed" || rec["ref"] != "daily-run-20261219" || rec["ended"] == nil {
		t.Errorf("record %v", rec)
	}
}

func TestTheSameRefusalReasonIsRecordedOnceAlsoAfterARestart(t *testing.T) {
	r := newRig(t, sw("daily", 1))
	r.s.Jobs = withReason{r.jobs}
	r.jobs.unavailable = "no job service on this box"
	r.tick()
	r.tick()
	r.restart()
	r.s.Jobs = withReason{r.jobs}
	r.tick()
	equal(t, "records", r.store.results(".", "daily"), []string{"refused"})
	if r.store.claimsMade != 0 || len(r.jobs.started) != 0 {
		t.Errorf("a refusal used a claim (%d) or started %v", r.store.claimsMade, r.jobs.started)
	}
	r.restart()
	r.s.Jobs = withReason{r.jobs}
	r.now = r.now.Add(time.Minute)
	r.jobs.unavailable = "the client is not on this box"
	r.tick()
	equal(t, "a new reason", r.store.results(".", "daily"), []string{"refused", "refused"})
	r.jobs.unavailable = ""
	r.tick()
	equal(t, "available again", r.jobs.started, []string{"daily-run-20261219"}) // the refusal did not use the day up
	r.jobs.end("daily-run-20261219", 0)
	r.tick()
	r.day(2)
	r.tick()
	equal(t, "next day", r.jobs.started, []string{"daily-run-20261219", "daily-run-20261220"})
}

func TestOneSchedulesCrashStopsNeitherTheNextNorThePass(t *testing.T) {
	r := newRig(t, sw("first", 1), sw("second", 1))
	r.jobs.startPanic = true
	r.tick() // must return: the landing goes on
	r.jobs.startPanic = false
	r.tick()
	equal(t, "started", r.jobs.started, []string{"second-run-20261219"})
}

func TestNoScheduleOrAPeriodOfZeroStartsNothing(t *testing.T) {
	r := newRig(t, sw("off", 0))
	r.tick()
	none := New(nil, ".", r.dir, r.store, r.jobs)
	if line, err := none.Tick(t.Context()); line != "" || err != nil {
		t.Errorf("no schedule: %q %v", line, err)
	}
	if len(r.jobs.started) != 0 || r.store.calls != 1 { // only the read of its records at start
		t.Errorf("started %v, store calls %d", r.jobs.started, r.store.calls)
	}
}

func TestRecordsAndClaimsKeepTheirPathsAndFieldsAtTheRootAndMoveWithAPlace(t *testing.T) {
	r := newRig(t, sw("daily", 1))
	r.tick()
	r.jobs.end("daily-run-20261219", 0)
	r.tick()
	for _, key := range []string{"sweep-days/daily/2026-12-19.json", "sweeps/daily/20261219-030000.json"} {
		if _, ok := r.store.objects[key]; !ok {
			t.Errorf("%s is not written: %v", key, r.store.puts)
		}
	}
	wantClaim := "{\n  \"sweep\": \"daily\",\n  \"day\": \"2026-12-19\",\n  \"at\": \"2026-12-19T03:00:00+00:00\"\n}\n"
	if got := r.store.objects["sweep-days/daily/2026-12-19.json"]; got != wantClaim {
		t.Errorf("the claim reads %q, want the Python's field order %q", got, wantClaim)
	}
	rec := r.store.records(".", "daily")[0]
	want := map[string]any{"sweep": "daily", "run_id": "20261219-030000", "started": "2026-12-19T03:00:00+00:00", "result": "ok",
		"ref": "daily-run-20261219", "job": "daily-run-20261219", "period_days": float64(1), "cost_usd": nil, "link": nil}
	for k, v := range want {
		if got, ok := rec[k]; !ok || got != v {
			t.Errorf("field %s: %v (%v), want %v", k, got, ok, v)
		}
	}
	if rec["ended"] == nil || !strings.HasPrefix(r.store.objects["sweeps/daily/20261219-030000.json"], "{\n  \"sweep\": \"daily\",\n  \"run_id\"") {
		t.Errorf("ended %v; text %q", rec["ended"], r.store.objects["sweeps/daily/20261219-030000.json"])
	}

	p := newRig(t, sw("daily", 1))
	p.s.Prefix = "place/one"
	p.tick()
	if _, ok := p.store.objects["place/one/sweep-days/daily/2026-12-19.json"]; !ok {
		t.Errorf("the claim is not under the place: %v", p.store.puts)
	}
}

func TestTwoProjectsOnOneLogStoreNeverShareAnIdOrARecord(t *testing.T) {
	store, jobs := newStore(t), newJobs()
	var said []string
	build := func(prefix, kind string) *Scheduler {
		s := New([]daemon.Schedule{{Name: "daily", Kind: kind, Days: 1}}, prefix, t.TempDir(), store, jobs)
		s.Now, s.Say = func() time.Time { return day1 }, func(l string) { said = append(said, l) }
		return s
	}
	a, b := build("alpha", "alpha-run"), build("beta", "beta-run")
	for _, s := range []*Scheduler{a, b} {
		if _, err := s.Tick(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	equal(t, "ids", jobs.started, []string{"alpha-run-20261219", "beta-run-20261219"})
	equal(t, "alpha", store.results("alpha", "daily"), []string{"running"})
	equal(t, "beta", store.results("beta", "daily"), []string{"running"})
	if len(store.results(".", "daily")) != 0 {
		t.Errorf("a record at the root: %v", store.puts)
	}
}

func TestStatusSaysEachScheduleWithItsLastRunAndNextDueDayAndWritesNothing(t *testing.T) {
	r := newRig(t, sw("daily", 1), sw("sparse", 3), sw("off", 0))
	r.tick()
	r.jobs.end("daily-run-20261219", 0)
	r.tick() // daily ok, sparse started the same pass
	r.jobs.end("sparse-run-20261219", 0)
	r.tick()
	puts, calls := len(r.store.puts), r.store.claimsMade
	r.day(2)
	lines := r.s.Status(t.Context())
	equal(t, "lines", lines, []string{
		"schedule daily (job kind daily-run): last ok on 2026-12-19; every 1 days, next due 2026-12-20",
		"schedule sparse (job kind sparse-run): last ok on 2026-12-19; every 3 days, next due 2026-12-22",
		"schedule off (job kind off-run): last never; off",
	})
	if len(r.store.puts) != puts || r.store.claimsMade != calls {
		t.Errorf("status wrote to the log store")
	}
}

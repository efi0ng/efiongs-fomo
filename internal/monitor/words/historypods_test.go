package words

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

func at(hour, minute int) time.Time { return time.Date(2026, 11, 25, hour, minute, 0, 0, time.UTC) }

func recordsOf(lives ...sources.PodLife) sources.Result {
	return ok("pod_records", "Pod records", sources.PodRecords{Records: lives, Repo: "o/r"})
}

// sessionRecord is a dev pod's record: asked minutes before it ended, at a price an hour, its holder's origin, and a report that holds the
// day's figures when spend is given.
func sessionRecord(plan, provider, harness string, minutes int, end time.Time, perHour float64, spend map[string]sources.ModelSpend) sources.PodLife {
	l := sources.PodLife{V: 1, Pod: "sample-dev-" + plan, Kind: "session", Provider: provider, PricePerHour: perHour, Asked: end.Add(-time.Duration(minutes) * time.Minute),
		Ended: end, Why: "idle", RentUSD: func(v float64) *float64 { return &v }(perHour * float64(minutes) / 60),
		Uses: []sources.PodUse{{Plan: plan, Branch: harness, Origin: sources.PodOrigin{By: "session", Machine: "HOST", For: "ISSUE-1"}}}}
	if spend != nil {
		l.Body = &sources.PodBody{Harness: harness, Providers: spend, Days: map[string]map[string]sources.ModelSpend{end.UTC().Format("2006-01-02"): spend}}
	}
	return l
}

// Claim: a session whose pod ended while the monitor was closed shows from its record with its costs; a figure held in part is
// marked and one the record lacks is a question mark, never $0; the hover says where the request came from and why the pod ended
// ("unknown" when the record does not say); a pods folder that cannot be read says so and the merges still show.
func TestASessionThatEndedWhileTheMonitorWasClosedShowsFromItsRecordWithEachFigureHeldInPartMarkedAndEachMissingOneAQuestionMark(t *testing.T) {
	claude := sessionRecord("plan-1-claude", "runpod", "claude", 42, at(10, 42), 0.12, map[string]sources.ModelSpend{"anthropic": {USD: 3.1}})
	billed := sessionRecord("plan-2-pi", "vastai", "pi", 95, at(10, 10), 0.12, map[string]sources.ModelSpend{"openai": {USD: 1.42}, "other": {USD: 0.1}})
	unpriced := sessionRecord("plan-3-partial", "runpod", "opencode", 10, at(9, 0), 0.3, map[string]sources.ModelSpend{"openai": {USD: 0.5, Unpriced: true}})
	old := sessionRecord("plan-4-old-report", "runpod", "pi", 10, at(8, 30), 0.3, map[string]sources.ModelSpend{"openai": {USD: 0.5}})
	old.Body.Days = map[string]map[string]sources.ModelSpend{"2026-11-24": {"openai": {USD: 0.5}}} // the report came before the pod's end day
	empty := sources.PodLife{V: 1, Pod: "sample-dev-x", Kind: "session", Ended: at(8, 0)}
	in := inputs(recordsOf(empty, old, unpriced, billed, claude), ok("merged", "m", sources.MergedPullRequests{}))
	want := []string{
		"plan-1-claude · Session | 25/11 10:42|00:42|RUN|$0.08|CLD|ANT|~$3.10|S",
		"plan-2-pi · Session | 25/11 10:10|01:35|VST|$0.19|PI|OAI|$1.52|",
		"plan-3-partial · Session | 25/11 09:00|00:10|RUN|$0.05|OPC|OAI|~$0.50|",
		"plan-4-old-report · Session | 25/11 08:30|00:10|RUN|$0.05|PI|OAI|~$0.50|",
		"sample-dev-x · Session | 25/11 08:00|?|?|?|?|?|?|",
	}
	for _, filter := range []string{FilterAll, FilterPods} {
		if got := tableLines(historyGroup(in, filter, now).Rows); !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\n got %q\nwant %q", filter, got, want)
		}
	}
	rows := historyGroup(in, FilterAll, now).Rows
	if rows[0].Hover != "plan-1-claude · Session\nSession on HOST for ISSUE-1. Removed: idle." || rows[4].Hover != "sample-dev-x · Session\nOrigin unknown. Removed: unknown." {
		t.Errorf("the hover over the name: %q, %q", rows[0].Hover, rows[4].Hover)
	}
	if len(historyGroup(in, FilterMerges, now).Rows) != 0 {
		t.Error("a session is no merge")
	}
	down := historyGroup(inputs(failed("pod_records", "Pod records", ""), ok("merged", "m", sources.MergedPullRequests{PRs: []sources.MergedPullRequest{mergedAt(5, "2026-11-25T09:00:00Z")}})), FilterAll, now)
	if len(down.Rows) != 1 || down.Note != "Pods: can't tell" {
		t.Errorf("the merge shows and the pods can't be told: %+v", down)
	}
	noProject := Decide([]sources.Result{failed("pod_records", "Pod records", "")}, now, 0, Setup{})
	if got := noProject.Now.Today.Spend.Figure; got != "can't tell" {
		t.Errorf("with the log store unreadable and no project read, today's spend: %q", got)
	}
}

// reviewRecord is a review pod's record holding one lease.
func reviewRecord(pod, plan, forWhat, by string, granted, released time.Time, cost float64, ran *sources.PodRan) sources.PodLife {
	return sources.PodLife{V: 1, Pod: pod, Kind: "review", Provider: "vastai", Ended: released.Add(30 * time.Minute), Why: "idle",
		Uses: []sources.PodUse{{Plan: plan, Origin: sources.PodOrigin{By: by, For: forWhat}, Granted: granted, Released: released, CostUSD: cost, Ran: ran}}}
}

// Claim: a review links to its pull request and a trial, a run that did not run and one the holder said nothing of are rows too; a
// map caretaker with a sweep record is its sweep's one row with its pod's figures from the record and one with none is a row of its own; a
// lease the pool lists as ended is a row until its pod's record is read, and then it is that record's.
func TestAReviewLinksToItsPullRequestAnAuditJoinsItsSweepAndAnEndedLeaseShowsUntilItsRecordIsRead(t *testing.T) {
	ran := &sources.PodRan{Result: "ran", Harness: "pi", Model: "gpt-5.2", ModelUSD: 0.57}
	linked := reviewRecord("r1", "plan-9-p", "PR #9", "daemon", at(10, 1), at(10, 9), 0.09, ran)
	trial := reviewRecord("r2", "plan-8-t", "ISSUE-8", "session", at(9, 1), at(9, 5), 0.04, &sources.PodRan{Result: "not run"})
	silent := reviewRecord("r3", "plan-7-s", "PR #7", "daemon", at(8, 1), at(8, 5), 0.02, nil)
	audit := reviewRecord("r4", "map-caretaker", "map-caretaker 20261125-020000", "schedule", at(2, 0), at(2, 5), 0.13, &sources.PodRan{Result: "ran", Harness: "pi", Model: "gpt-5.2", ModelUSD: 0.3})
	lone := reviewRecord("r5", "map-audit", "map-audit x", "session", at(5, 0), at(5, 3), 0.05, ran)
	sweepRecord := caretaker("2026-11-25T02:00:00+00:00", "ok", fp(0.43))
	sweepRecord.Ended, sweepRecord.ModelUSD = "2026-11-25T02:05:07+00:00", fp(0.3)
	pool := ok("pool", "Review pool", sources.Pool{Pods: []sources.PoolPod{
		{Name: "r1", Provider: "vast", Ended: []sources.EndedUse{{Plan: "plan-1-live", Cost: 0.07, Ran: ran}}}, // r1's record is in: the list's lease is not counted again
		{Name: "r6", Provider: "vast", Ended: []sources.EndedUse{{Plan: "plan-6-live", Cost: 0.07, Ran: ran}}},
		{Name: "sample-dev-9", Kind: "dev", Ended: []sources.EndedUse{{Plan: "plan-9-dev"}}}}})
	in := inputs(recordsOf(lone, audit, silent, trial, linked), sweepsOf(sweepRecord), pool)
	want := []string{
		"plan-6-live · Review | 25/11 12:00|?|VST|$0.07|PI|OAI|$0.57|",
		"plan-9-p · Review | 25/11 10:09|00:08|VST|$0.09|PI|OAI|$0.57|",
		"plan-8-t · Review · not run | 25/11 09:05|00:04|VST|$0.04|?|?|$0.00|",
		"plan-7-s · Review | 25/11 08:05|00:04|VST|$0.02|?|?|?|",
		"Map caretaker · Audit | 25/11 05:03|00:03|VST|$0.05|PI|OAI|$0.57|",
		"Map caretaker · ok | 25/11 02:00|00:06|VST|$0.13|PI|OAI|$0.30|",
	}
	rows := groupOf(in, FilterPods, now).Rows
	if got := tableLines(rows); !reflect.DeepEqual(got, want) {
		t.Errorf("pods:\n got %q\nwant %q", got, want)
	}
	if rows[1].URL != "https://github.com/o/r/pull/9" || rows[3].URL != "https://github.com/o/r/pull/7" || rows[2].URL != "" {
		t.Errorf("a review links to its pull request, a trial has none: %q %q %q", rows[1].URL, rows[3].URL, rows[2].URL)
	}
	if rows[1].Hover != "plan-9-p · Review\nDaemon on unknown for PR #9. Removed: idle." || rows[5].Hover != "Map caretaker · ok\nSchedule on unknown for map-caretaker 20261125-020000. Removed: idle." {
		t.Errorf("the hover: %q, %q", rows[1].Hover, rows[5].Hover)
	}
	if all := names(groupOf(in, FilterAll, now).Rows); len(all) != 6 || len(names(groupOf(in, FilterSweeps, now).Rows)) != 1 {
		t.Errorf("the audit with a sweep is one row under All, and a sweep: %q", all)
	}
	unsure := inputs(ok("pod_records", "Pod records", sources.PodRecords{Records: []sources.PodLife{linked}}), sweepsOf()) // several products: no repository is certain
	if got := groupOf(unsure, FilterPods, now).Rows; len(got) != 1 || got[0].URL != "" {
		t.Errorf("a pull request number with no certain repository has no link: %+v", got)
	}
	waiting := caretaker("2026-11-25T11:00:00+00:00", "ok", fp(0.2))
	waiting.Ended = "2026-11-25T11:05:00+00:00"
	live := inputs(recordsOf(), sweepsOf(waiting), ok("pool", "Review pool", sources.Pool{Pods: []sources.PoolPod{{Name: "r7", Ended: []sources.EndedUse{{Plan: "map-caretaker", Cost: 0.2, Seen: at(11, 5)}}}}}))
	if got := names(groupOf(live, FilterAll, now).Rows); !reflect.DeepEqual(got, []string{"Map caretaker · ok"}) {
		t.Errorf("an audit the pool lists as ended is its sweep's row, not a second: %q", got)
	}
}

func TestASessionRecordsCostIsItsMoneyEntriesAndOneWithPlanUseTooAnEstimateMarkedS(t *testing.T) {
	on, off := true, false
	cost := func(spend map[string]sources.ModelSpend) HistoryCell {
		l := sessionRecord("plan-5", "runpod", "claude", 10, at(9, 0), 0, spend)
		return sessionEntry(l, now).row.ModelCost
	}
	if got := cost(map[string]sources.ModelSpend{"anthropic": {USD: 9, Plan: &on}, "openai": {USD: 1.5, Plan: &off}}); got.Text != "~$1.50 + ~$9.00 S" || strings.Contains(got.Hover, "isn't billed") {
		t.Errorf("money and plan use: %+v", got)
	}
	if got := cost(map[string]sources.ModelSpend{"anthropic": {Unpriced: true, Plan: &on}, "openai": {USD: 1.5, Plan: &off}}); got.Text != "~$1.50 + ? S" {
		t.Errorf("money and a plan model with no price is not $0 of plan use: %+v", got)
	}
	if got := cost(map[string]sources.ModelSpend{"anthropic": {USD: 9, Plan: &on}, "openai": {Unpriced: true, Plan: &on}}); got.Text != "~$9.00 S" || !strings.HasPrefix(got.Hover, "Partly known:") {
		t.Errorf("plan use only, an unpriced model among it: %+v", got)
	}
	unreadable := sessionRecord("plan-6", "runpod", "claude", 10, at(9, 0), 0, nil)
	unreadable.Body = &sources.PodBody{Harness: "claude", OnPlan: true}
	if got := sessionEntry(unreadable, now).row.ModelCost; got.Text != "?" {
		t.Errorf("an unreadable claude pod is not all plan use: %+v", got)
	}
	if got := cost(map[string]sources.ModelSpend{"openai": {USD: 1, Unpriced: true, Plan: &off}}); got.Text != "~$1.00" || !strings.HasPrefix(got.Hover, "Partly known:") {
		t.Errorf("an unpriced money model is held in part: %+v", got)
	}
}

// Claim: a row on a subscription shows S once: the Sub column is empty when the model cost cell already ends in S (plan use only, or money
// and plan use), and keeps its S for a cell that does not (a figure that could not be read).
func TestASubscriptionRowShowsSOnceTheSubColumnAnsweringOnlyWhereTheModelCostCellDoesNot(t *testing.T) {
	on, off := true, false
	sOf := func(row HistoryRow) int { return strings.Count(row.ModelCost.Text+" "+row.Sub.Text, "S") }
	planOnly := map[string]sources.ModelSpend{"anthropic": {USD: 6.4, Plan: &on}}
	both := map[string]sources.ModelSpend{"anthropic": {USD: 9, Plan: &on}, "openai": {USD: 1.5, Plan: &off}}
	for name, row := range map[string]HistoryRow{
		"pod, plan only": sessionEntry(sessionRecord("plan-5", "runpod", "claude", 10, at(9, 0), 0, planOnly), now).row,
		"pod, mixed":     sessionEntry(sessionRecord("plan-5", "runpod", "claude", 10, at(9, 0), 0, both), now).row,
		"account":        accountEntry(accountSession("claude", "c1", "", at(8, 0), at(9, 0), days{"2026-11-25": planOnly}), now).row,
	} {
		if sOf(row) != 1 || row.Sub.Text != "" {
			t.Errorf("%s: model cost %q, sub %q: want one S, in the cell", name, row.ModelCost.Text, row.Sub.Text)
		}
	}
	unreadable := sessionRecord("plan-6", "runpod", "claude", 10, at(9, 0), 0, nil)
	unreadable.Body = &sources.PodBody{Harness: "claude", OnPlan: true}
	if row := sessionEntry(unreadable, now).row; row.ModelCost.Text != "?" || row.Sub.Text != "S" || row.Sub.Hover != subscription {
		t.Errorf("a cell that is no S keeps the column's: %q %+v", row.ModelCost.Text, row.Sub)
	}
	lease := ranCells(HistoryRow{}, &sources.PodRan{Result: "ran", Harness: "claude", Model: "claude-opus-5", ModelUSD: 14.5})
	if lease.Sub.Text != "S" || strings.Contains(lease.ModelCost.Text, "S") {
		t.Errorf("a lease on a subscription shows its one S in Sub: %q %+v", lease.ModelCost.Text, lease.Sub)
	}
	money := ranCells(HistoryRow{}, &sources.PodRan{Result: "ran", Harness: "pi", Model: "gpt-5.2", ModelUSD: 0.57})
	if money.Sub.Text != "" || strings.Contains(money.ModelCost.Text, "S") {
		t.Errorf("a money-only lease has no S: %q %+v", money.ModelCost.Text, money.Sub)
	}
}

// Claim: a review of another repository's pull request ("owner/name#n") links to that repository; "PR #n" is the Monitor's own.
func TestAReviewOfAnotherRepositorysPullRequestLinksToThatRepositoryAndPlainPRIsTheMonitorsOwn(t *testing.T) {
	own := reviewRecord("r1", "plan-9-p", "PR #9", "daemon", at(10, 1), at(10, 9), 0.09, nil)
	other := reviewRecord("r2", "fomo-9-p", "owner/factory#9", "daemon", at(9, 1), at(9, 9), 0.09, nil)
	rows := historyGroup(inputs(recordsOf(own, other), ok("merged", "m", sources.MergedPullRequests{})), FilterPods, now).Rows
	if len(rows) != 2 || rows[0].URL != "https://github.com/o/r/pull/9" || rows[1].URL != "https://github.com/owner/factory/pull/9" {
		t.Errorf("the links: %+v", rows)
	}
}

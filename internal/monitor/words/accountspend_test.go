package words

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

func accountSession(harness, id, folder string, first, last time.Time, byDay days) sources.AccountSession {
	return sources.AccountSession{Harness: harness, ID: id, Folder: folder, First: first, Last: last, Read: true, Days: byDay, Providers: byDay[last.UTC().Format("2006-01-02")]}
}

func accountOf(sessions ...sources.AccountSession) sources.Account {
	return sources.Account{Known: true, Sessions: sessions}
}

func accountResult(a sources.Account) sources.Result { return ok("account", "fomo-factory account", a) }

// downAfter is the account source's reading when it failed: it keeps what it knew.
func downAfter(a sources.Account) sources.Result {
	return sources.Result{Name: "account", Label: "fomo-factory account", CantTell: true, Kept: a}
}

// Claim: each account session is one History row named by its working folder read as a Windows path (a worktree gives the plan, the clone
// `dev` gives "quick fix"), with its time first to last message, no pod, its harness, model provider and estimate (S for plan use); the same
// rows show again from what a failed reading kept, and no feed record gives none.
func TestEachAccountSessionIsOneHistoryRowNamedByItsFolderAndAFailedPullKeepsTheRows(t *testing.T) {
	when := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	day := "2026-11-25"
	worked := accountSession("claude", "c1", `C:\fomo-factory\worktrees\plan-1109-account-spend`, when, when.Add(95*time.Minute), days{day: {"anthropic": plan(6.4, true)}})
	quick := accountSession("pi", "p1", `C:\fomo-factory\dev`, when.Add(-3*time.Hour), when.Add(-150*time.Minute), days{day: {"openai": plan(0.8, true)}})
	a := accountOf(quick, worked)
	want := []string{
		"plan-1109-account-spend · Session | 25/11 10:35|01:35|–|–|CLD|ANT|~$6.40 S|",
		"quick fix · Session | 25/11 06:30|00:30|–|–|PI|OAI|~$0.80 S|",
	}
	for name, res := range map[string]sources.Result{"read": accountResult(a), "a reading failed after a good one": downAfter(a)} {
		rows := historyGroup(inputs(res, ok("merged", "m", sources.MergedPullRequests{})), FilterPods, now).Rows
		if got := tableLines(rows); !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\n got %q\nwant %q", name, got, want)
		}
		if rows[0].Hover != "plan-1109-account-spend · Session\nfomo-factory account on this PC" {
			t.Errorf("%s: hover %q", name, rows[0].Hover)
		}
	}
	idle := accountSession("opencode", "o1", `C:\fomo-factory\dev`, when, when.Add(30*time.Hour), days{day: {"other": plan(4, false)}})
	idle.Providers = days{day: {"other": plan(4, false)}}[day] // its last message day has no model call: read in full, so not partial
	if got := tableLines(historyGroup(inputs(accountResult(accountOf(idle))), FilterPods, now).Rows); len(got) != 1 || !strings.Contains(got[0], "|$4.00|") {
		t.Errorf("a fully read session is complete: %q", got)
	}
	if rows := historyGroup(inputs(ok("merged", "m", sources.MergedPullRequests{})), FilterPods, now).Rows; len(rows) != 0 {
		t.Errorf("no feed record, no account: %q", tableLines(rows))
	}
}

// Claim: today's bar adds each account session's figures of today only (one that ran across midnight adds its part of today), plan use
// striped and money plain, once however many reports carried it; the hover says the account is counted and other sessions on this PC are not.
func TestTodaysBarCountsAnAccountSessionsPartOfTodayOnceAndSaysTheAccountIsCounted(t *testing.T) {
	across := accountSession("claude", "c1", `C:\fomo-factory\worktrees\p`, modelNow.Add(-20*time.Hour), modelNow.Add(-time.Hour),
		days{"2026-12-10": {"anthropic": plan(50, true)}, "2026-12-11": {"anthropic": plan(3, true)}})
	billed := accountSession("pi", "p1", `C:\fomo-factory\dev`, modelNow.Add(-2*time.Hour), modelNow.Add(-time.Hour), days{"2026-12-11": {"openai": plan(1.5, false)}})
	bar := modelBarOf(20, accountResult(accountOf(across, billed)))
	if bar.Figure != "~$4.50 of $20.00" || bar.keyFigures() != "$0.00 | $1.50 | $0.00" {
		t.Errorf("only today's 3.00 estimate and 1.50 of money: %+v", bar)
	}
	want := []ModelPart{{"openai", false, 7.5}, {"anthropic", true, 15}} // billed money first, whatever the provider
	if !reflect.DeepEqual(bar.Parts, want) {
		t.Errorf("money plain and first, plan striped after it: %+v", bar.Parts)
	}
	if bar.Hover != "Pod sessions, reviews and map caretaker passes, and the fomo-factory account; other sessions on this PC are not in it." {
		t.Errorf("hover: %q", bar.Hover)
	}
}

// Claim: no feed record is no partial; a failed reading when nothing is known of the account is partial for every provider; one when
// something is known is partial only when what was last known can bill money, and what was known stays in the figure.
func TestAFailedAccountReadingIsPartialForEveryProviderWhenNothingIsKnownAndOtherwiseOnlyWhenItsUseCanBillMoney(t *testing.T) {
	planOnly := accountOf(accountSession("claude", "c1", `C:\fomo-factory\dev`, modelNow.Add(-time.Hour), modelNow.Add(-time.Minute), days{"2026-12-11": {"anthropic": plan(3, true)}}))
	money := accountOf(accountSession("pi", "p1", `C:\fomo-factory\dev`, modelNow.Add(-time.Hour), modelNow.Add(-time.Minute), days{"2026-12-11": {"openai": plan(2, false)}}))
	cases := map[string]struct {
		res  sources.Result
		fig  string
		keys string
	}{
		"no feed record":          {sources.Result{Name: "account", Absent: true}, "~$0.00 of $20.00", "$0.00 | $0.00 | $0.00"},
		"read, plan use only":     {accountResult(planOnly), "~$3.00 of $20.00", "$0.00 | $0.00 | $0.00"},
		"failed, nothing known":   {downAfter(sources.Account{}), "can't tell", ""},
		"failed, kept, plan only": {downAfter(planOnly), "~$3.00 of $20.00", "$0.00 | $0.00 | $0.00"},
		"failed, kept, money":     {downAfter(money), "~$2.00 of $20.00", "? | ~$2.00 | ?"},
	}
	for name, c := range cases {
		bar := modelBarOf(20, c.res)
		if bar.Figure != c.fig || (c.keys != "" && bar.keyFigures() != c.keys) {
			t.Errorf("%s: %q [%s], want %q [%s]", name, bar.Figure, bar.keyFigures(), c.fig, c.keys)
		}
	}
	if bar := modelBarOf(20, downAfter(sources.Account{}), poolWith(endedOn("r", ran("gpt-5.2", 1)))); bar.keyFigures() != "? | ~$1.00 | ?" {
		t.Errorf("an account never read marks every provider: %+v", bar.Key)
	}
}

// Claim: every reporter sends the same account-wide list, so the pods' report loop never counts a `factory-` job: the account's sessions
// count once, from its own state, however many such reports are up (fresh, stale, with figures of their own), and not partial for them.
func TestTheAccountCountsOnceHoweverManyFactoryReportsAreUp(t *testing.T) {
	account := accountOf(accountSession("claude", "c1", `C:\fomo-factory\dev`, modelNow.Add(-time.Hour), modelNow.Add(-time.Minute), days{"2026-12-11": {"anthropic": plan(3, true)}}))
	copyOf := func(job string, receivedS int64) sources.PodReport {
		r := podReport(job, "claude", false, today(map[string]sources.ModelSpend{"anthropic": plan(3, true)}))
		r.ReceivedS = receivedS
		return r
	}
	pods := reportsWith(copyOf("factory-plan-ab12", 60), copyOf("factory-plan-cd34", 30), copyOf("factory-quick-ef56", 4000))
	bar := modelBarOf(20, accountResult(account), pods)
	if bar.Figure != "~$3.00 of $20.00" || bar.keyFigures() != "$0.00 | $0.00 | $0.00" {
		t.Errorf("the account's one session, once: %+v", bar)
	}
	if rows := historyGroup(inputs(accountResult(account), pods), FilterPods, now).Rows; len(rows) != 1 {
		t.Errorf("one History row: %q", tableLines(rows))
	}
}

// Claim: a reading that says something is missing (the newest report says it is partial, its working state is stale, the state file cannot
// be read) makes the bar partial for every provider while what is known stays in the figure.
func TestAnAccountReadingThatSaysItIsPartialMakesTheBarPartial(t *testing.T) {
	account := accountOf(accountSession("claude", "c1", `C:\fomo-factory\dev`, modelNow.Add(-time.Hour), modelNow.Add(-time.Minute), days{"2026-12-11": {"anthropic": plan(3, true)}}))
	whole := modelBarOf(20, accountResult(account))
	account.Partial = true
	partial := modelBarOf(20, accountResult(account))
	if whole.keyFigures() != "$0.00 | $0.00 | $0.00" || partial.keyFigures() != "? | ? | ?" || partial.Figure != "~$3.00 of $20.00" {
		t.Errorf("whole %+v, partial %+v", whole, partial)
	}
}

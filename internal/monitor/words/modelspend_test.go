package words

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

var modelNow = time.Date(2026, 12, 11, 15, 0, 0, 0, time.UTC)

type days = map[string]map[string]sources.ModelSpend

// podReport is a session pod's last report with the day's model spend by provider (the status line's `days`).
func podReport(pod, harness string, onPlan bool, byDay days) sources.PodReport {
	return sources.PodReport{Job: pod, ReceivedS: 60, Body: &sources.PodBody{Harness: harness, OnPlan: onPlan, Days: byDay}}
}

// endedSession is a session's record that ended minutes ago, holding the report.
func endedSession(pod string, ended time.Time, report sources.PodReport) sources.PodLife {
	return sources.PodLife{V: 1, Pod: pod, Kind: "session", Ended: ended, Why: "idle", Body: report.Body}
}

func today(spend map[string]sources.ModelSpend) days { return days{"2026-12-11": spend} }

func ran(model string, usd float64) *sources.PodRan {
	return &sources.PodRan{Result: "ran", Harness: "pi", Model: model, ModelUSD: usd}
}

// leasesOf is a review pod's record holding a lease that ended an hour ago for each run.
func leasesOf(pod string, runs ...*sources.PodRan) sources.PodLife {
	l := sources.PodLife{V: 1, Pod: pod, Kind: "review", Ended: modelNow.Add(-30 * time.Minute)}
	for _, r := range runs {
		l.Uses = append(l.Uses, sources.PodUse{Plan: "plan-1", Released: modelNow.Add(-time.Hour), Ran: r})
	}
	return l
}

func endedOn(pod string, runs ...*sources.PodRan) sources.PoolPod {
	p := sources.PoolPod{Name: pod}
	for _, r := range runs {
		p.Ended = append(p.Ended, sources.EndedUse{Plan: "plan-1", Ran: r})
	}
	return p
}

// modelBarOf is the bar over the readings given, the rest answered with nothing going on.
func modelBarOf(cap float64, changes ...sources.Result) ModelBar {
	by := map[string]sources.Result{}
	for _, r := range []sources.Result{ok("spend", "Today's pod runs", sources.SpendToday{Cap: 10, ModelCap: cap}), ok("reports", "Pod reports", sources.Reports{}),
		ok("pod_records", "Pod records", sources.PodRecords{}), ok("pool", "Review pool", sources.Pool{}),
		{Name: "account", Label: "fomo-factory account", Absent: true}} { // no feed record: no account
		by[r.Name] = r
	}
	var results []sources.Result
	for _, c := range changes {
		by[c.Name] = c
	}
	for _, r := range by {
		results = append(results, r)
	}
	return Decide(results, modelNow, 0, listed).Now.Today.Model
}

func reportsWith(reports ...sources.PodReport) sources.Result {
	return ok("reports", "Pod reports", sources.Reports{Pods: reports})
}

func poolWith(pods ...sources.PoolPod) sources.Result {
	return ok("pool", "Review pool", sources.Pool{Pods: pods})
}

func TestTodaysModelSpendCountsEachPodOnceBeforeAndAfterItsRecordComesAndOnlyItsCostOfTodayAndAnUnreadFigureIsNeverZero(t *testing.T) {
	up := podReport("a", "claude", false, days{"2026-12-10": {"anthropic": {USD: 50}}, "2026-12-11": {"anthropic": {USD: 3.1}}})
	left := podReport("b", "pi", false, today(map[string]sources.ModelSpend{"openai": {USD: 1.4}}))
	review := endedOn("r1", ran("gpt-5.2", 0.6))
	before := modelBarOf(20, reportsWith(up, left), poolWith(review))
	if before.Figure != "~$5.10 of $20.00" || before.Near {
		t.Errorf("3.10 + 1.40 + 0.60, not yesterday's 50, before any record: %+v", before)
	}
	// Their records come: "b" and the review pod are in, "a" is still up. A session that ran past midnight counts only today's part,
	// one that ended yesterday nothing, and the pool still lists the review's lease until its pod goes.
	records := ok("pod_records", "Pod records", sources.PodRecords{Records: []sources.PodLife{
		endedSession("b", modelNow.Add(-time.Minute), left), leasesOf("r1", ran("gpt-5.2", 0.6)),
		endedSession("c", modelNow.Add(-14*time.Hour-30*time.Minute), podReport("c", "pi", false, days{"2026-12-10": {"openai": {USD: 9}}, "2026-12-11": {"openai": {USD: 0.4}}})),
		endedSession("d", modelNow.Add(-20*time.Hour), podReport("d", "pi", false, days{"2026-12-10": {"openai": {USD: 9}}}))}})
	if after := modelBarOf(20, reportsWith(up, left), records, poolWith(review)); after.Figure != "~$5.50 of $20.00" {
		t.Errorf("each pod once after its record comes (b and r1 again would be $7.50): %+v", after)
	}
	// A record whose report holds no figure for today is partly known, a pod with none at all is not known: never $0.
	noFigure := ok("pod_records", "Pod records", sources.PodRecords{Records: []sources.PodLife{
		endedSession("e", modelNow.Add(-time.Hour), podReport("e", "pi", false, days{"2026-12-10": {"openai": {USD: 9}}})), {V: 1, Pod: "f", Kind: "session", Ended: modelNow.Add(-time.Hour)}}})
	if bar := modelBarOf(20, noFigure, poolWith(endedOn("r2", ran("gpt-5.2", 1)))); bar.Figure != "~$1.00 of $20.00" || bar.keyFigures() != "? | ~$1.00 | ?" {
		t.Errorf("a session with no figure for today is not $0: %+v", bar)
	}
	if bar := modelBarOf(20, noFigure); bar.Figure != "can't tell" {
		t.Errorf("nothing known at all: %+v", bar)
	}
}

func TestSubscriptionUseOfClaudeAndChatGPTIsStripedInTheBarAndInTheCapFigureButNotInTheTotalsUnderIt(t *testing.T) {
	claude := &sources.PodRan{Result: "ran", Harness: "claude", Model: "claude-opus-5", ModelUSD: 14.5} // a lease's run on Claude Code: marked by its harness
	pool := poolWith(endedOn("r", ran("claude-opus-5", 1), claude, ran("gpt-5.2", 8.9)))
	// A pod report's plan-use entries, Anthropic's and OpenAI's alike, by their own marks.
	pod := podReport("a", "pi", false, today(map[string]sources.ModelSpend{"anthropic": plan(2, true), "openai": plan(3, true)}))
	bar := modelBarOf(60, pool, reportsWith(pod))
	if bar.Figure != "~$29.40 of $60.00" || bar.Near || bar.Label != "Today's model spend" {
		t.Errorf("money 9.90 + estimates 14.50, 2 and 3: %+v", bar)
	}
	if bar.keyFigures() != "$1.00 | $8.90 | $0.00" {
		t.Errorf("the totals under the bar are real money only: %+v", bar.Key)
	}
	want := []ModelPart{{"anthropic", false, 1.7}, {"openai", false, 14.8}, {"anthropic", true, 27.5}, {"openai", true, 5}}
	if !reflect.DeepEqual(bar.Parts, want) {
		t.Errorf("all billed money first, then every estimate striped, each in provider order: %+v", bar.Parts)
	}
	seenStripe := false
	for _, p := range bar.Parts {
		if p.Striped {
			seenStripe = true
		} else if seenStripe {
			t.Errorf("billed money after a striped part: %+v", bar.Parts)
		}
	}
	if only := modelBarOf(60, reportsWith(pod)); only.keyFigures() != "$0.00 | $0.00 | $0.00" || only.Figure != "~$5.00 of $60.00" {
		t.Errorf("a provider read in full with only plan use is $0.00 under the bar: %+v", only)
	}
}

func TestALeaseWhoseRanRecordNamesTheSubscriptionIsAnEstimateAndAPaidOneIsMoney(t *testing.T) {
	onPlan := &sources.PodRan{Result: "ran", Harness: "pi", Model: "gpt-5.2", ModelUSD: 3, Route: "subscription"} // a review on the ChatGPT login
	paid := &sources.PodRan{Result: "ran", Harness: "pi", Model: "gpt-5.2", ModelUSD: 2, Route: "paid"}
	older := ran("gpt-5.2", 1) // a lease from before the route was recorded is billed, as before
	bar := modelBarOf(60, poolWith(endedOn("r", onPlan, paid, older)))
	if bar.Figure != "~$6.00 of $60.00" || bar.keyFigures() != "$0.00 | $3.00 | $0.00" {
		t.Errorf("the estimate 3 is in the figure only, the money 2 and 1 under the bar: %+v", bar)
	}
	if want := []ModelPart{{"openai", false, 5}, {"openai", true, 5}}; !reflect.DeepEqual(bar.Parts, want) {
		t.Errorf("billed money, then the subscription's estimate striped: %+v", bar.Parts)
	}
}

func TestTheBarTurnsRedFromTheCapOnMoneyPlusEstimatesAndNotBefore(t *testing.T) {
	sub := func(usd float64) sources.Result {
		return poolWith(endedOn("r", ran("gpt-5.2", 5), &sources.PodRan{Result: "ran", Harness: "claude", Model: "claude-opus-5", ModelUSD: usd}))
	}
	if bar := modelBarOf(20, sub(15)); !bar.Near || bar.Figure != "~$20.00 of $20.00" {
		t.Errorf("5 money and 15 estimate reach the cap: %+v", bar)
	}
	if bar := modelBarOf(20, sub(14.99)); bar.Near {
		t.Errorf("under the cap: %+v", bar)
	}
}

func (b ModelBar) keyFigures() string {
	var figures []string
	for _, k := range b.Key {
		figures = append(figures, k.Figure)
	}
	return strings.Join(figures, " | ")
}

func TestAFigureKnownInPartReadsTildeAndOneNotKnownAtAllCantTellNeverZero(t *testing.T) {
	billedOpenAI := podReport("a", "pi", false, today(map[string]sources.ModelSpend{"openai": {USD: 1}}))
	cases := map[string]struct {
		changes []sources.Result
		want    string
		key     string // the key's figures (Anthropic, OpenAI, Other), when the case pins them
	}{
		"a model with no price": {[]sources.Result{reportsWith(podReport("a", "pi", false, today(map[string]sources.ModelSpend{"openai": {USD: 0.5, Unpriced: true}})))},
			"~$0.500 of $20.00", "$0.00 | ~$0.500 | $0.00"},
		"a lease of unknown cost":        {[]sources.Result{poolWith(endedOn("r", ran("gpt-5.2", 2), nil))}, "~$2.00 of $20.00", "? | ~$2.00 | ?"},
		"a run that cost nothing known":  {[]sources.Result{poolWith(endedOn("r", ran("gpt-5.2", 2), ran("gpt-5.2", 0)))}, "~$2.00 of $20.00", "$0.00 | ~$2.00 | $0.00"},
		"a run that did not run":         {[]sources.Result{poolWith(endedOn("r", ran("gpt-5.2", 2), &sources.PodRan{Result: "not run"}))}, "~$2.00 of $20.00", "$0.00 | $2.00 | $0.00"},
		"nothing but unknown costs":      {[]sources.Result{poolWith(endedOn("r", nil))}, "can't tell", ""},
		"sources unread, no session":     {[]sources.Result{failed("spend", "s", "down")}, "can't tell · down", ""},
		"not asked yet":                  {[]sources.Result{pending("spend", "s")}, "checking…", ""},
		"unread, a session read":         {[]sources.Result{failed("spend", "s", "down"), reportsWith(billedOpenAI)}, "~$1.00", "? | ~$1.00 | ?"},
		"the reports unread":             {[]sources.Result{failed("reports", "r", ""), poolWith(endedOn("r", ran("gpt-5.2", 1)))}, "~$1.00 of $20.00", "? | ~$1.00 | ?"},
		"the records unread":             {[]sources.Result{failed("pod_records", "r", "")}, "can't tell", ""},
		"a session with no figure today": {[]sources.Result{reportsWith(podReport("a", "pi", false, nil)), poolWith(endedOn("r", ran("gpt-5.2", 1)))}, "~$1.00 of $20.00", "? | ~$1.00 | ?"},
		"nothing spent, all read":        {nil, "~$0.00 of $20.00", "$0.00 | $0.00 | $0.00"},
	}
	for name, c := range cases {
		bar := modelBarOf(20, c.changes...)
		if bar.Figure != c.want {
			t.Errorf("%s: %q, want %q", name, bar.Figure, c.want)
		}
		if got := bar.keyFigures(); c.key != "" && got != c.key {
			t.Errorf("%s: key %q, want %q", name, got, c.key)
		}
	}
}

func TestASessionOnThePlanAddsNoMoneyToTheTotalsOnlyAnEstimateToTheBar(t *testing.T) {
	spend := today(map[string]sources.ModelSpend{"openai": {USD: 7}})
	billed, onPlan := podReport("a", "pi", false, spend), podReport("b", "pi", true, spend)
	if bar := modelBarOf(20, reportsWith(billed, onPlan)); bar.Figure != "~$14.00 of $20.00" || bar.keyFigures() != "$0.00 | $7.00 | $0.00" {
		t.Errorf("the billed pod is money, the plan pod an estimate: %+v", bar)
	}
	record := endedSession("c", modelNow.Add(-time.Minute), onPlan)
	if bar := modelBarOf(20, ok("pod_records", "Pod records", sources.PodRecords{Records: []sources.PodLife{record}})); bar.Figure != "~$7.00 of $20.00" || bar.keyFigures() != "$0.00 | $0.00 | $0.00" {
		t.Errorf("a record's report on the plan likewise: %+v", bar)
	}
	// A report gone stale (a pod that stopped reporting) taints the totals only when it holds money, or nothing known; a plan pod's money is $0 whenever.
	stale := func(r sources.PodReport) sources.PodReport { r.ReceivedS = 3600; return r }
	if bar := modelBarOf(20, reportsWith(stale(onPlan))); bar.Figure != "~$7.00 of $20.00" || bar.keyFigures() != "$0.00 | $0.00 | $0.00" {
		t.Errorf("a stale report that is all plan use counts as known: %+v", bar)
	}
	if bar := modelBarOf(20, reportsWith(stale(billed))); bar.Figure != "~$7.00 of $20.00" || bar.keyFigures() != "? | ~$7.00 | ?" {
		t.Errorf("a stale report with money is a part: %+v", bar)
	}
	// A Claude pod whose usage could not be read reports no providers and no days: its plan mark is its primary harness's, not a known $0.
	if bar := modelBarOf(20, reportsWith(sources.PodReport{Job: "u", ReceivedS: 60, Body: &sources.PodBody{Harness: "claude", OnPlan: true}})); bar.Figure != "can't tell" {
		t.Errorf("an unread plan pod is not $0: %+v", bar)
	}
}

// plan is a provider entry's own mark.
func plan(usd float64, on bool) sources.ModelSpend { return sources.ModelSpend{USD: usd, Plan: &on} }

func TestEachProviderEntrysOwnMarkDecidesWhatCountsWhateverTheSessionsHarness(t *testing.T) {
	// A Claude session on the paid route: Anthropic plan use, OpenAI money. The top-level plan (true) must not hide the money.
	mixed := podReport("a", "claude", true, today(map[string]sources.ModelSpend{"anthropic": plan(14.5, true), "openai": plan(3, false)}))
	if bar := modelBarOf(20, reportsWith(mixed)); bar.Figure != "~$17.50 of $20.00" || bar.keyFigures() != "$0.00 | $3.00 | $0.00" {
		t.Errorf("only the money entry counts: %+v", bar)
	}
	record := endedSession("c", modelNow.Add(-time.Minute), mixed)
	if bar := modelBarOf(20, ok("pod_records", "Pod records", sources.PodRecords{Records: []sources.PodLife{record}})); bar.Figure != "~$17.50 of $20.00" {
		t.Errorf("a record's report likewise: %+v", bar)
	}
	// A PI pod on the subscription: its OpenAI use is plan use, and an unpriced model of it leaves the figure known; the hover says the estimate is only part.
	piPlan := podReport("b", "pi", false, today(map[string]sources.ModelSpend{"openai": {USD: 0, Unpriced: true, Plan: &[]bool{true}[0]}}))
	if bar := modelBarOf(20, reportsWith(piPlan)); bar.Figure != "~$0.00 of $20.00" || bar.keyFigures() != "$0.00 | $0.00 | $0.00" || !strings.Contains(bar.Hover, "only part") {
		t.Errorf("an unpriced plan model is not an unknown money figure; the hover says the estimate is only part (decision 17: partial never in the figure): %+v", bar)
	}
	// The same unpriced model on the paid route is.
	if bar := modelBarOf(20, reportsWith(podReport("d", "pi", false, today(map[string]sources.ModelSpend{"openai": {USD: 0, Unpriced: true, Plan: &[]bool{false}[0]}})))); bar.Figure != "can't tell" {
		t.Errorf("an unpriced money model is not known, never $0: %+v", bar)
	}
}

// Claim: on a day with money and subscription use from both providers, all billed parts come before any striped one, in the bar the page
// draws, at either side of the cap; OpenAI's money known in part reads "~$4.00", never "at least".
func TestAMixedDayDrawsAllBilledMoneyBeforeAnyEstimateAtEitherSideOfTheCap(t *testing.T) {
	pod := podReport("a", "pi", false, today(map[string]sources.ModelSpend{"anthropic": plan(6, false), "openai": plan(3, true)}))
	claude := &sources.PodRan{Result: "ran", Harness: "claude", Model: "claude-opus-5", ModelUSD: 9}
	pool := poolWith(endedOn("r", claude, ran("gpt-5.2", 4), ran("gpt-5.2", 0))) // an OpenAI run that cost nothing known: its money is "~$4.00"
	bars := map[string]ModelBar{"normal": modelBarOf(100, pool, reportsWith(pod)), "near": modelBarOf(20, pool, reportsWith(pod))}
	for name, bar := range bars {
		kinds := []string{}
		for _, p := range bar.Parts {
			kinds = append(kinds, p.Kind+map[bool]string{false: "", true: " striped"}[p.Striped])
		}
		if strings.Join(kinds, ", ") != "anthropic, openai, anthropic striped, openai striped" || bar.Near != (name == "near") || bar.keyFigures() != "$6.00 | ~$4.00 | $0.00" {
			t.Errorf("%s: %v near=%v", name, kinds, bar.Near)
		}
	}
}

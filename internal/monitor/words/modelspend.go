package words

import (
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

// Today's model spend by provider (the Now tab's second bar): the sessions, review runs and map caretaker passes of the pods' records,
// what the pods still up say and the fomo-factory account's sessions. A figure not known is "can't tell"; one known in part is still "~$X" (owner, 2026-12-14: "~", never "at least"); never $0. Subscription use (Claude and ChatGPT alike) counts as an estimate, striped, after every provider's billed money. Nothing stops at the cap.

var modelProviders = [][2]string{{"anthropic", "Anthropic"}, {"openai", "OpenAI"}, {"other", "Other"}}

// ModelPart is one share of the bar: a provider's billed money, or its subscription's estimate (striped).
type ModelPart struct {
	Kind    string  `json:"kind"`
	Striped bool    `json:"striped"`
	Percent float64 `json:"percent"`
}

// ModelKey is one provider's billed money under the bar; an estimate is never in it.
type ModelKey struct {
	Kind   string `json:"kind"`
	Label  string `json:"label"`
	Figure string `json:"figure"`
}

// ModelBar is today's model spend, money plus estimates, against MODEL_DAILY_CAP_USD; Near is true from the cap (the bar goes red).
type ModelBar struct {
	Label  string      `json:"label"`
	Figure string      `json:"figure"`
	Hover  string      `json:"hover"`
	Near   bool        `json:"near"`
	Parts  []ModelPart `json:"parts"`
	Key    []ModelKey  `json:"key"`
}

const modelLabel = "Today's model spend"

// dayRuns are one pod's costs for the day, by provider: an entry marked plan use is a subscription's estimate, not money
// (sources.EntryRun). A report holds the day's figures of today and yesterday: a pod's whole part of an earlier day
// is not in a report of today. A report from before the days that says the plan is all plan use has nothing to count.
func dayRuns(b *sources.PodBody, day string) (runs []sources.ModelRun, known bool) {
	if b == nil {
		return nil, false
	}
	// A claude pod's report with no providers and no figure is an unreadable one (model-use status leaves them out): its plan mark says only how the primary harness runs.
	if b.LegacyAllPlan() {
		return nil, true
	}
	spend, known := b.Days[day]
	for _, id := range modelProviders {
		if p, ok := spend[id[0]]; ok {
			runs = append(runs, sources.EntryRun(id[0], p, b.PlanOf(p)))
		}
	}
	return runs, known
}

// useRun is the model cost of one lease of a review pod. ok is false for a run that did not run and billed nothing (a failed one can
// bill). A lease its holder said nothing of, or a run that cost nothing known, is a run of no known cost: never $0.
func useRun(ran *sources.PodRan) (run sources.ModelRun, ok bool) {
	switch {
	case ran == nil:
		return sources.ModelRun{Partial: true}, true
	case ran.Result == "not run" && ran.ModelUSD <= 0:
		return run, false
	case ran.ModelUSD == 0: // a model ran and cost nothing known: more likely a model with no price
		provider := sources.ProviderOfModel(ran.Model)
		if provider == "" {
			provider = "other"
		}
		return sources.ModelRun{Provider: provider, Partial: true, Subscription: sources.OnSubscription(ran.Harness, ran.Route)}, true
	}
	return sources.ModelRunOf(&ran.ModelUSD, ran.Harness, ran.Route, ran.Model), true
}

// podModelRuns are the day's model costs of the pods: each pod once, whether its record is in or not. A pod's record has its report
// and its leases; until it is read, a session counts from its own report, and a review or an audit from the lease the pool lists as
// ended. partial: something is not known for any provider (a source not read, a session with no figure for the day).
func podModelRuns(in Inputs, now time.Time) (runs []sources.ModelRun, partial bool) {
	day := now.UTC().Format("2006-01-02")
	recorded := map[string]bool{}
	if !in.PodRecords.OK() { // a project's records that cannot be read may hold a use of today
		partial = true
	}
	var records []sources.PodLife
	for _, p := range in.PodRecords.V {
		partial = partial || p.Unread > 0 // a listed record not read yet may hold a use of today
		records = append(records, p.Records...)
	}
	for _, l := range records {
		recorded[l.Pod] = true
		if l.Session() {
			if l.Ended.UTC().Format("2006-01-02") < day {
				continue
			}
			got, known := dayRuns(l.Body, day)
			runs, partial = append(runs, got...), partial || !known
			continue
		}
		for _, u := range l.Uses {
			end := l.Ended
			if !u.Released.IsZero() {
				end = u.Released
			}
			if run, ran := useRun(u.Ran); ran && end.UTC().Format("2006-01-02") == day {
				runs = append(runs, run)
			}
		}
	}
	got, unknown := accountModelRuns(in, day)
	runs, partial = append(runs, got...), partial || unknown
	if !in.Reports.OK() {
		partial = true
	}
	for _, p := range in.Reports.V.Pods {
		if strings.HasPrefix(p.Job, sources.AccountJobPrefix) { // the account counts through its own state, once, however many sessions report it
			continue
		}
		if recorded[p.Job] || now.Add(-time.Duration(p.ReceivedS)*time.Second).UTC().Format("2006-01-02") < day {
			continue
		}
		got, known := dayRuns(p.Body, day)
		// a pod that stopped reporting may have spent since, unless its route cannot bill money (on the plan, every entry plan use)
		runs, partial = append(runs, got...), partial || !known || (p.ReceivedS > reportStaleS && p.Body != nil && p.Body.CanSpendMoney())
	}
	for _, p := range in.Pool.V.Pods { // a session pod up with no report today has a spend no one told
		if p.Kind != "" && !recorded[p.Name] && in.Reports.V.Of(p.Name) == nil {
			partial = true
		}
	}
	pool := in.Pool.V
	if !in.Pool.OK() { // the uses it listed before are still known; the ones it would list now are not
		partial, pool = true, in.PoolKept
	}
	for _, u := range pool.Uses() {
		if recorded[u.Pod] || u.FirstSeen(now).UTC().Format("2006-01-02") != day { // a use counts on the day it was first seen
			continue
		}
		if run, ran := useRun(u.Ran); ran {
			runs = append(runs, run)
		}
	}
	return runs, partial
}

type providerSums struct {
	billed, subscription float64
	partial              bool // something of this provider is not known
}

func modelBar(in Inputs, now time.Time) ModelBar {
	r := in.Spend
	runs, partial := podModelRuns(in, now)
	hover := "Pod sessions, reviews and map caretaker passes, and the fomo-factory account; other sessions on this PC are not in it."
	var cap float64
	everyProvider := partial // what is not known may be any provider's: a pod with no figure, a source not read, a run of no provider
	if r.OK() {
		cap = r.V.ModelCap
	} else {
		everyProvider = true
	}
	sums, total, estimateUnknown := map[string]*providerSums{}, 0.0, false
	for _, run := range runs {
		if run.Provider == "" {
			everyProvider = everyProvider || run.MoneyPartial()
			continue
		}
		if sums[run.Provider] == nil {
			sums[run.Provider] = &providerSums{}
		}
		sums[run.Provider].partial = sums[run.Provider].partial || run.MoneyPartial()
		if run.Subscription {
			estimateUnknown = estimateUnknown || run.Partial
			sums[run.Provider].subscription += run.USD
		} else {
			sums[run.Provider].billed += run.USD
		}
		total += run.USD
	}
	partial = everyProvider
	for _, sum := range sums {
		partial = partial || sum.partial
	}
	bar := ModelBar{Label: modelLabel, Hover: hover, Parts: []ModelPart{}, Key: []ModelKey{}}
	if partial && total == 0 {
		bar.Figure = unread(r)
		if r.OK() {
			bar.Figure = unread(in.PodRecords)
			if in.PodRecords.OK() {
				bar.Figure = CantTell("")
			}
		}
		return bar
	}
	scale := max(cap, total)
	for _, id := range modelProviders {
		if sums[id[0]] == nil {
			sums[id[0]] = &providerSums{}
		}
		sum := sums[id[0]]
		sum.partial = sum.partial || everyProvider
		bar.Key = append(bar.Key, modelKey(id, *sum))
	}
	// All billed money first, then every subscription's estimate, each in its provider's order.
	for _, striped := range []bool{false, true} {
		for _, id := range modelProviders {
			usd := sums[id[0]].billed
			if striped {
				usd = sums[id[0]].subscription
			}
			if usd > 0 {
				bar.Parts = append(bar.Parts, ModelPart{id[0], striped, roundEven(usd/scale*1000) / 10})
			}
		}
	}
	bar.Figure = "~" + Money(total) // every model figure is an estimate; what is not known stays in the hover and the key
	if partial {
		bar.Hover += " Partly known: a source could not be read, a model has no price or a run's cost is not known."
	}
	if estimateUnknown {
		bar.Hover += " A subscription's estimate is only part: a model has no price."
	}
	if cap > 0 {
		bar.Figure += " of " + Money(cap)
		bar.Near = total >= cap-1e-9
	}
	return bar
}

// modelKey is a provider's billed money: "~$X" when some of it is not known, "?" when none of it is (never $0).
func modelKey(id [2]string, sum providerSums) ModelKey {
	if sum.partial && sum.billed == 0 {
		return ModelKey{Kind: id[0], Label: id[1], Figure: "?"}
	}
	figure := Money(sum.billed)
	if sum.partial {
		figure = "~" + figure
	}
	return ModelKey{Kind: id[0], Label: id[1], Figure: figure}
}

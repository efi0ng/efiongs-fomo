package words

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

// The pods of the History table: every pod the Droplet rented leaves a record, and the rows read from it. A
// session is a pod; a review or a map caretaker pass is one lease of a review pod, so a pod that served several is several rows. A figure the
// record does not hold is "?"; one it holds in part is ">" (a model figure "~$X"). The record says where the request came from and why the pod ended: that
// is the hover over the row's name.

// Pods' own words for the kind of row, after the name.
const (
	noteSession = "Session"
	noteReview  = "Review"
	noteAudit   = "Audit"
)

const (
	subscription    = "On a subscription"
	planUse         = "On your subscription: an estimate of the plan's use at list prices, not billed"
	moneyUse        = "Billed by token to your key: the harness's own figure, else the tokens at the model's list price"
	moneyAndPlanUse = "Money (billed by token to your key) plus an estimate of the plan's use (S), which is not billed"
	nothingTold     = "Not known: its holder told the pool nothing of the run"
	stillUp         = "Its record is not in yet: the time is when it was first seen."
)

var originWords = map[string]string{"session": "Session", "daemon": "Daemon", "schedule": "Schedule"}

// pullOfOrigin reads a lease's "asked for": "PR #n" is the Monitor's own repository (older leases and its own reviews), "owner/name#n" another's.
var pullOfOrigin = regexp.MustCompile(`^(?:PR #|([\w.-]+/[\w.-]+)#)(\d+)$`)

func whenCell(at time.Time, now time.Time) HistoryCell {
	return HistoryCell{Text: at.In(now.Location()).Format("02/01 15:04")}
}

// podHover is the row's heading with, under it, where the pod's request came from and why the pod ended ("Session on HOST for
// PLAN-1. Removed: idle."). What the record does not say reads "unknown".
func podHover(row HistoryRow, o sources.PodOrigin, why string) HistoryRow {
	row = headed(row)
	from := "Origin unknown."
	if by := originWords[o.By]; by != "" {
		from = by + " on " + orUnknown(o.Machine) + " for " + orUnknown(o.For) + "."
	}
	row.Hover += "\n" + from + " Removed: " + orUnknown(why) + "."
	return row
}

func orUnknown(s string) string {
	if s == "" {
		return "unknown"
	}
	return s
}

// modelFigure is a session's model cost: the sum over the money entries of the providers of its last report (a plan entry is no money). known
// is false without a report of it (and when no model has a price); partial when a money model has no price, or the report holds no
// figures for the day the pod ended on, so it came before the pod's end. A zero `ended` is a report that holds every day of its use (an
// account session read in full): no day is missing.
func modelFigure(b *sources.PodBody, ended time.Time) (spend sources.PodSpend, known, partial bool) {
	if b == nil || len(b.Providers) == 0 {
		return sources.PodSpend{}, false, false
	}
	spend = b.Spend()
	_, today := b.Days[ended.UTC().Format("2006-01-02")]
	today = today || ended.IsZero()
	partial = spend.Partial || !today
	if spend.Plan && !spend.Money && spend.PlanUnpriced && spend.PlanUSD == 0 { // plan use of a model with no price: not known, never ~$0.00
		return spend, false, partial
	}
	return spend, spend.USD > 0 || !partial, partial
}

// modelProviderOf is the provider that cost the most (ties in the order Anthropic, OpenAI, other); "" when none is named.
func modelProviderOf(b *sources.PodBody) string {
	best, most := "", -1.0
	if b == nil {
		return best
	}
	for _, id := range []string{"anthropic", "openai", "other"} {
		if p, ok := b.Providers[id]; ok && p.USD > most {
			best, most = id, p.USD
		}
	}
	return best
}

// modelCostCell is a session's model cost cell from its report: "~$X S" for plan use only, "~$X + ~$Y S" for both, a money figure
// else; "?" when not known, "~" before a figure known in part (never ">"). ended is the day whose figures the report must hold; claude marks every
// figure an estimate; why says what a figure known in part lacks.
func modelCostCell(b *sources.PodBody, ended time.Time, claude bool, why string) HistoryCell {
	spend, known, partial := modelFigure(b, ended)
	text := tableMoney(spend.USD)
	if claude || spend.Plan {
		text = "~" + text
	}
	if spend.Plan && spend.Money {
		plan := "~" + tableMoney(spend.PlanUSD)
		switch {
		case spend.PlanUnpriced && spend.PlanUSD == 0: // a plan model with no price is not $0
			plan = "?"
		case spend.PlanUnpriced:
			partial = true
		}
		text += " + " + plan + " S"
	}
	cell := figureOf(text, known, false, why)
	if known && partial { // an estimate known in part is still "~$X", never ">" (owner, 2026-12-14)
		cell = HistoryCell{Text: "~" + strings.TrimPrefix(text, "~"), Hover: "Partly known: " + partialWhy(why)}
	}
	if known && !partial {
		cell.Hover = moneyUse
		if spend.Plan {
			cell.Hover = moneyAndPlanUse
		}
	}
	if b != nil {
		if only := b.Spend(); only.Plan && !only.Money && !(only.PlanUnpriced && only.PlanUSD == 0) {
			cell = HistoryCell{Text: "~" + tableMoney(only.PlanUSD) + " S", Hover: planUse}
			if only.PlanUnpriced { // a plan model with no price: the figure is known in part
				cell.Hover = "Partly known: " + partialWhy(why)
			}
		}
	}
	return cell
}

// subCell is the Sub column's mark of a row on a subscription: "S" once on the row, so none when the model cost cell already ends in S.
func subCell(modelCost HistoryCell) HistoryCell {
	if strings.HasSuffix(modelCost.Text, " S") {
		return HistoryCell{}
	}
	return HistoryCell{Text: "S", Hover: subscription}
}

// sessionEntry is a session's row from its record.
func sessionEntry(in Inputs, project string, l sources.PodLife, now time.Time) timelineEntry {
	b := l.Body
	name, origin, harness := l.Pod, sources.PodOrigin{}, ""
	for i, u := range l.Uses {
		if i == 0 {
			origin = u.Origin
		}
		if name == l.Pod && u.Plan != "" {
			name = u.Plan
		}
		if _, known := harnessWords[u.Branch]; harness == "" && known { // a dev pod's lease names its harness
			harness = u.Branch
		}
	}
	if b != nil && b.Harness != "" {
		harness = b.Harness
	}
	var seconds, rent *float64
	if !l.Asked.IsZero() && !l.Ended.Before(l.Asked) {
		sec := l.Ended.Sub(l.Asked).Seconds()
		seconds = &sec
		if l.PricePerHour > 0 {
			rent = l.RentUSD
		}
	}
	claude := harness == "claude"
	row := HistoryRow{Name: name, Note: noteSession, When: whenCell(l.Ended, now), Time: timeCell(seconds, false, ""),
		Pod: codeCell(providerWords, l.Provider), PodCost: moneyCell(rent, false, "Not known: no price or no start"),
		Harness: codeCell(harnessWords, harness), Model: modelProviderCell(modelProviderOf(b))}
	row.ModelCost = modelCostCell(b, l.Ended, claude, "no price for a money model, or no report at the pod's end")
	if claude {
		row.Sub = subCell(row.ModelCost)
	}
	return timelineEntry{at: l.Ended.UTC().Format(time.RFC3339), row: inProject(in, podHover(row, origin, l.Why), project), kinds: kindPod}
}

// podUse is one lease of a review pod: from its record, or, until the record is read, from the pool's list of the pod still up.
type podUse struct {
	pod, provider, why string // why is empty while the pod is up
	use                sources.PodUse
	ended              time.Time // when the pod ended; zero while it is up
	live               bool      // from the pool's list: its record is not read yet
	seen               time.Time // live: when it was first listed, which is its row's time
	taken              bool      // a sweep's row has it
	project, repo      string    // the listed project and its repository the record is of; empty for a use only the pool lists
}

func (u *podUse) audit() bool { return sources.IsCaretakerPlan(u.use.Plan) }

// independent is a lease that is not a scheduled sweep's: a trial, or one its record says another caller asked for.
func (u *podUse) independent() bool { return u.use.Trial || (!u.live && u.use.Origin.By != "schedule") }

// podUsesOf are the leases of the review pods in the records and, for a pod whose record is not read yet, the leases the pool lists
// as ended, or listed before and no longer does. A pod counts once: a record in hand takes the place of the pool's list.
func podUsesOf(in Inputs, now time.Time) []*podUse {
	var out []*podUse
	recorded := map[string]bool{}
	for _, p := range in.PodRecords.V {
		for _, l := range p.Records {
			recorded[l.Pod] = true
			if l.Session() || strings.HasSuffix(l.Kind, "landing") { // a landing's pod is paid on its merge row (its cost counts once)
				continue
			}
			for _, u := range l.Uses {
				out = append(out, &podUse{pod: l.Pod, provider: l.Provider, why: l.Why, use: u, ended: l.Ended, project: p.Project, repo: p.Repo})
			}
		}
	}
	if in.Pool.OK() {
		for _, u := range in.Pool.V.Uses() {
			if !recorded[u.Pod] {
				out = append(out, &podUse{pod: u.Pod, provider: u.Provider, live: true, seen: u.FirstSeen(now),
					use: sources.PodUse{Plan: u.Plan, Branch: u.Branch, Run: u.Run, CostUSD: u.Cost, Trial: u.Trial, Ran: u.Ran}})
			}
		}
	}
	return out
}

// ranCells fill a lease's harness, model and model cost from what its holder told the pool of the run.
func ranCells(row HistoryRow, ran *sources.PodRan) HistoryRow {
	if ran == nil {
		row.Harness, row.Model, row.ModelCost = unknownCell(""), unknownCell(""), unknownCell(nothingTold)
		return row
	}
	row.Harness, row.Model = codeCell(harnessWords, ran.Harness), modelProviderCell(sources.ProviderOfModel(ran.Model))
	switch {
	case ran.Result == "ran" && ran.ModelUSD == 0: // a model ran: a cost of nothing is more likely a model with no price
		row.ModelCost = unknownCell("Not known: the run reported no cost")
	default:
		row.ModelCost = moneyCell(&ran.ModelUSD, false, "")
	}
	if sources.OnSubscription(ran.Harness, ran.Route) {
		row.Sub = subCell(row.ModelCost)
	}
	return row
}

// useCells fill the cells of a lease that the record or the pool's list gives.
func useCells(row HistoryRow, u *podUse) HistoryRow {
	row.Pod = codeCell(providerWords, u.provider)
	cost := u.use.CostUSD
	row.PodCost = moneyCell(&cost, false, "")
	return ranCells(row, u.use.Ran)
}

// useEntry is a lease as a row of its own: a review, or a map caretaker pass no sweep's row has.
func useEntry(in Inputs, u *podUse, now time.Time) timelineEntry {
	note, name := noteReview, u.use.Plan
	if u.audit() {
		note, name = noteAudit, "Map caretaker"
	}
	if u.use.Trial {
		note += " · trial"
	}
	if u.use.Ran != nil && u.use.Ran.Result == "not run" {
		note += " · not run"
	}
	row := HistoryRow{Name: name, Note: note}
	if m := pullOfOrigin.FindStringSubmatch(u.use.Origin.For); m != nil && !u.audit() {
		number, _ := strconv.Atoi(m[2])
		where := u.repo
		if m[1] != "" {
			where = m[1]
		}
		if row.Name == "" {
			row.Name = historyName(number, "")
			if m[1] != "" {
				row.Name = m[1] + row.Name
			}
		}
		if where != "" {
			row.URL = fmt.Sprintf("https://github.com/%s/pull/%d", where, number)
		}
	}
	if row.Name == "" {
		row.Name = u.pod
	}
	end := u.ended
	if !u.use.Released.IsZero() {
		end = u.use.Released
	}
	if u.live {
		end = u.seen
	}
	row.When = whenCell(end, now)
	if !u.use.Granted.IsZero() && !end.Before(u.use.Granted) {
		sec := end.Sub(u.use.Granted).Seconds()
		row.Time = timeCell(&sec, false, "")
	} else {
		row.Time = unknownCell("")
	}
	row = useCells(row, u)
	if u.live { // the pool's list gives no origin and no times
		row = headed(row)
		row.Hover += "\n" + stillUp
	} else {
		row = podHover(row, u.use.Origin, u.why)
	}
	return timelineEntry{at: end.UTC().Format(time.RFC3339), row: inProject(in, row, u.project), kinds: kindPod}
}

// useEntries are the rows of the leases no sweep's row has taken. While a map caretaker pass's sweep is not joined to a record, the pool's
// ended audit would show as a second row of the same run: it waits for the record.
func useEntries(in Inputs, uses []*podUse, join *auditJoin, now time.Time) []timelineEntry {
	var out []timelineEntry
	for _, u := range uses {
		if u.taken || (u.live && u.audit() && !u.use.Trial && join.hides(u)) {
			continue
		}
		out = append(out, useEntry(in, u, now))
	}
	return out
}

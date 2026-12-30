package words

import (
	"fmt"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/results"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

// subjects are what a command on a runner is called in a line: lower case in a sentence, capitalised at its start.
var subjects = map[string]string{"droplet": "the Droplet"}

// subjectOf is what a command's target is called in a sentence and at its start: a product box by its own name, as it is.
func subjectOf(target string) (subject, atStart string, ok bool) {
	if name, box := strings.CutPrefix(target, ProductBoxPrefix); box && name != "" {
		return name, name, true
	}
	subject, ok = subjects[target]
	if ok {
		atStart = strings.ToUpper(subject[:1]) + subject[1:]
	}
	return subject, atStart, ok
}

// Run is one of the header's three counts of today.
type Run struct {
	Kind  string `json:"kind"`
	Label string `json:"label"`
	Count string `json:"count"`
}

// spendKinds are the bar's parts and the header's counts, in this order. "Other" is the scheduled runs (full suites and the map
// caretaker); its id stays "scheduled" because "other" is a class of the model bar.
var spendKinds = [][2]string{{"merges", "Merges"}, {"tests", "Tests"}, {"scheduled", "Other"}}

// runsToday is the header's three counts, each in the state of its own reading. Merges counts the pull requests merged, by anyone,
// so it comes from the merged readings and not from the landing's runs, which are the bar's Merges money.
func runsToday(in Inputs) []Run {
	counts := map[string]string{
		"merges":    countOf(in.Merged, mergedOn(in.Merged.V, in.Now)),
		"tests":     countOf(in.Spend, kindOf(in.Spend.V, "tests").Runs),
		"scheduled": countOf(in.Spend, kindOf(in.Spend.V, "scheduled").Runs),
	}
	if in.Spend.V.ScheduledUnread {
		counts["scheduled"] = "?"
	}
	runs := make([]Run, 0, len(spendKinds))
	for _, k := range spendKinds {
		runs = append(runs, Run{Kind: k[0], Label: k[1], Count: counts[k[0]]})
	}
	return runs
}

// countOf is "…" while the reading is pending, "?" when a project's cannot be read, else the number.
func countOf[T any](r Reading[T], n int) string {
	switch {
	case r.Pending:
		return "…"
	case r.CantTell:
		return "?"
	}
	return fmt.Sprint(n)
}

// mergedOn is how many pull requests were merged into their project's target on the UTC day of at.
func mergedOn(projects []sources.MergedPullRequests, at time.Time) int {
	day, n := at.UTC().Format(time.DateOnly), 0
	for _, p := range projects {
		for _, pr := range p.PRs {
			if pr.IntoTarget && pr.MergedAt.UTC().Format(time.DateOnly) == day {
				n++
			}
		}
	}
	return n
}

func kindOf(s sources.SpendToday, kind string) results.Spend {
	for _, k := range s.Kinds {
		if k.Kind == kind {
			return k
		}
	}
	return results.Spend{}
}

// SpendPart is one kind's share of the bar.
type SpendPart struct {
	Kind    string  `json:"kind"`
	Percent float64 `json:"percent"`
}

// SpendBar is today's pod-run spend against the $10 mark: the parts are the three kinds' shares of the bar (of the total once it
// is past the mark); Near is true once the total has reached the mark (the bar goes red).
type SpendBar struct {
	Label   string      `json:"label"`
	Figure  string      `json:"figure"`
	Percent float64     `json:"percent"`
	Near    bool        `json:"near"`
	Parts   []SpendPart `json:"parts"`
}

func spendBar(r Reading[sources.SpendToday]) SpendBar {
	const label = "Today's pod runs"
	if !r.OK() {
		return SpendBar{Label: label, Figure: unread(r), Parts: []SpendPart{}}
	}
	figure := Money(r.V.Spent)
	if r.V.ScheduledUnread { // the total lacks scheduled runs
		figure = "~" + figure
	}
	parts := make([]SpendPart, 0, len(spendKinds))
	if r.V.Cap <= 0 { // no daily mark set: the figure alone, no bar
		for _, k := range spendKinds {
			parts = append(parts, SpendPart{k[0], 0})
		}
		return SpendBar{Label: label, Figure: figure, Parts: parts}
	}
	scale := max(r.V.Cap, r.V.Spent)
	for _, k := range spendKinds {
		parts = append(parts, SpendPart{k[0], roundEven(kindOf(r.V, k[0]).Cost/scale*1000) / 10})
	}
	return SpendBar{Label: label, Figure: figure + " of " + Money(r.V.Cap),
		Percent: roundEven(min(100, r.V.Spent/r.V.Cap*100)), Near: overCap(r), Parts: parts}
}

// mergingPR is the pull request the runner is merging, when it says which: its number and the plan of its branch (the number
// alone when the open pull requests cannot be read or do not list it). The pull request of the number is that of the project a central
// Droplet's note names, else of the box's project (the runner serves it), else any listed project's.
func mergingPR(in Inputs) (number int, plan string, named bool) {
	if in.DropletMerge.OK() && in.DropletMerge.V.PullRequest != nil {
		number = *in.DropletMerge.V.PullRequest
	}
	if number == 0 {
		return 0, "", false
	}
	if !in.Pulls.OK() {
		return number, "", false
	}
	found, likely := "", in.DropletMerge.V.Project
	if likely == "" {
		likely = in.BoxProject
	}
	for _, q := range in.Pulls.V {
		for _, pr := range q.Pulls {
			if pr.Number == number && pr.Base.Ref == q.Target && (found == "" || q.Project == likely) {
				found, plan = q.Project, planOf(pr.Pull)
			}
		}
	}
	return number, plan, found != ""
}

func runnerRow(r runner, busy bool, level, phase, step string, tools *toolsWords) Row {
	if !r.OK {
		return Row{Dot: "unknown", Name: r.Label, Sub: unreadWords(r.Pending, r.Why)}
	}
	if phase == phaseStopping || phase == phaseBooting {
		word := "Stopping"
		if phase == phaseBooting {
			word = "Starting"
		}
		return Row{Dot: "busy", Name: r.Label, Sub: word + " " + subjects[r.Source] + "…"}
	}
	sub, figure := r.Place+" · up "+DurationWords(r.UpSeconds), ""
	if r.CostSoFar != nil {
		figure = Money(*r.CostSoFar)
	}
	if phase != "" {
		sub += " · " + readinessWords[phase]
	}
	if step != "" && busy {
		sub += " · " + step
	}
	dot := map[string]string{Red: "bad", Amber: "busy"}[level]
	if dot == "" {
		dot = "up"
		if busy || phase != "" || (tools != nil && tools.Amber) {
			dot = "busy"
		}
	}
	row := Row{Dot: dot, Name: r.Label, Sub: sub, Figure: figure}
	if tools != nil {
		row.Sub, row.Hover = sub+" · "+tools.Words, tools.Hover
	}
	return row
}

func unreadWords(pending bool, why string) string {
	if pending {
		return "checking…"
	}
	return CantTell(why)
}

// MergingView is the merge runners: a status word and a line for each runner that is up or could not be read, with the pull
// request each is merging.
type MergingView struct {
	Status  string   `json:"status"`
	Rows    []Row    `json:"rows"`
	Actions []Action `json:"actions"` // the Merges tab's runner: Start and Stop; none on the Now tab
	Note    string   `json:"note"`
}

// mergingGroup is the Droplet's line when it is up or could not be read, and (withPR) the pull request it is merging; when it is not up,
// one line saying so. levels are the colours the warnings give the runner. The Droplet's line carries its tooling words on both tabs.
func mergingGroup(in Inputs, withPR bool, levels map[string]string, ph runnerPhases, now time.Time) MergingView {
	runners := runnersOf(in)
	tools := toolsOf(in, now)
	busy := in.merging()
	step := in.mergeStep()
	var rows []Row
	for _, r := range runners {
		phase := ph.by[r.Source]
		if r.OK && !r.Up && phase != phaseBooting {
			continue
		}
		// The Droplet's own row on the Merges tab keeps the run's words: a box that is off is said of the pull request.
		stepHere := ""
		if !withPR && busy {
			stepHere = in.DropletMerge.V.Step
		}
		row := runnerRow(r, busy, levels[r.Source], phase, stepHere, tools)
		if withPR && phase != phaseStopping && phase != phaseBooting {
			row.Memory = memoryOf(in)
		}
		rows = append(rows, row)
	}
	if withPR {
		number, plan, named := mergingPR(in)
		switch {
		case named:
			rows = append(rows, Row{Dot: "none", Name: fmt.Sprintf("PR #%d", number), Sub: joinStep(plan, step)})
		case number != 0: // the runner named it but the pull requests could not be read
			rows = append(rows, Row{Dot: "none", Name: fmt.Sprintf("PR #%d", number), Sub: step})
		case busy:
			rows = append(rows, Row{Dot: "none", Name: "Merging", Sub: "can't tell which pull request"})
		}
	}
	if len(rows) == 0 {
		rows = append(rows, Row{Dot: "down", Name: "Merge runner", Sub: "down · approved pull requests wait"})
	}
	rows = append(rows, productRows(in, levels, withPR)...)
	return MergingView{Status: mergingStatus(in, runners, ph), Rows: rows}
}

func joinStep(plan, step string) string {
	if step == "" {
		return plan
	}
	return plan + " · " + step
}

var phaseStatus = map[string]string{phaseStarting: "starting", phaseBooting: "starting", phaseStopping: "stopping", phaseSilent: "not answering"}

func mergingStatus(in Inputs, runners []runner, ph runnerPhases) string {
	status := "down"
	switch {
	case len(runners) > 0 && !runners[0].OK:
		return "can't tell"
	case in.merging():
		return "busy"
	case len(runners) > 0 && runners[0].Up:
		status = "idle"
	}
	if ph.first != "" {
		return phaseStatus[ph.first]
	}
	return status
}

func balanceWord[T any](r Reading[T], amount func(T) float64) string {
	switch {
	case r.OK():
		return r.Label + " " + Money(amount(r.V))
	case r.Pending:
		return r.Label + " …"
	}
	return r.Label + " can't tell"
}

func providerName(provider string) string {
	if provider == "runpod" {
		return "RunPod"
	}
	return "Vast.ai"
}

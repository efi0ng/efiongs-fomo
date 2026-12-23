package words

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

// The History filter's choices; All is the first and the one the window opens on.
const (
	FilterAll    = "all"
	FilterMerges = "merges"
	FilterSweeps = "sweeps"
	FilterPods   = "pods"
)

var filterLabels = []struct{ id, label string }{{FilterAll, "All"}, {FilterMerges, "Merges"}, {FilterSweeps, "Sweeps"}, {FilterPods, "Pods"}}

// What a row is, for the filter: a merge run, a sweep, or a pod's run (a map caretaker pass is a sweep and a pod's run both, and shows once).
const (
	kindMerge = 1 << iota
	kindSweep
	kindPod
)

// HistoryChoice is one button of the filter above the rows; exactly one is chosen.
type HistoryChoice struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Chosen bool   `json:"chosen"`
}

// HistoryView is the History tab: the merges, the runs that did not land, the sweeps and the pods' runs (a session once its pod has
// gone, a review, a map caretaker pass), newest first, as the chosen filter keeps them, and a note when there is nothing to list or a
// reading failed.
type HistoryView struct {
	Choices []HistoryChoice `json:"choices"`
	Rows    []HistoryRow    `json:"rows"`
	Note    string          `json:"note"`
}

// HistoryFilter is id when it names a choice, else All.
func HistoryFilter(id string) string {
	if id == FilterMerges || id == FilterSweeps || id == FilterPods {
		return id
	}
	return FilterAll
}

// HistoryFor is the History tab under the chosen filter (an unknown one reads as All).
func HistoryFor(results []sources.Result, filter string, now time.Time, setup Setup) HistoryView {
	return historyGroup(InputsOf(results, setup), filter, now)
}

var notLandedWords = map[string]string{"suite_red": "tests failed", "gate_red": "over the time limit", "static_red": "static checks failed", "stopped": "stopped",
	"head_moved": "branch moved", "master_moved": "branch moved", "unknown": "outcome unknown", "result_unreadable": "outcome unknown"}

func historyName(number int, plan string) string {
	if plan == "" {
		return fmt.Sprintf("#%d", number)
	}
	return fmt.Sprintf("#%d %s", number, plan)
}

type timelineEntry struct {
	at    string // UTC, RFC 3339: sorts as time
	row   HistoryRow
	kinds int // what filters keep it: kindMerge, kindSweep, kindPod
}

// runRow is a run's table cells: its running time and its pod's cost, "?" when the comment gave none; it has no pod of its own to
// name, no harness and no model.
func runRow(row HistoryRow, at string, seconds, cost *float64, now time.Time) HistoryRow {
	when, _ := time.Parse(time.RFC3339, at)
	row.When = whenCell(when, now)
	if when.IsZero() {
		row.When = HistoryCell{Text: at}
	}
	row.Time, row.PodCost = timeCell(seconds, false, ""), moneyCell(cost, false, "")
	return headed(row)
}

// inProject says on a row's hover which project it is of, where more than one is listed: their pull request numbers and plans may agree.
func inProject(in Inputs, row HistoryRow, project string) HistoryRow {
	if len(in.Projects) > 1 && project != "" {
		row.Hover += "\nProject " + project
	}
	return row
}

func mergeEntries(in Inputs, m sources.MergedPullRequests, now time.Time) []timelineEntry {
	var timeline []timelineEntry
	for _, pr := range m.PRs {
		at := pr.MergedAt.UTC().Format(time.RFC3339)
		row := runRow(HistoryRow{Name: historyName(pr.Number, pr.Plan), URL: pr.URL}, at, pr.Seconds, pr.Cost, now)
		if !pr.Landed { // no landing result of its own to tell of: the cells are empty, not unknown
			row.Time, row.PodCost = blank, blank
		}
		timeline = append(timeline, timelineEntry{at, inProject(in, row, m.Project), kindMerge})
	}
	for _, run := range m.Runs {
		outcome := notLandedWords[run.Outcome]
		if outcome == "" {
			outcome = run.Outcome
		}
		note := "Not landed: " + outcome
		if run.Cause != "" {
			note += " · " + run.Cause
		}
		row := runRow(HistoryRow{Name: historyName(run.Number, run.Plan), Note: note, URL: run.URL, Tone: "red"}, run.At, run.Seconds, run.Cost, now)
		timeline = append(timeline, timelineEntry{run.At, inProject(in, row, m.Project), kindMerge})
	}
	return timeline
}

var sweepNames = map[string]string{"full-suite": "Full suite", "downloads": "Downloads"}

// A sweep whose result is one of these is a failure of the sweep itself, shown red. "running", "lost" and "refused" are not: nothing
// failed that a person can fix from the row (a refused one says why).
var sweepFailures = map[string]bool{"red": true, "gone": true, "failed": true}

var pullNumber = regexp.MustCompile(`/pull/(\d+)$`)

func sweepName(r sources.SweepRecord) string {
	if r.Caretaker() {
		return "Map caretaker"
	}
	sweep := r.Sweep
	if name, ok := sweepNames[sweep]; ok {
		return name
	}
	name := strings.ReplaceAll(sweep, "-", " ")
	return strings.ToUpper(name[:1]) + name[1:]
}

// sweepTitle is "Full suite · green"; a map caretaker pass that made its pull request says its cards and the pull request instead
// ("Map caretaker · 3 cards · #41"): the number of its cards, and the pull request from its pr, else the end of its link.
func sweepTitle(r sources.SweepRecord) string {
	parts := []string{sweepName(r)}
	if !r.Caretaker() || r.Result != "ok" || (len(r.Cards) == 0 && r.PR == 0 && pullNumber.FindString(r.Link) == "") {
		return strings.Join(append(parts, r.Result), " · ")
	}
	if n := len(r.Cards); n == 1 {
		parts = append(parts, "1 card")
	} else if n > 1 {
		parts = append(parts, fmt.Sprintf("%d cards", n))
	}
	number := r.PR
	if m := pullNumber.FindStringSubmatch(r.Link); number == 0 && m != nil {
		number, _ = strconv.Atoi(m[1])
	}
	if number > 0 {
		parts = append(parts, fmt.Sprintf("#%d", number))
	}
	return strings.Join(parts, " · ")
}

// auditPod is whether a map caretaker pass's record is of a run that rented a pod and ended: a refused one rented none, and a known cost of
// zero is a run with no pod.
func auditPod(r sources.SweepRecord) bool {
	_, ended := time.Parse(time.RFC3339Nano, r.Ended)
	return ended == nil && r.AuditPod()
}

// auditJoin hands each map caretaker's sweep the lease its pod's record holds for it. A lease whose origin names the sweep's run id
// ("map-caretaker <run id>") is the sweep's; an older job named its own start time instead, so failing that the two are joined by the
// plan and the time they ran in.
type auditJoin struct {
	uses    []*podUse
	waiting [][2]time.Time // the windows of the sweeps with no lease yet
}

// poolLag is how long after an audit ended the pool's list can first show its use (the monitor asks every minute).
const poolLag = 2 * time.Minute

// hides is whether a pool-listed audit use is the run of a sweep still without its record: first seen in its window, so it would
// show as a second row of the same run until the record is in.
func (j *auditJoin) hides(u *podUse) bool {
	for _, w := range j.waiting {
		if !u.seen.Before(w[0]) && !u.seen.After(w[1].Add(poolLag)) {
			return true
		}
	}
	return false
}

// claim is the lease of the sweep's map caretaker (never a trial or another caller's, and not yet taken): the one whose origin names the
// sweep's run, else one that ran within the sweep's start and end. nil when there is none; it is the sweep's row's.
func (j *auditJoin) claim(runID string, start, end time.Time) *podUse {
	free := func(u *podUse) bool { return u.audit() && !u.live && !u.taken && !u.independent() }
	for _, u := range j.uses {
		if runID != "" && free(u) && sources.CaretakerOrigin(u.use.Origin.For, runID) {
			u.taken = true
			return u
		}
	}
	for _, u := range j.uses {
		last := u.ended
		if !u.use.Released.IsZero() {
			last = u.use.Released
		}
		if free(u) && !u.use.Granted.After(end) && !last.Before(start) {
			u.taken = true
			return u
		}
	}
	return nil
}

// auditCells adds an audit's pod figures: from its pod's record when the record is in (the lease's cost, its harness and model and
// what the model cost), else from the sweep's own record: its pod's cost (the record's cost less the model's: "?" in an older record
// that has no model cost), its harness and model, and its model's cost.
func auditCells(row HistoryRow, r sources.SweepRecord, join *auditJoin) HistoryRow {
	start, errStart := time.Parse(time.RFC3339Nano, r.Started)
	end, errEnd := time.Parse(time.RFC3339Nano, r.Ended)
	var u *podUse
	if errStart == nil && errEnd == nil {
		if u = join.claim(r.RunID, start, end); u == nil {
			join.waiting = append(join.waiting, [2]time.Time{start, end})
		}
	}
	if u != nil {
		return podHover(useCells(row, u), u.use.Origin, u.why)
	}
	row.Pod = unknownCell("Its pod's record is not in yet")
	var podCost *float64
	if r.CostUSD != nil && r.ModelUSD != nil {
		cost := max(*r.CostUSD-*r.ModelUSD, 0)
		podCost = &cost
	}
	row.PodCost = moneyCell(podCost, false, "Not known: an older record")
	row.Harness, row.Model = codeCell(harnessWords, r.Harness), modelProviderCell(sources.ProviderOfModel(r.Model))
	row.ModelCost = moneyCell(r.ModelUSD, false, "Not known: an older record")
	return row
}

func sweepEntries(in Inputs, s sources.Sweeps, join *auditJoin, now time.Time) []timelineEntry {
	var timeline []timelineEntry
	for _, r := range s.Records {
		at := r.Started
		if parsed, err := time.Parse(time.RFC3339Nano, r.Started); err == nil {
			at = parsed.UTC().Format(time.RFC3339)
		}
		row := HistoryRow{Name: sweepTitle(r)}
		if r.Result == "refused" {
			row.Note = r.Reason
		}
		if strings.HasPrefix(r.Link, "https://") {
			row.URL = r.Link
		}
		if sweepFailures[r.Result] {
			row.Tone = "red"
		}
		row = runRow(row, at, r.Seconds(), r.CostUSD, now)
		if r.Sweep == "downloads" && r.CostUSD == nil { // it rents nothing
			row.PodCost = blank
		}
		kinds := kindSweep
		if auditPod(r) {
			row, kinds = auditCells(row, r, join), kinds|kindPod
		}
		timeline = append(timeline, timelineEntry{at, inProject(in, row, s.Project), kinds})
	}
	return timeline
}

// historyGroup is the rows the filter keeps, newest first; the sweeps are rows only: nothing in them is evidence of a landing, so the
// idle warning reads History's merge inputs alone. A reading that cannot be told says so in the note, and the other
// kind still shows.
func historyGroup(in Inputs, filter string, now time.Time) HistoryView {
	filter = HistoryFilter(filter)
	view := HistoryView{Rows: []HistoryRow{}}
	for _, c := range filterLabels {
		view.Choices = append(view.Choices, HistoryChoice{c.id, c.label, c.id == filter})
	}
	var timeline []timelineEntry
	var notes []string
	uses := podUsesOf(in, now)
	join := &auditJoin{uses: uses}
	if filter != FilterSweeps {
		for _, m := range in.Merged.V {
			timeline = append(timeline, mergeEntries(in, m, now)...)
		}
		if !in.Merged.OK() {
			notes = append(notes, unread(in.Merged))
		}
	}
	if filter != FilterMerges {
		for _, s := range in.Sweeps.V {
			timeline = append(timeline, sweepEntries(in, s, join, now)...)
		}
		switch {
		case in.Sweeps.OK():
		case filter == FilterSweeps:
			notes = append(notes, unread(in.Sweeps))
		case in.Sweeps.CantTell:
			notes = append(notes, "Sweeps: "+unread(in.Sweeps))
		}
	}
	if filter == FilterAll || filter == FilterPods {
		unreadRecords := 0
		for _, p := range in.PodRecords.V {
			for _, l := range p.Records {
				if l.Session() {
					timeline = append(timeline, sessionEntry(in, p.Project, l, now))
				}
			}
			unreadRecords += p.Unread
		}
		switch {
		case in.PodRecords.OK():
			if unreadRecords > 0 {
				notes = append(notes, fmt.Sprintf("Pods: %d not read yet", unreadRecords))
			}
		case filter == FilterPods:
			notes = append(notes, unread(in.PodRecords))
		case in.PodRecords.CantTell:
			notes = append(notes, "Pods: "+unread(in.PodRecords))
		}
		timeline = append(timeline, useEntries(in, uses, join, now)...)
		timeline = append(timeline, accountEntries(in, now)...)
		if a, present := accountNow(in); present && in.Account.CantTell && !a.Known {
			notes = append(notes, "Account: "+unread(in.Account))
		}
	}
	sort.SliceStable(timeline, func(i, j int) bool { return timeline[i].at > timeline[j].at })
	for _, e := range timeline {
		if keeps(filter, e.kinds) {
			view.Rows = append(view.Rows, e.row)
		}
	}
	view.Note = strings.Join(notes, " · ")
	if len(view.Rows) == 0 && len(notes) == 0 {
		view.Note = map[string]string{FilterSweeps: "No sweeps yet", FilterPods: "No pods yet"}[filter]
		if view.Note == "" {
			view.Note = "Nothing merged yet"
		}
	}
	return view
}

// keeps is whether the filter shows a row of these kinds.
func keeps(filter string, kinds int) bool {
	return map[string]int{FilterAll: kindMerge | kindSweep | kindPod, FilterMerges: kindMerge, FilterSweeps: kindSweep, FilterPods: kindPod}[filter]&kinds != 0
}

package quality

import (
	"math"
	"slices"
	"sort"
	"time"
)

// The outcomes the measures group; Green is a pod's own record of a green run (tested: the pod pushed nothing, the
// host's merge was to follow).
var (
	Green         = []string{"landed", "tested"}
	suiteOutcomes = []string{"landed", "tested", "suite_red", "gate_red", "soak_green", "soak_red"}
)

// NotSeen is the note under measure 4.
const NotSeen = "A pod that never started writes nothing to runs/ on ci-logs, so those landings are not seen here; every run's pods, failed starts " +
	"included, are in its jobs/<run id>.json, which this baseline does not read."

const (
	slowest = 0.05
	// Days is how many days the day table shows, up to the day the report is made for.
	Days = 28
)

// PlanRow is measure 1 for one landed plan.
type PlanRow struct {
	Slug, RunID, Date             string
	TestsAdded, TestsRemoved, Net int
	TestLines, CodeLines          int
	PerCodeLine                   *float64
}

// PodRow is measure 4 for one run: bring-up and suite wall time from its result and, from its timing log, the summed
// call time, the summed fixture set-up and teardown, their share of all test time, and the share the slowest 5% of
// tests hold. A figure the run lacks is nil.
type PodRow struct {
	RunID, Date, Outcome            string
	Host, Workers                   any
	BringUp, Suite                  *Num
	Tests, MsPerTest, Call, Fixture *Num
	FixtureShare, SlowestShare      *Num
}

// Period is one day's or week's totals.
type Period struct {
	Key                                    string
	Plans, Added, Removed, Net             int
	LandingRuns, Landed, Red               int
	TestsOnMaster                          *int
	GreenRuns, GreenTimed                  int
	Hosts                                  []string
	GreenSuite, GreenTests, GreenMsPerTest *Num
}

// Untouched is measure 2 for one test.
type Untouched struct {
	Test                   string
	Failures, Runs         int
	Rate                   *Num
	SoakFailures, SoakRuns int
	Loads                  [][2]*Num
	Slowdowns              []*Num
}

// Red is measure 3 for one red landing run.
type Red struct {
	RunID, Date, Outcome, Cause, Why string
	Failed                           []string
}

// Medians are the median of each time figure of the pod rows.
type Medians struct{ BringUp, Suite, Tests, MsPerTest, Call, Fixture, FixtureShare, SlowestShare *Num }

// Report is every measure as plain data.
type Report struct {
	Until                              string
	Runs, LandingRuns, SoakRuns        int
	Outcomes                           []NameCount
	LandedWithoutMerge, Skipped        []string
	LastRun                            string
	Plans                              []PlanRow
	Weeks, Days                        []Period
	TotalAdded, TotalRemoved, TotalNet int
	Untouched                          []Untouched
	RunsWithoutDiff                    []string
	ByCause                            []NameCount
	Reds                               []Red
	Scope                              string
	Pods                               []PodRow
	Median                             Medians
	Defects                            Defects
	// Slow is the slow list of each host, made only when the settings name a budgets file (SlowOn).
	Slow   []HostSlow
	SlowOn bool
	// Settings words that the text and the page print.
	CausesLabels, DefectLabel string
}

// NameCount is a name with its count, in the order they print.
type NameCount struct {
	Name  string
	Count int
}

// Inputs are what Build needs, all read.
type Inputs struct {
	Runs        []*Run
	Skipped     []string
	Merges      []Landed
	Touched     map[string]map[string]bool
	Flaky       map[string]string // each known-flaky test's last day
	Labels      map[string]string
	Until       string
	Defects     Defects
	Scope       string
	MasterTests map[string]int
	Today       string // the last day of the day table
}

func isGreen(outcome string) bool { return slices.Contains(Green, outcome) }

func isRed(outcome string) bool { return slices.Contains(LandingRed, outcome) }

// PodTimeRow is measure 4 for one run.
func PodTimeRow(run *Run) PodRow {
	row := PodRow{RunID: run.ID, Date: run.Date(), Outcome: run.Outcome(), Host: raw(run.Result.Get("host")),
		Workers: raw(run.Result.Get("workers")), BringUp: numOf(run.Result.Get("setup_s")), Suite: numOf(run.Result.Get("suite_s"))}
	if len(run.Log) == 0 {
		return row
	}
	var calls, fixtures, each []float64
	for _, t := range run.Log {
		calls = append(calls, t.Call)
		fixtures = append(fixtures, t.Setup+t.Teardown)
		each = append(each, t.Setup+t.Call+t.Teardown)
	}
	call, fixture := pySum(calls), pySum(fixtures)
	sort.Sort(sort.Reverse(sort.Float64Slice(each)))
	everything := call + fixture
	n := float64(len(run.Log))
	row.Tests = IntNum(len(run.Log))
	row.MsPerTest = FloatNum(pyRound(everything/n*1000, 1))
	row.Call = FloatNum(pyRound(call, 1))
	row.Fixture = FloatNum(pyRound(fixture, 1))
	if everything != 0 {
		top := int(math.Ceil(float64(slowest * n)))
		row.FixtureShare = FloatNum(pyRound(fixture/everything, 3))
		row.SlowestShare = FloatNum(pyRound(pySum(each[:top])/everything, 3))
	}
	return row
}

func planRow(m Landed) PlanRow {
	return PlanRow{Slug: m.Slug, RunID: m.RunID, Date: m.Date, TestsAdded: m.Diff.TestsAdded, TestsRemoved: m.Diff.TestsRemoved,
		Net: m.Diff.NetTests(), TestLines: m.Diff.TestLines(), CodeLines: m.Diff.CodeLines(), PerCodeLine: m.Diff.TestsPerCodeLine()}
}

func parseDay(day string) time.Time {
	t, _ := time.Parse(time.DateOnly, day)
	return t
}

// weekOf is the Monday of the week of a day.
func weekOf(day string) string {
	d := parseDay(day)
	return d.AddDate(0, 0, -((int(d.Weekday()) + 6) % 7)).Format(time.DateOnly)
}

// weekEnd is the Sunday ending the week of a day.
func weekEnd(day string) string { return parseDay(weekOf(day)).AddDate(0, 0, 6).Format(time.DateOnly) }

func firstDay(today string) string {
	return parseDay(today).AddDate(0, 0, -(Days - 1)).Format(time.DateOnly)
}

// PeriodEnds are the last days of the periods (a week, and a day inside the window of Days up to today) that have an
// activity on one of dates: the days MasterTests is wanted for.
func PeriodEnds(dates []string, today string) []string {
	first := firstDay(today)
	set := map[string]bool{}
	for _, day := range dates {
		set[weekEnd(day)] = true
		if first <= day && day <= today {
			set[day] = true
		} else {
			set[weekEnd(day)] = true
		}
	}
	ends := make([]string, 0, len(set))
	for end := range set {
		ends = append(ends, end)
	}
	sort.Strings(ends)
	return ends
}

func medians(rows []PodRow) Medians {
	of := func(pick func(PodRow) *Num) *Num {
		var values []*Num
		for _, r := range rows {
			if v := pick(r); v != nil {
				values = append(values, v)
			}
		}
		return median(values)
	}
	return Medians{BringUp: of(func(r PodRow) *Num { return r.BringUp }), Suite: of(func(r PodRow) *Num { return r.Suite }),
		Tests: of(func(r PodRow) *Num { return r.Tests }), MsPerTest: of(func(r PodRow) *Num { return r.MsPerTest }),
		Call: of(func(r PodRow) *Num { return r.Call }), Fixture: of(func(r PodRow) *Num { return r.Fixture }),
		FixtureShare: of(func(r PodRow) *Num { return r.FixtureShare }), SlowestShare: of(func(r PodRow) *Num { return r.SlowestShare })}
}

// periods are the totals per period: key gives a date's period and end the period's last day. A row counts plans
// landed, test definitions added, removed and net, landing runs, how many landed and how many were red; a run that
// "tested" landed only when its id is among merged (the host may have declined or failed the merge). The green pods of
// the period give the suite figures.
func periods(key, end func(string) string, plans []PlanRow, runs []*Run, merged map[string]bool, pods []PodRow, masterTests map[string]int) []Period {
	found := map[string]*Period{}
	row := func(day string) *Period {
		k := key(day)
		if found[k] == nil {
			found[k] = &Period{Key: k}
		}
		return found[k]
	}
	for _, p := range plans {
		r := row(p.Date)
		r.Plans++
		r.Added += p.TestsAdded
		r.Removed += p.TestsRemoved
		r.Net += p.Net
	}
	for _, run := range runs {
		if run.Soak() {
			continue
		}
		r := row(run.Date())
		r.LandingRuns++
		if run.Outcome() == "landed" || (run.Outcome() == "tested" && merged[run.ID]) {
			r.Landed++
		}
		if isRed(run.Outcome()) {
			r.Red++
		}
	}
	keys := make([]string, 0, len(found))
	for k := range found {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]Period, 0, len(keys))
	for _, k := range keys {
		p := found[k]
		var green []PodRow
		for _, pod := range pods {
			if key(pod.Date) == k && isGreen(pod.Outcome) {
				green = append(green, pod)
			}
		}
		if n, ok := masterTests[end(k)]; ok {
			p.TestsOnMaster = &n
		}
		hosts := map[string]bool{}
		for _, pod := range green {
			if h, ok := pod.Host.(string); ok && h != "" {
				hosts[h] = true
			}
			if pod.Tests != nil {
				p.GreenTimed++
			}
		}
		for h := range hosts {
			p.Hosts = append(p.Hosts, h)
		}
		sort.Strings(p.Hosts)
		p.GreenRuns = len(green)
		m := medians(green)
		p.GreenSuite, p.GreenTests, p.GreenMsPerTest = m.Suite, m.Tests, m.MsPerTest
		out = append(out, *p)
	}
	return out
}

func identity(day string) string { return day }

// untouchedFailures is measure 2: per test, the failures in runs whose branch did not change the test's file, over the
// runs that ran it, for landing runs and (apart) soak runs. A run whose branch diff is unknown is left out; the second
// result is the ids of those runs.
func (s *Settings) untouchedFailures(runs []*Run, touched map[string]map[string]bool, failedBy map[string][]string) ([]Untouched, []string) {
	var known []*Run
	var unknown []string
	for _, run := range runs {
		if !slices.Contains(suiteOutcomes, run.Outcome()) {
			continue
		}
		if touched[run.Folder] == nil {
			unknown = append(unknown, run.ID)
		} else {
			known = append(known, run)
		}
	}
	sort.Strings(unknown)
	file := func(test string) string { f, _ := s.FileOf(test); return f }
	isTest := func(test string) bool { _, ok := s.FileOf(test); return ok }
	failing := map[string]bool{}
	for _, run := range known {
		for _, test := range failedBy[run.Folder] {
			if !touched[run.Folder][file(test)] {
				failing[test] = true
			}
		}
	}
	type tally struct {
		landing, soak [2]int
		loads         [][2]*Num
		slowdowns     []*Num
	}
	tallies := map[string]*tally{}
	for _, run := range known {
		failed := map[string]bool{}
		ran := map[string]bool{}
		for _, t := range failedBy[run.Folder] {
			failed[t] = true
			ran[t] = true
		}
		for _, t := range run.Log {
			ran[t.ID] = true
		}
		files := map[string]bool{}
		for t := range ran {
			files[file(t)] = true
		}
		start, end := run.Load()
		for test := range failing {
			if touched[run.Folder][file(test)] || !(ran[test] || (!isTest(test) && files[test])) {
				continue
			}
			if tallies[test] == nil {
				tallies[test] = &tally{}
			}
			t := tallies[test]
			counts := &t.landing
			if run.Soak() {
				counts = &t.soak
			}
			if failed[test] {
				counts[0]++
				if start != nil || end != nil {
					t.loads = append(t.loads, [2]*Num{start, end})
					t.slowdowns = append(t.slowdowns, run.Slowdown())
				}
			}
			counts[1]++
		}
	}
	rows := make([]Untouched, 0, len(tallies))
	for test, t := range tallies {
		u := Untouched{Test: test, Failures: t.landing[0], Runs: t.landing[1], SoakFailures: t.soak[0], SoakRuns: t.soak[1],
			Loads: t.loads, Slowdowns: t.slowdowns}
		if t.landing[1] > 0 {
			u.Rate = FloatNum(pyRound(float64(t.landing[0])/float64(t.landing[1]), 3))
		}
		rows = append(rows, u)
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if a.Failures != b.Failures {
			return a.Failures > b.Failures
		}
		if a.SoakFailures != b.SoakFailures {
			return a.SoakFailures > b.SoakFailures
		}
		return a.Test < b.Test
	})
	return rows, unknown
}

// Build is every measure for the runs, the landed plans, the files each run's branch changed, the known-flaky tests'
// last days and the defects. Pod times (measure 4) are compared within one scope: every scope in the scope family is one
// (Settings.SameScope). Every other measure counts the runs of any scope, a scoped red as much as a full one.
func (s *Settings) Build(in Inputs) *Report {
	failedBy := map[string][]string{}
	var landing []*Run
	for _, run := range in.Runs {
		failedBy[run.Folder] = s.FailedTests(run)
		if !run.Soak() {
			landing = append(landing, run)
		}
	}
	plans := make([]PlanRow, 0, len(in.Merges))
	for _, m := range in.Merges {
		plans = append(plans, planRow(m))
	}
	sort.SliceStable(plans, func(i, j int) bool { return plans[i].Date < plans[j].Date })
	r := &Report{Until: in.Until, Runs: len(in.Runs), LandingRuns: len(landing), SoakRuns: len(in.Runs) - len(landing),
		Skipped: in.Skipped, Plans: plans, Scope: in.Scope, Defects: in.Defects, CausesLabels: s.CausesLabels, DefectLabel: s.DefectLabel}
	r.Untouched, r.RunsWithoutDiff = s.untouchedFailures(in.Runs, in.Touched, failedBy)

	counts := map[string]int{}
	merged := map[string]bool{}
	for _, m := range in.Merges {
		merged[m.RunID] = true
	}
	for _, run := range landing {
		counts[run.Outcome()]++
		if run.Outcome() == "landed" && !merged[run.ID] {
			r.LandedWithoutMerge = append(r.LandedWithoutMerge, run.ID)
		}
		if s.SameScope(run.Scope(), in.Scope) && (isGreen(run.Outcome()) || run.Outcome() == "suite_red" || run.Outcome() == "gate_red") {
			r.Pods = append(r.Pods, PodTimeRow(run))
		}
	}
	sort.Strings(r.LandedWithoutMerge)
	for _, run := range in.Runs {
		r.LastRun = max(r.LastRun, run.ID)
	}
	names := make([]string, 0, len(counts))
	for name := range counts {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		r.Outcomes = append(r.Outcomes, NameCount{name, counts[name]})
	}
	r.Weeks = periods(weekOf, weekEnd, plans, in.Runs, merged, r.Pods, in.MasterTests)
	for _, d := range periods(identity, identity, plans, in.Runs, merged, r.Pods, in.MasterTests) {
		if firstDay(in.Today) <= d.Key && d.Key <= in.Today {
			r.Days = append(r.Days, d)
		}
	}
	for _, p := range plans {
		r.TotalAdded += p.TestsAdded
		r.TotalRemoved += p.TestsRemoved
		r.TotalNet += p.Net
	}
	r.Median = medians(r.Pods)

	byCause := map[string]int{}
	for _, run := range in.Runs {
		if !isRed(run.Outcome()) {
			continue
		}
		failed := failedBy[run.Folder]
		v := s.Classify(run, failed, in.Touched[run.Folder], in.Flaky, in.Labels)
		byCause[v.Cause]++
		r.Reds = append(r.Reds, Red{RunID: run.ID, Date: run.Date(), Outcome: run.Outcome(), Cause: v.Cause, Why: v.Why, Failed: failed})
	}
	for _, cause := range Causes {
		r.ByCause = append(r.ByCause, NameCount{cause, byCause[cause]})
	}
	return r
}

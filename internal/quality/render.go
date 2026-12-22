package quality

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// UntouchedRows is how many rows of measure 2 the text and the page show; the rest are in --json.
const UntouchedRows = 40

// An item of a measure is a line (a string), a Heading, a Subheading or a Table. The text prints them here and the page
// lays the same items out as HTML, so the two cannot drift apart.
type (
	// Heading is a measure's title.
	Heading string
	// Subheading is the title of a table inside a measure.
	Subheading string
	// Table has cells that are nil, a string, an int or a *Num.
	Table struct {
		Headers []string
		Rows    [][]any
		Fold    string // a long table: the page folds it under this caption
	}
)

func cell(v any) string {
	switch t := v.(type) {
	case nil:
		return "-"
	case *Num:
		switch {
		case t == nil:
			return "-"
		case t.Int:
			return strconv.FormatInt(int64(t.F), 10)
		}
		return strconv.FormatFloat(t.F, 'f', 1, 64)
	case int:
		return strconv.Itoa(t)
	case string:
		return t
	}
	return fmt.Sprint(v)
}

func pad(s string, width int, left bool) string {
	fill := strings.Repeat(" ", max(width-utf8.RuneCountInString(s), 0))
	if left {
		return s + fill
	}
	return fill + s
}

// textTable is left-aligned text columns: the first column's header and rows flush left, the others flush right.
func TextTable(headers []string, rows [][]any) []string {
	grid := [][]string{headers}
	for _, row := range rows {
		line := make([]string, len(row))
		for i, v := range row {
			line[i] = cell(v)
		}
		grid = append(grid, line)
	}
	widths := make([]int, len(headers))
	for _, line := range grid {
		for i := range headers {
			widths[i] = max(widths[i], utf8.RuneCountInString(line[i]))
		}
	}
	lines := make([]string, len(grid))
	for n, line := range grid {
		parts := make([]string, len(line))
		for i, text := range line {
			parts[i] = pad(text, widths[i], i == 0)
		}
		lines[n] = strings.Join(parts, "  ")
	}
	dashes := make([]string, len(widths))
	for i, w := range widths {
		dashes[i] = strings.Repeat("-", w)
	}
	return append([]string{lines[0], strings.Join(dashes, "  ")}, lines[1:]...)
}

// percent is a share as "NN%"; nil stays nil.
func percent(n *Num) any {
	if n == nil {
		return nil
	}
	return strconv.FormatFloat(n.F*100, 'f', 0, 64) + "%"
}

// Sources are the report's title and the lines about what was read.
func (r *Report) Sources() []string {
	until := ""
	if r.Until != "" {
		until = " until " + r.Until
	}
	var outcomes []string
	for _, o := range r.Outcomes {
		outcomes = append(outcomes, fmt.Sprintf("%s %d", o.Name, o.Count))
	}
	lines := []string{"Quality baseline" + until,
		fmt.Sprintf("%d runs read: %d landing runs (%s) and %d soak runs", r.Runs, r.LandingRuns, strings.Join(outcomes, ", "), r.SoakRuns)}
	if len(r.LandedWithoutMerge) > 0 {
		lines = append(lines, fmt.Sprintf("%d landed runs have no Land merge: %s", len(r.LandedWithoutMerge), strings.Join(r.LandedWithoutMerge, ", ")))
	}
	if len(r.Skipped) > 0 {
		lines = append(lines, "Skipped, did not parse: "+strings.Join(r.Skipped, ", "))
	}
	return lines
}

var periodHeaders = []string{"plans", "added", "removed", "net tests", "on master", "landing runs", "landed", "red",
	"green runs", "timed runs", "hosts", "green suite s", "green tests run", "green ms/test"}

var periodNotes = []any{
	"on master: test functions on the target at the period's last commit (by commit date); added, removed, net tests: test functions in the plans' merges.",
	"green runs: the runs behind green suite s; timed runs: those with a timing log, the runs behind tests run and ms/test. green tests run: tests the pod ran, parametrize cases counted, skipped left out. The green columns are the medians of the period's green runs of the scope",
	"(measure 4's own median also takes red runs); none is -. ms/test is call, set-up and teardown over tests run: compare it within one host.",
	"A run counts on its run id's day, a plan on its merge's: a run near midnight may fall a day from its merge.",
}

func orNil(n int) any {
	if n == 0 {
		return nil
	}
	return n
}

func periodRow(p Period) []any {
	var onMaster any
	if p.TestsOnMaster != nil {
		onMaster = *p.TestsOnMaster
	}
	var hosts any
	if len(p.Hosts) > 0 {
		hosts = strings.Join(p.Hosts, ",")
	}
	return []any{p.Key, p.Plans, p.Added, p.Removed, p.Net, onMaster, p.LandingRuns, p.Landed, p.Red, orNil(p.GreenRuns),
		orNil(p.GreenTimed), hosts, p.GreenSuite, p.GreenTests, p.GreenMsPerTest}
}

func (r *Report) netTests() []any {
	var plans [][]any
	for _, p := range r.Plans {
		var perCode *Num
		if p.PerCodeLine != nil {
			perCode = FloatNum(*p.PerCodeLine)
		}
		plans = append(plans, []any{p.Slug, p.Date, p.TestsAdded, p.TestsRemoved, p.Net, p.TestLines, p.CodeLines, perCode})
	}
	var weeks, days [][]any
	for _, w := range r.Weeks {
		weeks = append(weeks, periodRow(w))
	}
	for _, d := range r.Days {
		days = append(days, periodRow(d))
	}
	items := []any{"", Heading("1. Net tests per plan (test functions added minus removed in the Land merge; git cannot see parametrize cases)"),
		fmt.Sprintf("%d plans: +%d -%d = %d net", len(r.Plans), r.TotalAdded, r.TotalRemoved, r.TotalNet), "",
		Table{Headers: []string{"plan", "landed", "added", "removed", "net", "test lines", "code lines", "test/code"}, Rows: plans, Fold: "per plan"},
		"", Subheading("Totals per week (starting Monday)")}
	items = append(items, periodNotes...)
	items = append(items, Table{Headers: append([]string{"week"}, periodHeaders...), Rows: weeks}, "",
		Subheading(fmt.Sprintf("Totals per day, the last %d days (a day with no landing and no run is left out)", Days)))
	items = append(items, periodNotes...)
	return append(items, Table{Headers: append([]string{"day"}, periodHeaders...), Rows: days})
}

func loadText(n *Num) string {
	if n == nil {
		return "-"
	}
	return n.g()
}

func (r *Report) untouched() []any {
	items := []any{"", Heading("2. Failures per untouched test (the branch did not change the test's file; only tests that failed are listed)"), ""}
	shown := r.Untouched[:min(len(r.Untouched), UntouchedRows)]
	if len(shown) == 0 {
		items = append(items, "none")
	} else {
		var rows [][]any
		for _, t := range shown {
			var loads, slowdowns []string
			for _, l := range t.Loads {
				loads = append(loads, loadText(l[0])+"/"+loadText(l[1]))
			}
			for _, s := range t.Slowdowns {
				if s == nil {
					slowdowns = append(slowdowns, "")
				} else {
					slowdowns = append(slowdowns, s.g()+"x")
				}
			}
			rows = append(rows, []any{t.Test, t.Failures, t.Runs, percent(t.Rate), t.SoakFailures, t.SoakRuns,
				strings.Join(loads, ", "), strings.Join(slowdowns, ", ")})
		}
		items = append(items, Table{Headers: []string{"test", "failures", "runs", "rate", "soak failures", "soak runs",
			"load at start/end of failing runs", "CPU test slowdown of those runs"}, Rows: rows})
	}
	line := fmt.Sprintf("%d tests failed at least once", len(r.Untouched))
	if len(r.Untouched) > len(shown) {
		line += fmt.Sprintf("; the first %d are shown, the rest are in --json", len(shown))
	}
	items = append(items, line)
	if len(r.RunsWithoutDiff) > 0 {
		items = append(items, "", fmt.Sprintf("%d runs left out, their branch's commits are not in this repository: %s",
			len(r.RunsWithoutDiff), strings.Join(r.RunsWithoutDiff, ", ")))
	}
	return items
}

func (r *Report) redLandings() []any {
	var causes []string
	for _, c := range r.ByCause {
		causes = append(causes, fmt.Sprintf("%s %d", c.Name, c.Count))
	}
	items := []any{"", Heading(fmt.Sprintf("3. Red landings by cause (suite, time gate or static checks; a person's labels are in %s)", r.CausesLabels)),
		strings.Join(causes, ", "), ""}
	if len(r.Reds) == 0 {
		items = append(items, "none")
	} else {
		var rows [][]any
		for _, x := range r.Reds {
			rows = append(rows, []any{x.RunID, x.Outcome, x.Cause, x.Why, len(x.Failed)})
		}
		items = append(items, Table{Headers: []string{"run", "outcome", "cause", "why", "failed tests"}, Rows: rows, Fold: "per run"})
	}
	for _, x := range r.Reds {
		if x.Cause == CauseUnclassified {
			items = append(items, "", fmt.Sprintf("Unclassified %s:", x.RunID))
			for _, test := range x.Failed {
				items = append(items, "  "+test)
			}
		}
	}
	return items
}

func medianRow(m Medians) []any {
	return []any{"median", "", "", "", m.BringUp, m.Suite, m.Tests, m.MsPerTest, m.Call, m.Fixture, percent(m.FixtureShare), percent(m.SlowestShare)}
}

func (r *Report) podTime() []any {
	var rows [][]any
	for _, p := range r.Pods {
		rows = append(rows, []any{p.RunID, p.Outcome, raw(p.Host), raw(p.Workers), p.BringUp, p.Suite, p.Tests, p.MsPerTest, p.Call,
			p.Fixture, percent(p.FixtureShare), percent(p.SlowestShare)})
	}
	rows = append(rows, medianRow(r.Median))
	return []any{"", Heading(fmt.Sprintf("4. Pod time per landing of scope %s (test-seconds are summed over the workers; set-up is fixture set-up and teardown)", r.Scope)), "",
		Table{Headers: []string{"run", "outcome", "host", "workers", "bring-up s", "suite s", "tests", "ms/test", "call s", "set-up s", "set-up share", "slowest 5%"},
			Rows: rows, Fold: "per run"},
		"", "tests: tests the pod ran (parametrize cases counted, skipped left out); ms/test: compare within one host.", "", NotSeen}
}

func (r *Report) defects() []any {
	items := []any{"", Heading("5. Defects found after landing")}
	switch {
	case r.Defects.Note != "":
		return append(items, r.Defects.Note)
	case len(r.Defects.Months) == 0:
		return append(items, "no issues labelled "+r.DefectLabel, "total 0")
	}
	var rows [][]any
	for _, m := range r.Defects.Months {
		rows = append(rows, []any{m.Name, m.Count})
	}
	return append(items, Table{Headers: []string{"month", "defects"}, Rows: rows}, fmt.Sprintf("total %d", r.Defects.Total))
}

// SlowRows are a slow list's table rows.
func SlowRows(list []SlowTest) [][]any {
	var rows [][]any
	for _, x := range list {
		rows = append(rows, []any{x.Test, fmt.Sprintf("%g", x.Median), fmt.Sprintf("%g", x.Limit), x.Runs})
	}
	return rows
}

// SlowHeaders are the columns of a slow list's table.
var SlowHeaders = []string{"test", "median s", "limit s", "runs"}

func (r *Report) slowTests() []any {
	items := []any{"", Heading(fmt.Sprintf("6. Slow tests of scope %s (median call time over the last %d runs of a host is over the test's limit, in at least %d of them)",
		r.Scope, HistoryRuns, MinRuns)), ""}
	if len(r.Slow) == 0 {
		return append(items, "none")
	}
	for _, h := range r.Slow {
		items = append(items, Subheading("host "+h.Host))
		if len(h.Tests) == 0 {
			items = append(items, "none")
		} else {
			items = append(items, Table{Headers: SlowHeaders, Rows: SlowRows(h.Tests)})
		}
	}
	return items
}

// Items are every measure's lines and tables, in the order they are shown.
func (r *Report) Items() []any {
	var items []any
	for _, part := range [][]any{r.netTests(), r.untouched(), r.redLandings(), r.podTime(), r.defects()} {
		items = append(items, part...)
	}
	if r.SlowOn {
		items = append(items, r.slowTests()...)
	}
	return items
}

// Text is the report as plain-text tables.
func (r *Report) Text() string {
	lines := r.Sources()
	for _, item := range r.Items() {
		if t, ok := item.(Table); ok {
			lines = append(lines, TextTable(t.Headers, t.Rows)...)
		} else {
			lines = append(lines, fmt.Sprint(item))
		}
	}
	return strings.Join(lines, "\n")
}

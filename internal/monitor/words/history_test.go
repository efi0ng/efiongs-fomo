package words

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

func sweep(name, started, result string, cost *float64) sources.SweepRecord {
	return sources.SweepRecord{Sweep: name, Started: started, Result: result, CostUSD: cost}
}

// caretaker is the map caretaker's record under a sweep name the project chose; the Factory marks it by its task.
func caretaker(started, result string, cost *float64) sources.SweepRecord {
	r := sweep("daily-map", started, result, cost)
	r.Task = sources.CaretakerTask
	return r
}

func sweepsOf(records ...sources.SweepRecord) sources.Result {
	return ok("sweeps", "Sweeps", sources.Sweeps{Records: records})
}

func mergedAt(number int, at string) sources.MergedPullRequest {
	when, _ := time.Parse(time.RFC3339, at)
	return sources.MergedPullRequest{Number: number, Plan: "p", URL: "u", MergedAt: when}
}

// tableLine is a row as its words read across: the heading, then the eight cells, tab-free, with "|" between them.
func tableLine(r HistoryRow) string {
	head := r.Name
	if r.Note != "" {
		head += " · " + r.Note
	}
	cells := []string{r.When.Text, r.Time.Text, r.Pod.Text, r.PodCost.Text, r.Harness.Text, r.Model.Text, r.ModelCost.Text, r.Sub.Text}
	return head + " | " + strings.Join(cells, "|")
}

func tableLines(rows []HistoryRow) []string {
	out := []string{}
	for _, r := range rows {
		out = append(out, tableLine(r))
	}
	return out
}

func names(rows []HistoryRow) []string {
	out := []string{}
	for _, r := range rows {
		out = append(out, r.Name)
	}
	return out
}

func TestSweepRowsAreMixedWithTheMergesByTimeNewestFirstEachWithItsNameResultWhenAndCostAndARedDotForARedGoneOrFailedSweep(t *testing.T) {
	audit := caretaker("2026-11-25T11:30:00+00:00", "ok", fp(0.31))
	audit.Cards, audit.Link = []string{"a.md", "b.md", "c.md"}, "https://github.com/example-org/sample-app/pull/41"
	byField := sweep("map-audit", "2026-11-25T01:00:00+00:00", "ok", nil)
	byField.Cards, byField.PR = []string{"a.md"}, 42
	got := groupOf(inputs(
		ok("merged", "m", sources.MergedPullRequests{PRs: []sources.MergedPullRequest{mergedAt(9, "2026-11-25T11:00:00Z"), mergedAt(8, "2026-11-24T09:00:00Z")}}),
		sweepsOf(audit, sweep("downloads", "2026-11-25T10:00:00.123456+00:00", "gone", nil), sweep("full-suite", "2026-11-25T03:00:00+00:00", "green", fp(0.42)), byField,
			caretaker("2026-11-24T12:00:00+00:00", "failed", nil), caretaker("2026-11-23T12:00:00+00:00", "no pod", nil), sweep("full-suite", "2026-11-22T03:00:00+00:00", "red", nil))),
		FilterAll, now)
	want := []string{
		"Map caretaker · 3 cards · #41 | 25/11 11:30|?||$0.31||||",
		"#9 p | 25/11 11:00|||||||",
		"Downloads · gone | 25/11 10:00|?||||||",
		"Full suite · green | 25/11 03:00|?||$0.42||||",
		"Map caretaker · 1 card · #42 | 25/11 01:00|?||?||||",
		"Map caretaker · failed | 24/11 12:00|?||?||||",
		"#8 p | 24/11 09:00|||||||",
		"Map caretaker · no pod | 23/11 12:00|?||?||||",
		"Full suite · red | 22/11 03:00|?||?||||",
	}
	if rows := tableLines(got.Rows); !reflect.DeepEqual(rows, want) || got.Note != "" {
		t.Errorf("rows:\n got %q\nwant %q", rows, want)
	}
	if red := []string{got.Rows[2].Tone, got.Rows[5].Tone, got.Rows[8].Tone, got.Rows[0].Tone}; !reflect.DeepEqual(red, []string{"red", "red", "red", ""}) || got.Rows[0].URL != "https://github.com/example-org/sample-app/pull/41" || got.Rows[1].URL != "u" {
		t.Errorf("a red name for a red, gone or failed sweep, and the address of a row that has one: %q", red)
	}
}

func TestARunningLostOrRefusedSweepIsAPlainRowNotRedAndARefusedOneSaysWhy(t *testing.T) {
	refused := caretaker("2026-11-25T09:00:00+00:00", "refused", nil)
	refused.Reason = "no job service on this box: remake the box"
	got := groupOf(inputs(sweepsOf(sweep("full-suite", "2026-11-25T11:00:00+00:00", "running", nil), sweep("downloads", "2026-11-25T10:00:00+00:00", "lost", nil), refused)), FilterSweeps, now)
	want := []string{
		"Full suite · running | 25/11 11:00|?||?||||",
		"Downloads · lost | 25/11 10:00|?||||||",
		"Map caretaker · refused · no job service on this box: remake the box | 25/11 09:00|?||?||||",
	}
	if rows := tableLines(got.Rows); !reflect.DeepEqual(rows, want) || got.Rows[0].Tone != "" || got.Rows[1].Tone != "" || got.Rows[2].Tone != "" {
		t.Errorf("rows:\n got %q\nwant %q", rows, want)
	}
}

func TestEachRowReadsWhenRunningTimeRoundedUpAndCostAndANotLandedRunOrRefusedSweepKeepsItsWordsOnTheHeadingLine(t *testing.T) {
	seconds := func(s float64) *float64 { return &s }
	merged := mergedAt(9, "2026-11-25T11:00:00Z")
	merged.Seconds, merged.Cost, merged.Landed = seconds(845), fp(0.31), true
	unknown := mergedAt(8, "2026-11-25T10:00:00Z")
	unknown.Cost, unknown.Landed = fp(0.2), true
	run := sources.NotLanded{Number: 7, Plan: "p", URL: "u", At: "2026-11-25T09:00:00Z", Outcome: "suite_red", Cause: "test_x", Cost: fp(0.18), Seconds: seconds(3900)}
	green := sweep("full-suite", "2026-11-25T03:00:00+00:00", "green", fp(0.42))
	green.Ended = "2026-11-25T03:20:07+00:00"
	refused := caretaker("2026-11-25T02:00:00+00:00", "refused", nil)
	refused.Ended, refused.Reason = "2026-11-25T02:00:03+00:00", "no job service"
	got := groupOf(inputs(ok("merged", "m", sources.MergedPullRequests{PRs: []sources.MergedPullRequest{merged, unknown}, Runs: []sources.NotLanded{run}}),
		sweepsOf(green, refused)), FilterAll, now)
	want := []string{
		"#9 p | 25/11 11:00|00:15||$0.31||||",
		"#8 p | 25/11 10:00|?||$0.20||||",
		"#7 p · Not landed: tests failed · test_x | 25/11 09:00|01:05||$0.18||||",
		"Full suite · green | 25/11 03:00|00:21||$0.42||||",
		"Map caretaker · refused · no job service | 25/11 02:00|00:01||?||||",
	}
	if rows := tableLines(got.Rows); !reflect.DeepEqual(rows, want) {
		t.Errorf("rows:\n got %q\nwant %q", rows, want)
	}
}

func TestEachFilterChoiceKeepsOnlyItsKindExactlyOneIsChosenAndAnUnknownChoiceIsAll(t *testing.T) {
	in := inputs(ok("merged", "m", sources.MergedPullRequests{PRs: []sources.MergedPullRequest{mergedAt(9, "2026-11-25T11:00:00Z")}}),
		sweepsOf(sweep("downloads", "2026-11-25T10:00:00+00:00", "ok", nil)))
	for filter, want := range map[string][]string{FilterAll: {"#9 p", "Downloads · ok"}, FilterMerges: {"#9 p"}, FilterSweeps: {"Downloads · ok"}, "nonsense": {"#9 p", "Downloads · ok"}} {
		view := groupOf(in, filter, now)
		chosen := []string{}
		for _, c := range view.Choices {
			if c.Chosen {
				chosen = append(chosen, c.ID)
			}
		}
		if got := names(view.Rows); !reflect.DeepEqual(got, want) || view.Note != "" || len(chosen) != 1 || chosen[0] != HistoryFilter(filter) {
			t.Errorf("%s: rows %q, chosen %q, note %q; want rows %q", filter, got, chosen, view.Note, want)
		}
	}
	if view := groupOf(in, FilterAll, now); !reflect.DeepEqual(view.Choices, []HistoryChoice{{"all", "All", true}, {"merges", "Merges", false}, {"sweeps", "Sweeps", false}, {"pods", "Pods", false}}) {
		t.Errorf("choices: %+v", view.Choices)
	}
}

func TestWithNothingToShowUnderAChoiceTheNoteIsNothingMergedYetOrNoSweepsYetAndSweepsStillShowWhenNothingMerged(t *testing.T) {
	merged := ok("merged", "m", sources.MergedPullRequests{})
	for filter, want := range map[string]string{FilterAll: "Nothing merged yet", FilterMerges: "Nothing merged yet", FilterSweeps: "No sweeps yet", FilterPods: "No pods yet"} {
		if view := groupOf(inputs(merged, sweepsOf()), filter, now); len(view.Rows) != 0 || view.Note != want {
			t.Errorf("%s: %+v, want note %q", filter, view, want)
		}
	}
	one := groupOf(inputs(merged, sweepsOf(sweep("downloads", "2026-11-25T10:00:00+00:00", "ok", nil))), FilterAll, now)
	if len(one.Rows) != 1 || one.Note != "" {
		t.Errorf("a sweep with nothing merged: %+v", one)
	}
	if view := groupOf(inputs(merged, sweepsOf(sweep("downloads", "2026-11-25T10:00:00+00:00", "ok", nil))), FilterMerges, now); len(view.Rows) != 0 || view.Note != "Nothing merged yet" {
		t.Errorf("merges only: %+v", view)
	}
}

func TestSweepsThatCannotBeReadSayCantTellAndTheMergesStillShow(t *testing.T) {
	merged := ok("merged", "m", sources.MergedPullRequests{PRs: []sources.MergedPullRequest{mergedAt(9, "2026-11-25T11:00:00Z")}})
	broken := failed("sweeps", "Sweeps", "")
	if view := groupOf(inputs(merged, broken), FilterAll, now); !reflect.DeepEqual(names(view.Rows), []string{"#9 p"}) || view.Note != "Sweeps: can't tell" {
		t.Errorf("all: %+v", view)
	}
	if view := groupOf(inputs(merged, broken), FilterSweeps, now); len(view.Rows) != 0 || view.Note != "can't tell" {
		t.Errorf("sweeps: %+v", view)
	}
	if view := groupOf(inputs(merged, broken), FilterMerges, now); len(view.Rows) != 1 || view.Note != "" {
		t.Errorf("merges: %+v", view)
	}
	if view := groupOf(inputs(merged, pending("sweeps", "Sweeps")), FilterAll, now); len(view.Rows) != 1 || view.Note != "" {
		t.Errorf("sweeps not asked yet are no note beside the merges: %+v", view)
	}
	if view := groupOf(inputs(failed("merged", "m", "GitHubError: 502"), sweepsOf(sweep("downloads", "2026-11-25T10:00:00+00:00", "ok", nil))), FilterAll, now); len(view.Rows) != 1 || view.Note != "can't tell · GitHubError: 502" {
		t.Errorf("merges unreadable, sweeps shown: %+v", view)
	}
}

func TestASweepRowIsNoEvidenceOfALandingSoTheIdleWarningCountsFromHistorysMergeEvidenceAlone(t *testing.T) {
	latest := before(30 * time.Hour)
	recent := sweepsOf(sweep("full-suite", "2026-11-25T11:00:00+00:00", "green", nil), caretaker("2026-11-25T11:30:00+00:00", "ok", nil))
	want := "amber The Droplet has been idle for 30 h 00 min."
	for _, view := range []View{decide(dropletIdle(), dropletAged(72), history(latest)), decide(dropletIdle(), dropletAged(72), history(latest), recent)} {
		if len(view.Warnings) == 0 || view.Warnings[0].Level+" "+view.Warnings[0].Title != want {
			t.Errorf("warnings %+v, want %q", view.Warnings, want)
		}
	}
	if view := decide(dropletIdle(), dropletAged(72), history(latest), recent); len(view.History.Rows) != 2 {
		t.Errorf("the sweeps are rows: %+v", view.History.Rows)
	}
}

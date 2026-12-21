package words

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

func TestTheTimelineMixesMergesAndRunsThatDidNotLandNewestFirstWithARedLineForEachFailure(t *testing.T) {
	merged := func(n int, plan, at string, cost *float64) sources.MergedPullRequest {
		when, _ := time.Parse(time.RFC3339, at)
		return sources.MergedPullRequest{Number: n, Plan: plan, URL: fmt.Sprintf("u%d", n), MergedAt: when, Cost: cost, Landed: cost != nil}
	}
	run := func(n int, plan, url, at, outcome, cause string, cost *float64) sources.NotLanded {
		return sources.NotLanded{Number: n, Plan: plan, URL: url, At: at, Outcome: outcome, Cause: cause, Cost: cost}
	}
	reading := ok("merged", "m", sources.MergedPullRequests{Project: sample,
		PRs: []sources.MergedPullRequest{merged(9, "plan-9-demo", "2026-11-25T20:34:00Z", fp(0.55)), merged(8, "plan-8-x", "2026-11-24T08:05:00Z", nil), merged(7, "plan-7-old", "2026-11-20T09:00:00Z", fp(0.2))},
		Runs: []sources.NotLanded{run(9, "plan-9-demo", "u9", "2026-11-25T19:00:00Z", "suite_red", "test defect", fp(0.18)), run(10, "plan-10-y", "u10", "2026-11-25T22:02:00Z", "head_moved", "", nil),
			run(99, "", "u99", "2026-11-24T10:00:00Z", "gate_red", "unclassified", fp(0.1)), run(11, "plan-11-z", "u11", "2026-11-25T21:30:00Z", "static_red", "static check", nil),
			run(12, "plan-12-w", "u12", "2026-11-25T18:00:00Z", "stopped", "", nil), run(13, "plan-13-v", "u13", "2026-11-25T17:00:00Z", "master_moved", "", nil),
			run(14, "plan-14-u", "u14", "2026-11-25T16:00:00Z", "result_unreadable", "", nil), run(15, "plan-15-t", "u15", "2026-11-25T15:00:00Z", "something_new", "", nil)}})
	now := time.Date(2026, 11, 25, 23, 0, 0, 0, time.UTC)
	got := Decide(with(reading), now, 0, listed).History
	want := []string{
		"#10 plan-10-y · Not landed: branch moved | 25/11 22:02|?||?||||",
		"#11 plan-11-z · Not landed: static checks failed · static check | 25/11 21:30|?||?||||",
		"#9 plan-9-demo | 25/11 20:34|?||$0.55||||",
		"#9 plan-9-demo · Not landed: tests failed · test defect | 25/11 19:00|?||$0.18||||",
		"#12 plan-12-w · Not landed: stopped | 25/11 18:00|?||?||||",
		"#13 plan-13-v · Not landed: branch moved | 25/11 17:00|?||?||||",
		"#14 plan-14-u · Not landed: outcome unknown | 25/11 16:00|?||?||||",
		"#15 plan-15-t · Not landed: something_new | 25/11 15:00|?||?||||",
		"#99 · Not landed: over the time limit · unclassified | 24/11 10:00|?||$0.10||||",
		"#8 plan-8-x | 24/11 08:05|||||||",
		"#7 plan-7-old | 20/11 09:00|?||$0.20||||",
	}
	if rows := tableLines(got.Rows); !reflect.DeepEqual(rows, want) || got.Note != "" {
		t.Errorf("rows:\n got %q\nwant %q", rows, want)
	}
	if got.Rows[0].Tone != "red" || got.Rows[2].Tone != "" || got.Rows[2].URL != "u9" {
		t.Errorf("a red heading for a run that did not land, a plain one for a merge, each with its address: %+v", got.Rows[:3])
	}
}

func TestAHistoryThatCannotBeReadSaysSoBesideTheOpenListWhichStillShowsAndNothingMergedSaysThat(t *testing.T) {
	cases := []struct {
		name string
		in   sources.Result
		note string
	}{{"cannot", failed("merged", "m", "GitHubError: 502"), "can't tell · GitHubError: 502"}, {"not asked", pending("merged", "m"), "checking…"},
		{"empty", ok("merged", "m", sources.MergedPullRequests{}), "Nothing merged yet"}}
	for _, c := range cases {
		view := decide(c.in, ok("pulls", "p", queueOf(plain(2))))
		if len(view.History.Rows) != 0 || view.History.Note != c.note || view.Merges.Pulls.Count == nil || *view.Merges.Pulls.Count != 1 {
			t.Errorf("%s: %+v", c.name, view.History)
		}
	}
}

// Claim: a merge whose pull request has no landing run of its own has empty run cells; a merge with a run whose time or cost is not known
// still reads "?", and a figure that is known is never turned into nothing.
func TestAMergeWithNoLandingRunHasEmptyRunCellsAndAnUnknownFigureStillReadsQuestionMark(t *testing.T) {
	at := time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)
	seconds := 372.0
	row := func(pr sources.MergedPullRequest) HistoryRow {
		pr.Number, pr.MergedAt = 1, at
		rows := decide(ok("merged", "m", sources.MergedPullRequests{Project: sample, PRs: []sources.MergedPullRequest{pr}})).History.Rows
		if len(rows) != 1 {
			t.Fatalf("rows %+v", rows)
		}
		return rows[0]
	}
	if r := row(sources.MergedPullRequest{}); r.Time != blank || r.PodCost != blank {
		t.Errorf("no landing run: %+v %+v", r.Time, r.PodCost)
	}
	if r := row(sources.MergedPullRequest{Landed: true}); r.Time.Text != "?" || r.PodCost.Text != "?" {
		t.Errorf("a landing result whose cost and time cannot be read: %+v %+v", r.Time, r.PodCost)
	}
	if r := row(sources.MergedPullRequest{Landed: true, Seconds: &seconds}); r.Time.Text != "00:07" || r.PodCost.Text != "?" {
		t.Errorf("a run of unknown cost: %+v %+v", r.Time, r.PodCost)
	}
	if r := row(sources.MergedPullRequest{Landed: true, Cost: fp(0)}); r.Time.Text != "?" || r.PodCost.Text != "$0.00" {
		t.Errorf("a run that cost nothing and whose time is not known: %+v %+v", r.Time, r.PodCost)
	}
}

// Claim: History and the open pull requests cover every listed project, newest first, and the hover of a row names its project where more
// than one is listed.
func TestHistoryAndTheMergesTabCoverEveryListedProject(t *testing.T) {
	two := listed
	two.Projects = []string{"app", "lib"}
	merged := func(project string, n int, at time.Time) sources.Result {
		return sources.Result{Name: sources.SourceName("merged", project), Label: "m", Value: sources.MergedPullRequests{Project: project,
			PRs: []sources.MergedPullRequest{{Number: n, Plan: "plan-" + project, MergedAt: at, Cost: fp(0.1), Landed: true}}}}
	}
	var open githubapp.Pull
	open.Number, open.Head.Ref, open.Base.Ref = 7, "wip/plan-lib", "trunk"
	results := append(with(merged("app", 3, now.Add(-time.Hour)), merged("lib", 3, now.Add(-2*time.Hour))),
		sources.Result{Name: sources.SourceName("pulls", "lib"), Value: sources.PullRequests{Project: "lib", Target: "trunk", Pulls: []sources.OpenPull{{Pull: open}}}})
	view := Decide(results, now, 0, two)
	if len(view.History.Rows) != 2 || view.History.Rows[0].Name != "#3 plan-app" || view.History.Rows[1].Name != "#3 plan-lib" ||
		!strings.HasSuffix(view.History.Rows[1].Hover, "\nProject lib") {
		t.Errorf("one row for each project's merge: %+v", view.History.Rows)
	}
	if rows := view.Merges.Pulls.Rows; len(rows) != 1 || rows[0].Name != "#7 plan-lib" {
		t.Errorf("a pull request of the second project, against its own target: %+v", rows)
	}
	if hover := Decide(with(merged("app", 3, now)), now, 0, listed).History.Rows[0].Hover; strings.Contains(hover, "Project") {
		t.Errorf("one project listed: no project named: %q", hover)
	}
	partly := Decide(append(with(merged("app", 3, now)), sources.Result{Name: sources.SourceName("merged", "lib"), CantTell: true, Why: "GitHub is down"}), now, 0, two).History
	if len(partly.Rows) != 1 || partly.Note != "can't tell · lib: GitHub is down" {
		t.Errorf("a project that cannot be read says so beside the rows of the one that can: %+v", partly)
	}
}

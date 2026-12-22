package words

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/landing/selfupdate"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

func line(r Row) string { return strings.Join([]string{r.Dot, r.Name, r.Sub, r.Figure}, " | ") }

func lines(rows []Row) []string {
	out := []string{}
	for _, r := range rows {
		out = append(out, line(r))
	}
	return out
}

func same(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("%s:\n got %q\nwant %q", what, got, want)
	}
}

func TestTheMergingGroupNamesEachRunnerAndThePullRequestBeingMerged(t *testing.T) {
	open := func(number int, ref string) sources.PullRequests {
		var pr githubapp.Pull
		pr.Number, pr.Head.Ref, pr.Base.Ref = number, ref, "main"
		return sources.PullRequests{Project: sample, Target: "main", Pulls: []sources.OpenPull{{Pull: pr}}}
	}
	rows := []struct {
		name    string
		changes []sources.Result
		status  string
		want    []string
	}{
		{"the Droplet down is one line saying so", nil, "down", []string{"down | Merge runner | down · approved pull requests wait | "}},
		{"no listed project has a Droplet: no line of its own", []sources.Result{{Name: "droplet", Label: "Droplet", Absent: true}}, "down",
			[]string{"down | Merge runner | down · approved pull requests wait | "}},
		{"a runner that is up shows its age and cost, an idle one says idle", []sources.Result{dropletUp, dropletIdle()}, "idle",
			[]string{"up | Droplet sample-ci | s-1vcpu-1gb · lon1 · up 1 h 30 min | $0.013"}},
		{"the pull request being merged gets its own line", []sources.Result{dropletUp, mergingOn(5, ""), ok("pulls", "p", open(5, "wip/plan-5-demo"))}, "busy",
			[]string{"busy | Droplet sample-ci | s-1vcpu-1gb · lon1 · up 1 h 30 min | $0.013", "none | PR #5 | plan-5-demo | "}},
		{"its step shows on the pull request, not on the runner line", []sources.Result{dropletUp, mergingOn(5, "running the tests, 45% · 6 min"), ok("pulls", "p", open(5, "wip/plan-5-demo"))}, "busy",
			[]string{"busy | Droplet sample-ci | s-1vcpu-1gb · lon1 · up 1 h 30 min | $0.013", "none | PR #5 | plan-5-demo · running the tests, 45% · 6 min | "}},
		{"the Droplet's run names its pull request from the open list and shows its step",
			[]sources.Result{dropletUp, ok("droplet_merge", "m", sources.DropletMerge{Up: true, Merging: true, PullRequest: intp(2), Step: "renting a GPU machine · 1 min"}),
				ok("pulls", "p", open(2, "wip/plan-2-demo"))}, "busy",
			[]string{"busy | Droplet sample-ci | s-1vcpu-1gb · lon1 · up 1 h 30 min | $0.013", "none | PR #2 | plan-2-demo · renting a GPU machine · 1 min | "}},
		{"a pull request the runner names shows by number when the list cannot be read",
			[]sources.Result{dropletUp, ok("droplet_merge", "m", sources.DropletMerge{Up: true, Merging: true, PullRequest: intp(2)}), failed("pulls", "p", "")}, "busy",
			[]string{"busy | Droplet sample-ci | s-1vcpu-1gb · lon1 · up 1 h 30 min | $0.013", "none | PR #2 |  | "}},
		{"a runner merging without saying which is not guessed",
			[]sources.Result{dropletUp, ok("droplet_merge", "m", sources.DropletMerge{Up: true, Merging: true})}, "busy",
			[]string{"busy | Droplet sample-ci | s-1vcpu-1gb · lon1 · up 1 h 30 min | $0.013", "none | Merging | can't tell which pull request | "}},
		{"a source that cannot tell shows its reason", []sources.Result{failed("droplet", "Droplet sample-ci", "the box can't be read")}, "can't tell",
			[]string{"unknown | Droplet sample-ci | can't tell · the box can't be read | "}},
		{"a source not asked yet says checking", []sources.Result{pending("droplet", "Droplet sample-ci")}, "can't tell",
			[]string{"unknown | Droplet sample-ci | checking… | "}},
		{"the Droplet's start is not ready yet", []sources.Result{ok("droplet", "Droplet sample-ci", sources.Droplet{Up: true, UpSeconds: 200, Place: "p"}), ok("droplet_merge", "m", sources.DropletMerge{})}, "starting",
			[]string{"busy | Droplet sample-ci | p · up 3 min 20 s · starting… not ready yet | "}},
		{"the Droplet up for long and still not answering", []sources.Result{ok("droplet", "Droplet sample-ci", sources.Droplet{Up: true, UpSeconds: 700, Place: "p"}), ok("droplet_merge", "m", sources.DropletMerge{})}, "not answering",
			[]string{"busy | Droplet sample-ci | p · up 11 min 40 s · up but not answering | "}},
	}
	for _, row := range rows {
		view := decide(row.changes...).Now.Merging
		same(t, row.name, lines(view.Rows), row.want...)
		if view.Status != row.status {
			t.Errorf("%s: status %q, want %q", row.name, view.Status, row.status)
		}
	}
}

func intp(n int) *int { return &n }

func TestTheDropletIsGreenOnlyWhenItIsReady(t *testing.T) {
	dropletOf := func(up float64) sources.Result {
		return ok("droplet", "Droplet sample-ci", sources.Droplet{Up: true, UpSeconds: up, Place: "p", CostPerHour: 0.01})
	}
	exit := func(code int) *int { return &code }
	stop := func(running bool, code *int, age time.Duration) sources.Result {
		return ok("activity", "Last command", sources.Activity{Action: "stop:droplet", Running: running, ExitCode: code, Age: age})
	}
	startRunning := ok("activity", "Last command", sources.Activity{Action: "start:droplet", Running: true, RunningActions: []string{"start:droplet"}})
	rows := []struct {
		name    string
		changes []sources.Result
		dot     string
		sub     string
	}{
		{"answering is ready and green", []sources.Result{dropletOf(5000), dropletIdle()}, "up", "p · up 1 h 23 min"},
		{"a start still running is not ready, even when it answers", []sources.Result{dropletOf(5000), dropletIdle(), startRunning}, "busy", "p · up 1 h 23 min · starting… not ready yet"},
		{"younger than a start takes and not answering", []sources.Result{dropletOf(599), ok("droplet_merge", "m", sources.DropletMerge{})}, "busy", "p · up 9 min 59 s · starting… not ready yet"},
		{"up as long as a start takes and not answering", []sources.Result{dropletOf(600), ok("droplet_merge", "m", sources.DropletMerge{})}, "busy", "p · up 10 min 00 s · up but not answering"},
		{"a stop running", []sources.Result{dropletOf(5000), dropletIdle(), ok("activity", "a", sources.Activity{Action: "stop_after:droplet", Running: true, RunningActions: []string{"stop_after:droplet"}})}, "busy", "Stopping the Droplet…"},
		{"a stop that ended well while the list still says up", []sources.Result{dropletOf(5000), dropletIdle(), stop(false, exit(0), 30*time.Second)}, "busy", "Stopping the Droplet…"},
		{"the same stop two minutes on", []sources.Result{dropletOf(5000), dropletIdle(), stop(false, exit(0), 2*time.Minute)}, "up", "p · up 1 h 23 min"},
		{"a stop that failed", []sources.Result{dropletOf(5000), dropletIdle(), stop(false, exit(1), 10*time.Second)}, "up", "p · up 1 h 23 min"},
	}
	for _, row := range rows {
		got := decide(row.changes...).Now.Merging.Rows
		if len(got) == 0 || got[0].Dot != row.dot || !strings.HasPrefix(got[0].Sub, row.sub) {
			t.Errorf("%s: %v, want %s %q", row.name, lines(got), row.dot, row.sub)
		}
	}
}

func TestTheDropletsDotFollowsItsIdleWarning(t *testing.T) {
	for _, row := range []struct {
		hours float64
		dot   string
		level string
	}{{23, "up", ""}, {24, "busy", Amber}, {48, "bad", Red}} {
		view := decide(dropletIdle(), dropletAged(row.hours), history(nil))
		level := ""
		if len(view.Warnings) > 0 {
			level = view.Warnings[0].Level
		}
		if level != row.level || view.Now.Merging.Rows[0].Dot != row.dot {
			t.Errorf("idle %v h: warning %q, dot %q, want %q and %q", row.hours, level, view.Now.Merging.Rows[0].Dot, row.level, row.dot)
		}
	}
}

func TestTheDropletsToolsWordsAndTheirAmberTone(t *testing.T) {
	const commit = "0123456789abcdef0123456789abcdef01234567"
	at := func(d time.Duration) string { return now.Add(-d).Format(time.RFC3339) }
	out := func(d time.Duration) time.Time { return now.Add(-d) }
	text := func(s string) *string { return &s }
	record := func(change func(*selfupdate.Record)) *selfupdate.Record {
		r := &selfupdate.Record{Tag: text("tools-v1.20.1"), Commit: commit, UpdatedAt: text(at(3*time.Hour + 5*time.Minute))}
		if change != nil {
			change(r)
		}
		return r
	}
	failure := &selfupdate.Failure{Tag: "tools-v1.21.0", BackTo: text("tools-v1.20.1"), At: at(40 * time.Minute)}
	tooling := func(newest string, newestAt time.Time) sources.Result {
		return ok("release", "t", sources.Releases{Project: sample, Lines: []sources.NewestRelease{{Name: "tools", Prefix: "tools-", Tag: newest, At: newestAt}}})
	}
	rows := []struct {
		name    string
		tools   sources.Result
		tooling sources.Result
		words   string
		amber   bool
	}{
		{"the newest release", ok("droplet_tools", "t", sources.DropletTools{Up: true, Record: record(nil)}), tooling("tools-v1.20.1", out(48*time.Hour)), "tools v1.20.1", false},
		{"ahead of the newest it was told of", ok("droplet_tools", "t", sources.DropletTools{Up: true, Record: record(func(r *selfupdate.Record) { r.Tag = text("tools-v1.21.0") })}), tooling("tools-v1.20.1", out(48*time.Hour)), "tools v1.21.0", false},
		{"a newer one just out", ok("droplet_tools", "t", sources.DropletTools{Up: true, Record: record(nil)}), tooling("tools-v1.21.0", out(14*time.Minute+59*time.Second)), "tools v1.20.1 · v1.21.0 out", false},
		{"a newer one out fifteen minutes", ok("droplet_tools", "t", sources.DropletTools{Up: true, Record: record(nil)}), tooling("tools-v1.21.0", out(15*time.Minute)), "tools v1.20.1 · v1.21.0 out", true},
		{"when it came out is not known: no claim", ok("droplet_tools", "t", sources.DropletTools{Up: true, Record: record(nil)}), tooling("tools-v1.21.0", time.Time{}), "tools v1.20.1 · v1.21.0 out", false},
		{"GitHub could not be read for the newest", ok("droplet_tools", "t", sources.DropletTools{Up: true, Record: record(nil)}), failed("release", "t", ""), "tools v1.20.1", false},
		{"updating", ok("droplet_tools", "t", sources.DropletTools{Up: true, Record: record(func(r *selfupdate.Record) { r.UpdatingTo = text("tools-v1.21.0") })}), tooling("tools-v1.21.0", out(2*time.Minute)), "updating to v1.21.0…", true},
		{"an update failed and went back", ok("droplet_tools", "t", sources.DropletTools{Up: true, Record: record(func(r *selfupdate.Record) { r.Failure = failure })}), tooling("tools-v1.21.0", out(50*time.Minute)), "tools v1.20.1 · v1.21.0 failed", true},
		{"not a release", ok("droplet_tools", "t", sources.DropletTools{Up: true, Record: record(func(r *selfupdate.Record) { r.Tag, r.UpdatedAt = nil, nil })}), tooling("tools-v1.21.0", out(24*time.Hour)), "not a release · 0123456", false},
		{"a note that could not be read", ok("droplet_tools", "t", sources.DropletTools{Up: true}), tooling("tools-v1.21.0", out(24*time.Hour)), "tools: can't tell", false},
		{"the question failed", failed("droplet_tools", "t", "the Droplet didn't answer"), tooling("tools-v1.20.1", time.Time{}), "tools: can't tell", false},
	}
	for _, row := range rows {
		got := toolsOf(inputs(row.tools, row.tooling), now)
		if got == nil || got.Words != row.words || got.Amber != row.amber {
			t.Errorf("%s: %+v, want %q amber %v", row.name, got, row.words, row.amber)
		}
	}
	for name, r := range map[string]sources.Result{"not asked": pending("droplet_tools", "t"), "off Tailscale": ok("droplet_tools", "t", sources.DropletTools{})} {
		if got := toolsOf(inputs(r), now); got != nil {
			t.Errorf("%s: said %+v", name, got)
		}
	}
	hover := toolsOf(inputs(ok("droplet_tools", "t", sources.DropletTools{Up: true, Record: record(func(r *selfupdate.Record) { r.Failure = failure })})), now).Hover
	if want := "commit 0123456\nupdated 3 h 05 min ago\nupdate to v1.21.0 failed 40 min 00 s ago, went back to v1.20.1"; hover != want {
		t.Errorf("hover %q, want %q", hover, want)
	}
	// The Droplet's runner line carries them on both tabs, in the same words.
	view := decide(dropletUp, dropletIdle(), ok("droplet_tools", "t", sources.DropletTools{Up: true, Record: record(func(r *selfupdate.Record) { r.Failure = failure })}),
		tooling("tools-v1.21.0", out(50*time.Minute)))
	for tab, rows := range map[string][]Row{"Now": view.Now.Merging.Rows, "Merges": view.Merges.Runner.Rows} {
		if row := rows[0]; !strings.HasSuffix(row.Sub, " · tools v1.20.1 · v1.21.0 failed") || row.Hover != hover {
			t.Errorf("the %s tab's Droplet line is %+v", tab, row)
		}
	}
	if now, merges := view.Now.Merging.Rows[0], view.Merges.Runner.Rows[0]; now != merges {
		t.Errorf("the tabs differ: Now %+v, Merges %+v", now, merges)
	}
}

func TestTheSpendBarHasThreePartsInProportionAndGoesRedAtTheMark(t *testing.T) {
	for _, row := range []struct {
		name    string
		reading sources.Result
		figure  string
		percent float64
		near    bool
		parts   []float64
	}{
		{"under the mark", spendOf(5, [3]int{4, 2, 1}, [3]float64{2, 1, 2}), "$5.00 of $10.00", 50, false, []float64{20, 10, 20}},
		{"over the mark the bar is of the total", spendOf(12.5, [3]int{4, 2, 1}, [3]float64{5, 2.5, 5}), "$12.50 of $10.00", 100, true, []float64{40, 20, 40}},
		{"a cent under", spendOf(9.99, [3]int{}, [3]float64{}), "$9.99 of $10.00", 100, false, []float64{0, 0, 0}},
		{"at the mark", spendOf(10, [3]int{}, [3]float64{}), "$10.00 of $10.00", 100, true, []float64{0, 0, 0}},
	} {
		bar := decide(row.reading).Now.Today.Spend
		var parts []float64
		for _, p := range bar.Parts {
			parts = append(parts, p.Percent)
		}
		if bar.Figure != row.figure || bar.Percent != row.percent || bar.Near != row.near || fmt.Sprint(parts) != fmt.Sprint(row.parts) {
			t.Errorf("%s: %+v, want %s %v %v %v", row.name, bar, row.figure, row.percent, row.near, row.parts)
		}
	}
	for name, r := range map[string]sources.Result{"cannot tell": failed("spend", "s", "boom"), "not asked": pending("spend", "s")} {
		bar := decide(r).Now.Today.Spend
		if bar.Percent != 0 || len(bar.Parts) != 0 || bar.Near || bar.Figure == "" {
			t.Errorf("%s: %+v", name, bar)
		}
	}
}

// The Droplet's update is read from its own project's releases: another project's line of the same prefix is not its, and another
// project that cannot be read hides nothing.
func TestTheDropletsNewestReleaseIsItsOwnProjectsEvenWhenAnotherCannotBeRead(t *testing.T) {
	line := func(project, tag string) sources.Releases {
		return sources.Releases{Project: project, Lines: []sources.NewestRelease{{Name: "tools", Prefix: "tools-", Tag: tag}}}
	}
	in := Inputs{BoxProject: sample, Releases: Reading[[]sources.Releases]{CantTell: true, Why: "other: refused",
		V: []sources.Releases{line("another", "tools-v9.0.0"), line(sample, "tools-v1.21.0")}}}
	if newest, _, found := newestOut(in, "tools-v1.20.1"); !found || newest != "tools-v1.21.0" {
		t.Errorf("newest %q found %v, want tools-v1.21.0", newest, found)
	}
}

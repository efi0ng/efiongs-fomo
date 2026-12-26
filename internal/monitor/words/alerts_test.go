package words

import (
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

func TestTheRulesJudgeEachLandingMachine(t *testing.T) {
	stopped := func(disk *float64) sources.Machine {
		m := machine("landing", sources.Stopped, 3600)
		m.DiskPerHour = disk
		return m
	}
	ci := machine("landing", sources.Running, 60)
	rows := []struct {
		name   string
		m      sources.Machine
		run    mergeRun
		level  string
		detail string // a part of the verdict's words
	}{
		{"a stopped machine is red with the disk's real price", stopped(fp(0.0021)), mergeBusy, Red, "$0.0021 an hour"},
		{"a stopped machine with no price says so", stopped(nil), mergeIdle, Red, "its price is not known"},
		{"a machine in a merge run", ci, mergeBusy, "", "merge run"},
		{"a machine with no merge run is unused", ci, mergeIdle, Red, "no merge run is going on"},
		{"a machine while the runner cannot be asked is not judged", ci, mergeUnknown, "", "can't tell if a merge run"},
	}
	for _, row := range rows {
		got := judge(row.m, row.run)
		if got.Level != row.level || !strings.Contains(got.Detail, row.detail) {
			t.Errorf("%s: %q %q, want %q containing %q", row.name, got.Level, got.Detail, row.level, row.detail)
		}
	}
}

func TestTheDropletIsIdleOnlyForTheTimeItsEvidenceCovers(t *testing.T) {
	const hour = time.Hour
	// The Droplet's own creation and History's latest attempt, in hours before now; "at least" when History's inputs cover less.
	droplet := func(hours float64) sources.Result { return dropletAged(hours) }
	almost := func(h float64) float64 { return h - 1.0/3600 }
	rows := []struct {
		name    string
		changes []sources.Result
		want    string // the warning's level and title, empty for none
	}{
		{"an hour short of a day", []sources.Result{dropletIdle(), droplet(almost(24)), history(before(6 * 24 * hour))}, ""},
		{"a day idle from creation is amber", []sources.Result{dropletIdle(), droplet(24), history(before(6 * 24 * hour))}, "amber The Droplet has been idle for 24 h 00 min."},
		{"a second short of two days is still amber", []sources.Result{dropletIdle(), droplet(almost(48)), history(before(6 * 24 * hour))}, "amber The Droplet has been idle for 47 h 59 min."},
		{"two days is red", []sources.Result{dropletIdle(), droplet(48), history(before(6 * 24 * hour))}, "red The Droplet has been idle for 48 h 00 min."},
		{"counted from the last attempt, a day is amber", []sources.Result{dropletIdle(), droplet(72), history(before(24 * hour))}, "amber The Droplet has been idle for 24 h 00 min."},
		{"counted from the last attempt, two days are red", []sources.Result{dropletIdle(), droplet(72), history(before(48 * hour))}, "red The Droplet has been idle for 48 h 00 min."},
		{"a recent attempt keeps an old Droplet quiet", []sources.Result{dropletIdle(), droplet(72), history(before(10 * time.Minute))}, ""},
		{"a merge run going on", []sources.Result{ok("droplet_merge", "m", sources.DropletMerge{Up: true, Merging: true}), droplet(60), history(nil)}, ""},
		{"a runner that cannot be asked leaves it unjudged", []sources.Result{failed("droplet_merge", "m", "x"), droplet(60), history(nil)}, ""},
		{"a Droplet that is not on Tailscale is not judged", []sources.Result{ok("droplet_merge", "m", sources.DropletMerge{}), droplet(60), history(nil)}, ""},
		{"a Droplet that is down", []sources.Result{dropletIdle(), ok("droplet", "d", sources.Droplet{}), history(nil)}, ""},
		{"History that cannot tell", []sources.Result{dropletIdle(), droplet(60), failed("merged", "m", "")}, ""},
		{"History not read yet", []sources.Result{dropletIdle(), droplet(60)}, ""},
		{"History's times that could not be told", []sources.Result{dropletIdle(), droplet(60), ok("merged", "m", sources.MergedPullRequests{Project: sample})}, ""},
	}
	for _, row := range rows {
		got := ""
		if found := decide(row.changes...).Warnings; len(found) > 0 {
			got = found[0].Level + " " + found[0].Title
		}
		if got != row.want {
			t.Errorf("%s: %q, want %q", row.name, got, row.want)
		}
	}
}

// Claim: with several projects listed, a merge of any of them is use of the Droplet: it is idle only as long as the one that merged last.
func TestTheDropletIsIdleOnlyAsLongAsEveryListedProjectIs(t *testing.T) {
	two := listed
	two.Projects = []string{"app", "lib"}
	merged := func(project string, ago time.Duration) sources.Result {
		at := now.Add(-ago)
		return sources.Result{Name: sources.SourceName("merged", project), Label: "m", Value: sources.MergedPullRequests{Project: project,
			Activity: &sources.HistoryActivity{Latest: &at, LatestPR: 1, CoveredSince: now.Add(-7 * 24 * time.Hour), CheckedAt: now}}}
	}
	got := func(app, lib time.Duration) string {
		found := Decide(with(dropletIdle(), dropletAged(100), merged("app", app), merged("lib", lib)), now, 0, two).Warnings
		if len(found) == 0 {
			return ""
		}
		return found[0].Level + " " + found[0].Title
	}
	if got(60*time.Hour, 60*time.Hour) != "red The Droplet has been idle for 60 h 00 min." {
		t.Errorf("both idle for 60 hours: %q", got(60*time.Hour, 60*time.Hour))
	}
	if got := got(60*time.Hour, 25*time.Hour); got != "amber The Droplet has been idle for 25 h 00 min." {
		t.Errorf("one merged 25 hours ago: %q", got)
	}
	if got := got(60*time.Hour, time.Hour); got != "" {
		t.Errorf("one merged an hour ago: %q", got)
	}
}

func TestAPageOfHistoryThatCoversLessOnlyGivesALowerBound(t *testing.T) {
	covered := func(since time.Duration, latest *time.Time) sources.Result {
		return ok("merged", "History", sources.MergedPullRequests{Project: sample, Activity: &sources.HistoryActivity{Latest: latest, LatestPR: 9,
			CoveredSince: now.Add(-since), CheckedAt: now}})
	}
	rows := []struct {
		name    string
		covered time.Duration
		want    string
	}{
		{"23 hours covered", 23 * time.Hour, ""},
		{"24 hours covered", 24 * time.Hour, "amber The Droplet has been idle for at least 24 h 00 min."},
		{"48 hours covered", 48 * time.Hour, "red The Droplet has been idle for at least 48 h 00 min."},
	}
	for _, row := range rows {
		found := decide(dropletIdle(), dropletAged(100), covered(row.covered, nil)).Warnings
		got := ""
		if len(found) > 0 {
			got = found[0].Level + " " + found[0].Title
		}
		if got != row.want {
			t.Errorf("%s: %q, want %q", row.name, got, row.want)
		}
	}
}

func TestARunSeenToEndWaitsForHistoryToShowIt(t *testing.T) {
	started, idleAt := now.Add(-10*time.Minute), now.Add(-time.Minute)
	droplet := dropletAged(100)
	activity := func(checked time.Time, latest *time.Time) sources.HistoryActivity {
		return sources.HistoryActivity{Latest: latest, LatestPR: 9, CoveredSince: now.Add(-7 * 24 * time.Hour), CheckedAt: checked}
	}
	seen := []sources.ObservedMerge{{StartedAt: started, IdleAt: idleAt, Number: 9}}
	created := droplet.Value.(sources.Droplet).CreatedAt
	failedAt := now.Add(-30 * time.Hour)
	if _, _, ok := activity(idleAt.Add(-time.Second), &failedAt).IdleFor(created, seen); ok {
		t.Error("a poll that began before the run ended counted its idle time")
	}
	d, lower, ok2 := activity(now, &failedAt).IdleFor(created, seen)
	if !ok2 || !lower || d != time.Minute {
		t.Errorf("a run History does not show yet gave %v (lower bound %v, known %v), want 1 min counted from when it was seen idle", d, lower, ok2)
	}
	done := now.Add(-30 * time.Second)
	d, lower, ok2 = activity(now, &done).IdleFor(created, seen)
	if !ok2 || lower || d != 30*time.Second {
		t.Errorf("a run History shows gave %v (lower bound %v), want 30 s from the attempt", d, lower)
	}
}

func TestSpendAtTheCapWarnsThatTheTotalIsOverAndRunsGoOn(t *testing.T) {
	title := func(r sources.Result) string {
		if w := spendWarning(inputs(r).Spend); len(w) > 0 {
			return w[0].Level + " " + w[0].Title + " | " + w[0].Detail
		}
		return ""
	}
	const over = "amber Pod runs have cost $10.00 of $10.00 today. | The day's total is over; runs go on."
	for name, row := range map[string]struct {
		r    sources.Result
		want string
	}{"a cent under": {spendOf(9.99, [3]int{}, [3]float64{}), ""}, "at the cap": {spendOf(10, [3]int{}, [3]float64{}), over},
		"at the cap, scheduled runs unread": {ok("spend", "s", sources.SpendToday{Cap: 10, Spent: 10, ScheduledUnread: true}), strings.Replace(over, "cost $", "cost ~$", 1)},
		"cannot tell":                       {failed("spend", "s", "no key"), ""}, "not asked": {pending("spend", "s"), ""}} {
		if got := title(row.r); got != row.want {
			t.Errorf("%s: %q, want %q", name, got, row.want)
		}
	}
}

func TestMachinesDoingNothingAreOneRedWarning(t *testing.T) {
	disk := machine("landing", sources.Stopped, 0)
	disk.Provider, disk.ID, disk.Card, disk.DiskPerHour = "vastai", "b", "RTX 3090", fp(0.0021)
	idle := machine("landing", sources.Running, 7200)
	idle.ID = "a"
	busy := machine("landing", sources.Running, 60)
	busy.ID = "c"
	view := decide(machines(idle, busy), ok("machines_vastai", "Vast.ai", sources.Machines{Machines: []sources.Machine{disk}}))
	var got []string
	for _, w := range view.Warnings {
		got = append(got, w.Level+" "+w.Title+" | "+w.Detail)
	}
	want := []string{"red 3 GPU machines doing nothing. | RTX 4090: no merge run is going on. RTX 4090: no merge run is going on. RTX 3090: stopped, its disk is still billed ($0.0021 an hour)."}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("warnings %q, want %q", got, want)
	}
	if view.Header.Colour != Red || view.Header.Label != "Costing money for nothing" {
		t.Errorf("the header is %+v, want red", view.Header)
	}
}

func TestEachFailedProviderIsOneAmberWarningWithItsReasonOnOneLineCutAndNoneWhenThePoolCannotBeRead(t *testing.T) {
	long := "401 unauthorized\n" + strings.Repeat("é", 200)
	pool := sources.Pool{Failed: []sources.FailedProvider{{Provider: "runpod", Error: "no key"}, {Provider: "vast", Error: long}}}
	found := poolWarnings(inputs(ok("pool", "Review pool", pool)).Pool)
	cut := []rune("401 unauthorized " + strings.Repeat("é", 200))[:119]
	if len(found) != 2 || found[0].Level != Amber || found[0].Title != "RunPod isn't answering the pod pool." || found[0].Detail != "no key" ||
		found[1].Title != "Vast.ai isn't answering the pod pool." || found[1].Detail != string(cut)+"…" {
		t.Errorf("warnings: %+v", found)
	}
	for name, r := range map[string]sources.Result{"cannot tell": failed("pool", "p", "no answer"), "not asked": pending("pool", "p"), "none failed": ok("pool", "p", sources.Pool{})} {
		if got := poolWarnings(inputs(r).Pool); got != nil {
			t.Errorf("%s: warned %+v", name, got)
		}
	}
}

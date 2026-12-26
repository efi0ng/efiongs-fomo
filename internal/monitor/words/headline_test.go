package words

import (
	"slices"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/results"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

func TestTheHeadlineIsAsQuietAsWhatIsRunningAndNeverHidesASourceThatFailed(t *testing.T) {
	stopped := machine("landing", sources.Stopped, 60)
	stopped.DiskPerHour = fp(0.0021)
	pod := machine("review", sources.Running, 60)
	rows := []struct {
		name    string
		changes []sources.Result
		red     bool
		want    Headline
	}{
		{"nothing running is green and free", nil, false, Headline{Green, 0, "Nothing is costing money"}},
		{"anything costing money is amber", []sources.Result{dropletUp}, false, Headline{Amber, 0.00893, "Running now"}},
		{"a source that cannot tell keeps a quiet headline from looking green", []sources.Result{failed("droplet", "d", "no key")}, false,
			Headline{Grey, 0, "Can't tell what is running"}},
		{"a source not asked yet says checking", []sources.Result{pending("droplet", "d")}, false, Headline{Grey, 0, "Checking…"}},
		{"a failed source beside one that costs is still amber", []sources.Result{failed("machines_vastai", "v", "x"), dropletUp}, false,
			Headline{Amber, 0.00893, "Running now"}},
		{"a failed reading adds no cost", []sources.Result{failed("droplet", "d", "")}, false, Headline{Grey, 0, "Can't tell what is running"}},
		{"a warning that money goes to waste is red", []sources.Result{machines(machine("landing", sources.Running, 60))}, true,
			Headline{Red, 0.69, "Costing money for nothing"}},
		{"a stopped machine adds its disk", []sources.Result{machines(stopped)}, false, Headline{Amber, 0.0021, "Running now"}},
		{"a pool pod costs once, at the provider's price", []sources.Result{machines(pod)}, false, Headline{Amber, 0.69, "Running now"}},
	}
	for _, row := range rows {
		got := headline(inputs(row.changes...), row.red)
		if got != row.want {
			t.Errorf("%s: %+v, want %+v", row.name, got, row.want)
		}
	}
}

func TestOnePriceAnHourIsWrittenOneWayWhereverItShows(t *testing.T) {
	for in, want := range map[float64]string{0.0021: "$0.0021", 0.00893: "$0.0089", 0.69: "$0.690", 1.5: "$1.50", 0: "$0.00"} {
		if got := Hourly(in); got != want {
			t.Errorf("Hourly(%v) = %s, want %s", in, got, want)
		}
	}
	if got := Money(2.5); got != "$2.50" {
		t.Errorf("Money(2.5) = %s", got)
	}
}

func TestTheFootShowsTheMonitorsVersion(t *testing.T) {
	for in, want := range map[string]string{"v0.1.0": "monitor v0.1.0", "": "monitor version: can't tell"} {
		if got := VersionWords(in); got != want {
			t.Errorf("VersionWords(%q) = %q, want %q", in, got, want)
		}
	}
}

// Claim: the header's second figure is the rented machines that are not the Factory's, shown only when there are some, with their number on
// hover, and it never changes the header's colour or the cost an hour.
func TestTheHeaderSaysWhatTheRestOfTheAccountCostsOnlyWhenThereIsSomeAndNeverChangesItsColour(t *testing.T) {
	rest := func(runpod, vast sources.Rest) []sources.Result {
		return []sources.Result{ok("machines_runpod", "RunPod", sources.Machines{Rest: runpod}), ok("machines_vastai", "Vast.ai", sources.Machines{Rest: vast})}
	}
	none := decide(rest(sources.Rest{}, sources.Rest{})...).Header
	if none.Rest != "" || none.RestHover != "" {
		t.Errorf("no such machines: no second figure: %+v", none)
	}
	unread := failed("machines_vastai", "Vast.ai", "no key")
	for name, row := range map[string]struct {
		changes, without []sources.Result // the same readings with no rest in them: the colour and the rate must be theirs
		figure, hover    string
	}{
		"two machines of two providers": {rest(sources.Rest{Count: 1, CostPerHour: 0.5}, sources.Rest{Count: 1, CostPerHour: 0.41}), rest(sources.Rest{}, sources.Rest{}),
			"+ $0.91 not Factory", "2 rented machines are not the Factory's"},
		"one machine": {rest(sources.Rest{Count: 1, CostPerHour: 0.004}, sources.Rest{}), rest(sources.Rest{}, sources.Rest{}),
			"+ $0.0040 not Factory", "1 rented machine is not the Factory's"},
		"a provider that cannot tell adds none": {[]sources.Result{ok("machines_runpod", "RunPod", sources.Machines{Rest: sources.Rest{Count: 3, CostPerHour: 1}}), unread},
			[]sources.Result{unread}, "+ $1.00 not Factory", "3 rented machines are not the Factory's"},
	} {
		got, base := decide(row.changes...).Header, decide(row.without...).Header
		if got.Rest != row.figure || got.RestHover != row.hover || got.Colour != base.Colour || got.Label != base.Label || got.Rate != base.Rate {
			t.Errorf("%s: %+v, want %q %q, and the colour and the rate of %+v", name, got, row.figure, row.hover, base)
		}
	}
}

func TestTheBalancesAreALineOfTheirOwnWithTodaysWordsForNotKnownYet(t *testing.T) {
	for name, row := range map[string]struct {
		changes []sources.Result
		want    string
	}{
		"both known":      {nil, "RunPod $14.90 · Vast.ai $6.10"},
		"one not asked":   {[]sources.Result{pending("balance_vastai", "Vast.ai")}, "RunPod $14.90 · Vast.ai …"},
		"one cannot tell": {[]sources.Result{failed("balance_runpod", "RunPod", "no key")}, "RunPod can't tell · Vast.ai $6.10"},
	} {
		view := decide(row.changes...)
		if view.Balance != row.want {
			t.Errorf("%s: %q, want %q", name, view.Balance, row.want)
		}
	}
}

// Claim: each of the header's counts shows the state of its own reading. Merges is every project's pull requests merged into its
// target on the clock's UTC day, whoever merged them and whether the spend is read or not; a project whose scheduled records could not
// be fetched leaves Other "?" and the total "~".
func TestTheHeaderCountsTodaysMergesTestsAndOtherEachInTheStateOfItsOwnReading(t *testing.T) {
	two := listed
	two.Projects = []string{"app", "lib"}
	at := now.In(time.FixedZone("east", 14*3600)) // the 26th there, the 25th in UTC
	pr := func(number int, mergedAt time.Time, into bool) sources.MergedPullRequest {
		return sources.MergedPullRequest{Number: number, MergedAt: mergedAt, IntoTarget: into}
	}
	midnight := time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC)
	of := func(kind, project string, v any) sources.Result {
		return sources.Result{Name: sources.SourceName(kind, project), Value: v}
	}
	appMerged := of("merged", "app", sources.MergedPullRequests{Project: "app", PRs: []sources.MergedPullRequest{pr(1, midnight, true),
		pr(2, midnight.Add(-time.Second), true), pr(3, midnight.Add(time.Hour), false)}})
	libMerged := of("merged", "lib", sources.MergedPullRequests{Project: "lib", PRs: []sources.MergedPullRequest{pr(4, midnight.Add(time.Hour), true)}})
	spendOfProject := func(project string, unread bool) sources.Result {
		return of("spend", project, sources.SpendToday{Day: "2026-11-25", Cap: 10, Spent: 1, ScheduledUnread: unread, Kinds: []results.Spend{
			{Kind: "merges", Runs: 1, Cost: 0.5}, {Kind: "tests", Runs: 3}, {Kind: "scheduled", Runs: 2, Cost: 0.5}}})
	}
	app, lib := spendOfProject("app", false), spendOfProject("lib", false)
	cannot := func(kind, project string) sources.Result {
		return sources.Result{Name: sources.SourceName(kind, project), CantTell: true, Why: "boom"}
	}
	waiting := func(kind, project string) sources.Result {
		return sources.Result{Name: sources.SourceName(kind, project), Pending: true}
	}
	for _, row := range []struct {
		name                 string
		readings             []sources.Result
		merges, tests, other string
		figure               string
	}{
		{"all read", []sources.Result{appMerged, libMerged, app, lib}, "2", "6", "4", "$2.00 of $10.00"},
		{"spend not asked yet", []sources.Result{appMerged, libMerged, waiting("spend", "app"), lib}, "2", "…", "…", "checking…"},
		{"spend cannot be read", []sources.Result{appMerged, libMerged, cannot("spend", "app"), lib}, "2", "?", "?", "can't tell · app: boom"},
		{"one project's scheduled records unread", []sources.Result{appMerged, libMerged, app, spendOfProject("lib", true)}, "2", "6", "?", "~$2.00 of $10.00"},
		{"one project's merges cannot be read", []sources.Result{appMerged, cannot("merged", "lib"), app, lib}, "?", "6", "4", "$2.00 of $10.00"},
		{"one project's merges not asked yet", []sources.Result{appMerged, waiting("merged", "lib"), app, lib}, "…", "6", "4", "$2.00 of $10.00"},
	} {
		view := Decide(row.readings, at, 0, two)
		want := []Run{{Kind: "merges", Label: "Merges", Count: row.merges}, {Kind: "tests", Label: "Tests", Count: row.tests},
			{Kind: "scheduled", Label: "Other", Count: row.other}}
		if !slices.Equal(view.Header.Runs, want) || view.Now.Today.Spend.Figure != row.figure {
			t.Errorf("%s: %+v %q, want %+v %q", row.name, view.Header.Runs, view.Now.Today.Spend.Figure, want, row.figure)
		}
	}
	if rows := Decide([]sources.Result{appMerged}, at, 0, listed).History.Rows; len(rows) != 3 {
		t.Errorf("History lists every merge, into another branch too: %+v", rows)
	}
	// A landing run that failed cost money and merged nothing.
	failedRun := decide(spendOf(2, [3]int{1, 0, 0}, [3]float64{2, 0, 0}),
		ok("merged", "m", sources.MergedPullRequests{Runs: []sources.NotLanded{{Number: 5, At: "2026-11-25T09:00:00Z", Outcome: "tests_failed"}}}))
	if failedRun.Header.Runs[0].Count != "0" || failedRun.Now.Today.Spend.Parts[0].Percent != 20 {
		t.Errorf("a failed landing run is money in the bar and no merge: %+v %+v", failedRun.Header.Runs, failedRun.Now.Today.Spend)
	}
}

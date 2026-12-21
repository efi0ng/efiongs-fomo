package words

import (
	"testing"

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

func TestTheHeaderCountsTodaysMergesTestsAndSoaksEachUnderItsLabel(t *testing.T) {
	counts := func(runs []Run) (out [][2]string) {
		for _, r := range runs {
			out = append(out, [2]string{r.Label, r.Count})
		}
		return
	}
	rows := []struct {
		name    string
		reading sources.Result
		want    [][2]string
	}{
		{"counts by kind", spendOf(1, [3]int{3, 1, 2}, [3]float64{0.5, 0.3, 0.2}), [][2]string{{"Merges", "3"}, {"Tests", "1"}, {"Soaks", "2"}}},
		{"nothing run is zero, not hidden", spendOf(0, [3]int{}, [3]float64{}), [][2]string{{"Merges", "0"}, {"Tests", "0"}, {"Soaks", "0"}}},
		{"not asked yet", pending("spend", "s"), [][2]string{{"Merges", "…"}, {"Tests", "…"}, {"Soaks", "…"}}},
		{"cannot tell hides them", failed("spend", "s", "boom"), nil},
	}
	for _, row := range rows {
		if got := counts(decide(row.reading).Header.Runs); len(got) != len(row.want) || (len(got) > 0 && [3][2]string(got) != [3][2]string(row.want)) {
			t.Errorf("%s: %v, want %v", row.name, got, row.want)
		}
	}
}

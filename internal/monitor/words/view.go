package words

import (
	"fmt"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

// Header is the cost an hour of everything of the Factory's that runs, with its colour, the day's three counts and, small and grey
// under the cost, what the rented machines that are not the Factory's cost an hour. Rate is also the pill's figure.
type Header struct {
	Colour    string `json:"colour"`
	Label     string `json:"label"`
	Rate      string `json:"rate"`
	Runs      []Run  `json:"runs"`      // always the three; the page hides them only when it got no model at all
	Rest      string `json:"rest"`      // "+ $0.91 not Factory"; empty when there are no such machines. It never changes the colour.
	RestHover string `json:"restHover"` // how many they are
}

// TodayView is the day's two spend bars: the pod runs and the models.
type TodayView struct {
	Spend SpendBar `json:"spend"`
	Model ModelBar `json:"model"`
}

// NowView is the Now tab.
type NowView struct {
	Today   TodayView   `json:"today"`
	Merging MergingView `json:"merging"`
	Pods    PodsView    `json:"pods"`
}

// View is everything the header, the warnings, the tabs and the balances say; the page draws it and decides nothing.
type View struct {
	Header   Header        `json:"header"`
	Warnings []Warning     `json:"warnings"`
	Now      NowView       `json:"now"`
	Merges   MergesView    `json:"merges"`
	History  HistoryView   `json:"history"`
	Balance  string        `json:"balance"`  // the line above the status bar on every tab: "RunPod $14.90 · Vast.ai $6.10"
	Activity *ActivityView `json:"activity"` // where the last command stands; null when none has run
}

// Decide is the words and states of the latest readings. now is the wall clock, in the zone the times are told in; steady is seconds on
// any steady clock, which counts how long the window has been up.
func Decide(results []sources.Result, now time.Time, steady float64, setup Setup) View {
	in := InputsOf(results, setup)
	in.Now, in.WindowAge = now, time.Duration(steady*float64(time.Second))
	pods, warnings := assess(in)
	if warnings == nil {
		warnings = []Warning{}
	}
	red := false
	levels := map[string]string{}
	for _, w := range warnings {
		red = red || w.Level == Red
		if w.Source != "" {
			levels[w.Source] = w.Level
		}
	}
	head := headline(in, red)
	rest, restHover := restOf(in)
	ph := phases(in, in.running())
	view := View{
		Header:   Header{Colour: head.Colour, Label: head.Label, Rate: Money(head.CostPerHour), Runs: runsToday(in), Rest: rest, RestHover: restHover},
		Warnings: warnings,
		Now: NowView{Today: TodayView{Spend: spendBar(in.Spend), Model: modelBar(in, now)}, Merging: mergingGroup(in, true, levels, ph, now),
			Pods: podsGroup(in, pods)},
		Merges:  mergesTab(in, levels, ph, now),
		History: historyGroup(in, FilterAll, now), Balance: balanceLine(in), Activity: activityView(in),
	}
	switch {
	case setup.ReadOnly:
		view.keepRunnable(func(string) bool { return false })
	case setup.Runs != nil:
		view.keepRunnable(setup.Runs)
	}
	return view
}

// restOf is the header's small figure for the rented machines that are not the Factory's: what they cost an hour and, on hover, how
// many they are. Empty when the providers list none (a provider that could not be read adds none: the figure only says what is known).
func restOf(in Inputs) (figure, hover string) {
	count, cost := 0, 0.0
	for _, r := range []Reading[sources.Machines]{in.RunPod, in.VastAI} {
		if r.OK() {
			count += r.V.Rest.Count
			cost += r.V.Rest.CostPerHour
		}
	}
	if count == 0 {
		return "", ""
	}
	hover = "1 rented machine is not the Factory's"
	if count > 1 {
		hover = fmt.Sprintf("%d rented machines are not the Factory's", count)
	}
	return "+ " + price(cost) + " not Factory", hover
}

// balanceLine is the providers' balances, one line.
func balanceLine(in Inputs) string {
	amount := func(b sources.Balance) float64 { return b.Amount }
	return balanceWord(in.BalanceRP, amount) + " · " + balanceWord(in.BalanceVast, amount)
}

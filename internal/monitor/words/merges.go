package words

import (
	"time"
)

// MergesView is the Merges tab: today's spend first (so new pull requests never push it down), the open pull requests of every listed
// project, the runner and the Factory on this PC. The runner's buttons are here.
type MergesView struct {
	Spend   SpendBar    `json:"spend"`
	Pulls   PullsView   `json:"pulls"`
	Runner  MergingView `json:"runner"`
	Factory FactoryView `json:"factory"`
}

// FactoryView is the lines of the Factory on this PC: the Monitor and the package, each with its version.
type FactoryView struct {
	Rows    []Row    `json:"rows"`
	Actions []Action `json:"actions"`
}

func mergesTab(in Inputs, levels map[string]string, ph runnerPhases, now time.Time) MergesView {
	var states []prState
	if someRead(in.Pulls) {
		states = pullRequestStates(in.Pulls.V, in.offBox)
	}
	return MergesView{Spend: spendBar(in.Spend), Pulls: pullsGroup(in.Pulls, states),
		Runner:  withControls(mergingGroup(in, false, levels, ph, now), in),
		Factory: FactoryView{Rows: factoryRows(in.Factory), Actions: factoryActions(in.Factory)}}
}

// withControls puts the runner buttons and their note on the runner group.
func withControls(group MergingView, in Inputs) MergingView {
	group.Actions, group.Note = runnerControls(in, in.running())
	return group
}

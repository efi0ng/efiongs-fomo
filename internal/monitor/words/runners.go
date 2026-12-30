package words

import (
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

// Colours of the header and levels of a warning.
const (
	Green, Amber, Grey, Red = "green", "amber", "grey", "red"
)

// Headline is the header's colour, what everything running costs an hour and what it says.
type Headline struct {
	Colour      string
	CostPerHour float64
	Label       string
}

// headline: red when a warning says money goes to waste; amber while anything costs money; green when nothing does; grey when
// nothing is known to cost money but some source could not tell (a quiet headline must not hide a source that failed).
func headline(in Inputs, red bool) Headline {
	cost, pending, failed := 0.0, false, false
	add := func(ok, pend bool, up bool, perHour float64) {
		switch {
		case ok && up:
			cost += perHour
		case pend:
			pending = true
		case !ok:
			failed = true
		}
	}
	add(in.Droplet.OK(), in.Droplet.Pending, in.Droplet.V.Up, in.Droplet.V.CostPerHour)
	// A product box that cannot be read, or is up with no price, leaves the figure short, and the label says so.
	unpriced, short := false, false
	for _, p := range in.Products {
		add(p.Droplet.OK(), p.Droplet.Pending, p.Droplet.V.Up, p.Droplet.V.CostPerHour)
		unpriced = unpriced || p.Droplet.OK() && p.Droplet.V.Up && p.Droplet.V.PriceUnknown
		short = short || !p.Droplet.OK() && !p.Droplet.Pending
	}
	notAll := ""
	if unpriced || short {
		notAll = " · can't tell all of it"
	}
	for _, m := range []Reading[sources.Machines]{in.RunPod, in.VastAI} {
		add(m.OK(), m.Pending, m.V.Up(), m.V.CostPerHour())
	}
	switch {
	case red:
		return Headline{Red, cost, "Costing money for nothing" + notAll}
	case cost > 0 || unpriced:
		return Headline{Amber, cost, "Running now" + notAll}
	case pending:
		return Headline{Grey, cost, "Checking…"}
	case failed:
		return Headline{Grey, cost, "Can't tell what is running"}
	}
	return Headline{Green, cost, "Nothing is costing money"}
}

// runner is the merge runner as the header and Now draw it: the Droplet.
type runner struct {
	Source, Label string
	OK, Pending   bool
	Why           string
	Up            bool
	UpSeconds     float64
	Place         string
	CostSoFar     *float64
}

// runnersOf is the runner there is: none where no listed project has a Droplet.
func runnersOf(in Inputs) []runner {
	b := in.Droplet
	if b.Absent {
		return nil
	}
	return []runner{{Source: "droplet", Label: b.Label, OK: b.OK(), Pending: b.Pending, Why: b.Why, Up: b.V.Up, UpSeconds: b.V.UpSeconds, Place: b.V.Place,
		CostSoFar: b.V.CostSoFar}}
}

// merging is whether the Droplet says a merge run is going on.
func (in Inputs) merging() bool { return in.DropletMerge.OK() && in.DropletMerge.V.Merging }

// mergeRun: whether a merge run is going on, or not known when the runner could not be asked.
type mergeRun int

const (
	mergeUnknown mergeRun = iota
	mergeIdle
	mergeBusy
)

func (in Inputs) mergeRun() mergeRun {
	switch {
	case in.merging():
		return mergeBusy
	case in.DropletMerge.OK():
		return mergeIdle
	}
	return mergeUnknown
}

// mergeStep is where the merge run stands in words; empty when none says.
func (in Inputs) mergeStep() string {
	if in.merging() {
		if m := in.DropletMerge.V; m.Waits && in.boxOffNamed(m.Box) {
			return boxOffWords(m.Box)
		}
		return in.DropletMerge.V.Step
	}
	return ""
}

// running is the ids of the commands now running (every one, not only the newest).
func (in Inputs) running() []string {
	var ids []string
	add := func(id string) {
		if id != "" && !contains(ids, id) {
			ids = append(ids, id)
		}
	}
	if in.Activity.OK() && in.Activity.V.Running {
		add(in.Activity.V.Action)
	}
	for _, id := range in.Activity.V.RunningActions {
		add(id)
	}
	return ids
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// The Droplet's readiness: DigitalOcean says it is up as soon as the machine exists, but it can neither be asked for its merge
// state nor stopped cleanly until Tailscale has it and its daemon answers; a Stop before then fails.
const (
	phaseStarting  = "starting"
	phaseSilent    = "silent"
	phaseStopping  = "stopping"
	phaseBooting   = "booting"
	startDropletID = "start:droplet"
	startSeconds   = 600 // a start takes about six minutes; a machine up this long without answering is not "starting"
	settleSeconds  = 120 // a stop that ended well is "still stopping" this long while the runner's own reading still says it is up
)

var readinessWords = map[string]string{phaseStarting: "starting… not ready yet", phaseSilent: "up but not answering"}

// refreshingProducts is what the window says while a Start, its central Droplet ready, is on the product boxes: it gives
// the ones that are up their logins and builds none.
const refreshingProducts = "Refreshing the product boxes…"

// onProducts is whether the running Start has said the central Droplet is ready. The Droplet then lands as usual, so it
// has no phase of the Start's and its Stop is the usual one, which never ends a merge run by force.
func (in Inputs) onProducts() bool { return in.Activity.OK() && in.Activity.V.StartOnProducts }

// dropletPhase is empty when the Droplet is down or ready (no Start of it runs and its merge state is answered, or the
// Start is on the product boxes); else starting while a Start of it runs or it is younger than a start takes, else silent.
func dropletPhase(in Inputs, running []string) string {
	if !in.Droplet.OK() || !in.Droplet.V.Up || in.onProducts() {
		return ""
	}
	if contains(running, startDropletID) {
		return phaseStarting
	}
	if in.DropletMerge.OK() && in.DropletMerge.V.Up {
		return ""
	}
	if in.Droplet.V.UpSeconds < startSeconds {
		return phaseStarting
	}
	return phaseSilent
}

var stopKinds = []string{"stop", "stop_after", "stop_now", "stop_start"}

func (in Inputs) runnerUp(source string) (reading, up bool) {
	return in.Droplet.OK(), in.Droplet.OK() && in.Droplet.V.Up
}

// transition is "stopping" while a stop of this runner runs, and after one ended well until the runner's own reading says it is
// gone (the command can end seconds before DigitalOcean's list catches up); "booting" while its Start runs and it is not up yet.
func transition(in Inputs, source string, running []string) string {
	reading, up := in.runnerUp(source)
	for _, id := range running {
		kind, on, _ := strings.Cut(id, ":")
		if contains(stopKinds, kind) && on == source {
			return phaseStopping
		}
	}
	last := in.Activity
	if last.OK() {
		kind, on, _ := strings.Cut(last.V.Action, ":")
		endedWell := contains(stopKinds, kind) && on == source && !last.V.Running && last.V.ExitCode != nil && *last.V.ExitCode == 0 &&
			last.V.Age < settleSeconds*time.Second
		if endedWell && up {
			return phaseStopping
		}
	}
	if contains(running, "start:"+source) && reading && !up && !in.onProducts() {
		return phaseBooting
	}
	return ""
}

// runnerPhases is the phase of the runner when it is not in its usual state, by source; first is the one the group heading names.
type runnerPhases struct {
	by    map[string]string
	first string
}

func phases(in Inputs, running []string) runnerPhases {
	found := runnerPhases{by: map[string]string{}}
	phase := transition(in, "droplet", running)
	if phase == "" {
		phase = dropletPhase(in, running)
	}
	if phase != "" {
		found.by["droplet"], found.first = phase, phase
	}
	return found
}

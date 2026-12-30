package words

import (
	"fmt"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

// The buttons as pure functions of the readings: which are offered now, the words of each confirmation, and why a press is
// refused. The page only draws them; the window decides again from the latest readings before it runs one, and runs none that
// is not offered. The commands they run are in package commands.
const (
	stopKind      = "stop"
	stopAfterKind = "stop_after"
	stopNowKind   = "stop_now"
	stopStartKind = "stop_start" // ends the Droplet's Start that still runs, then stops the Droplet
	removeKind    = "remove"
	startKind     = "start"
)

// Tones of a button: go, plain, accent (a quiet amber border), danger or quiet (a second choice beside a plain button).
const (
	toneGo     = "go"
	tonePlain  = "plain"
	toneAccent = "accent"
	toneDanger = "danger"
	toneQuiet  = "quiet"
)

// Title is the button's label without its closing "…": what the command's log calls it.
func (a Action) Title() string { return strings.TrimRight(a.Label, "…") }

// busyWords are what a button says from the press until its command ends, by the kind of its id.
func busyFor(id string) string {
	switch kindOfID(id) {
	case startKind:
		return "Starting…"
	case removeKind:
		return "Removing…"
	case dropKind, dropForceKind:
		return "Dropping…"
	case updateKind:
		return "Updating…"
	case signInKind:
		return "Signing in…"
	}
	return "Stopping…"
}

func button(id, label, tone string, ask *Ask) Action {
	return Action{ID: id, Label: label, Tone: tone, Busy: busyFor(id), Ask: ask}
}

func stopNowAsk(merging string) *Ask {
	run := "The merge run"
	if merging != "" {
		run += " for " + strings.Fields(merging)[0]
	}
	return &Ask{"Stop the Droplet now?", run + " is abandoned and what it has spent so far is lost. Its lease removes the GPU machine it holds.", "Stop now", "Keep running"}
}

var (
	stopStartAsk = &Ask{"Are you sure?", "The Droplet hasn't started to answer yet. Stopping now ends the start and removes the Droplet.",
		"Stop and remove", "Keep starting"}
	silentAsk = &Ask{"Stop the Droplet now?", "The Droplet isn't answering, so nobody can tell whether a merge run is going on there. " +
		"Stopping it now loses any such run and what it has spent.", "Stop now", "Keep running"}
)

// mergingOf is the pull request the runner's merge run is for ("#5"), empty when it merges but the number is not known; merging is
// false when it is not in a merge run.
func mergingOf(in Inputs) (which string, merging bool) {
	r := in.DropletMerge
	if !r.OK() || !r.V.Merging {
		return "", false
	}
	if r.V.PullRequest != nil && *r.V.PullRequest != 0 {
		return fmt.Sprintf("#%d", *r.V.PullRequest), true
	}
	return "", true
}

// runnerControls are the Start and Stop buttons and the note beside them. running: the ids of the commands now running (no Start
// while any command runs, and no button twice). A plain Stop waits for a merge run, so nothing is lost.
func runnerControls(in Inputs, running []string) (found []Action, note string) {
	const source = "droplet"
	phase := dropletPhase(in, running)
	reading, up := in.runnerUp(source)
	merging, busy := mergingOf(in)
	if up && in.onProducts() {
		note = refreshingProducts // beside the usual Stop choices, unless a Stop is running
	}
	switch {
	case !reading:
	case up && transition(in, source, running) == phaseStopping: // nothing else for this runner meanwhile
		note = "Stopping " + subjects[source] + "…"
		if contains(running, stopAfterKind+":"+source) && busy {
			found = append(found, button(stopNowKind+":"+source, "Stop now…", tonePlain, stopNowAsk(merging)))
		}
	case up && phase != "": // not answering yet: a Stop now would meet a half-built box
		note = "The Droplet is " + readinessWords[phase]
		if phase == phaseSilent { // no Start runs: the way out of a box that never answers
			found = append(found, button(stopNowKind+":droplet", "Stop now…", tonePlain, silentAsk))
		} else if contains(running, startDropletID) {
			found = append(found, button(stopStartKind+":droplet", "Stop…", tonePlain, stopStartAsk))
		}
	case up && !busy:
		found = append(found, button(stopKind+":"+source, "Stop", tonePlain, nil))
	case up:
		found = append(found, button(stopAfterKind+":"+source, "Stop after this run", tonePlain, nil),
			button(stopNowKind+":"+source, "Stop now…", toneQuiet, stopNowAsk(merging)))
	case transition(in, source, running) == phaseBooting:
		note = "Starting " + subjects[source] + "…"
	}
	if len(found) == 0 && note == "" && in.Droplet.OK() && !in.Droplet.Absent {
		price := ""
		if in.Droplet.V.CostPerHour != 0 {
			price = Hourly(in.Droplet.V.CostPerHour) + "/h"
		}
		start := button(startDropletID, "Start", toneGo, nil)
		start.Hint = price
		found = []Action{start}
	}
	// A box says it is idle only to the central Droplet, so the Droplet stays while a box's Stop runs.
	stopping := stoppingBoxes(in, running)
	kept := []Action{}
	for _, a := range found {
		if len(stopping) > 0 && contains(stopKinds, kindOfID(a.ID)) {
			verb := " is"
			if len(stopping) > 1 {
				verb = " are"
			}
			note = "No Stop while " + strings.Join(stopping, " and ") + verb + " stopping"
			continue
		}
		if !contains(running, a.ID) && !(kindOfID(a.ID) == startKind && len(running) > 0) {
			kept = append(kept, a)
		}
	}
	return kept, note
}

// removeActions is a button for each machine a warning names. The pool's pods (a session's too) are refused here: a pod's Drop is its
// own (pod.drop), offered by the pod's warning or row.
func removeActions(machines []sources.Machine) []Action {
	var found []Action
	var listed []sources.Machine
	for _, m := range machines {
		if m.Landing() {
			listed = append(listed, m)
		}
	}
	for _, m := range listed {
		provider := providerName(m.Provider)
		label := "Remove machine…"
		if len(listed) > 1 {
			label = "Remove " + provider + " " + m.Card + "…"
		}
		found = append(found, button(removeKind+":"+m.Provider+":"+m.ID, label, toneDanger,
			&Ask{"Remove the " + m.Card + " machine?", provider + " deletes it and its disk.", "Remove machine", "Keep it"}))
	}
	return found
}

// kindOfID is the kind of a button's id: what comes before its first colon.
func kindOfID(id string) string {
	kind, _, _ := strings.Cut(id, ":")
	return kind
}

// Offers is every button on offer now, by id: the ones the page shows and the only ones the window runs.
func (v View) Offers() map[string]Action {
	found := map[string]Action{}
	add := func(list ...Action) {
		for _, a := range list {
			found[a.ID] = a
		}
	}
	for _, w := range v.Warnings {
		add(w.Actions...)
	}
	for _, r := range v.Now.Pods.Rows {
		if r.Drop != nil {
			add(*r.Drop)
		}
	}
	add(v.Merges.Runner.Actions...)
	for _, r := range v.Merges.Runner.Rows {
		if r.Action != nil {
			add(*r.Action)
		}
	}
	add(v.Merges.Factory.Actions...)
	return found
}

// keepRunnable takes out every button this computer cannot run (runs says which can): where no command runs, nothing is shown and Offers is
// empty. A list stays a list, never null, which the page cannot draw.
func (v *View) keepRunnable(runs func(id string) bool) {
	keep := func(list []Action) []Action {
		kept := []Action{}
		for _, a := range list {
			if runs(a.ID) {
				kept = append(kept, a)
			}
		}
		return kept
	}
	for i := range v.Warnings {
		v.Warnings[i].Actions = keep(v.Warnings[i].Actions)
	}
	for i := range v.Now.Pods.Rows {
		if d := v.Now.Pods.Rows[i].Drop; d != nil && !runs(d.ID) {
			v.Now.Pods.Rows[i].Drop = nil
		}
	}
	v.Merges.Runner.Actions = keep(v.Merges.Runner.Actions)
	for i := range v.Merges.Runner.Rows {
		if a := v.Merges.Runner.Rows[i].Action; a != nil && !runs(a.ID) {
			v.Merges.Runner.Rows[i].Action = nil
		}
	}
}

// Refusal is why a button is not offered now, in plain words for the window: the page asked for something it was not shown, or
// the state changed under the click.
func Refusal(id string, results []sources.Result, setup Setup) string {
	in := InputsOf(results, setup)
	kind, rest, _ := strings.Cut(id, ":")
	if !contains([]string{stopKind, stopAfterKind, stopNowKind, removeKind, startKind, dropKind, dropForceKind}, kind) {
		return "That isn't available now"
	}
	subject, _, ok := subjectOf(rest)
	if !ok {
		subject = "the machine"
	}
	running := in.running()
	phase := dropletPhase(in, running)
	switch {
	case kind == startKind && len(running) > 0:
		return "Can't start " + subject + " while another command is running"
	case kind == dropKind || kind == dropForceKind:
		return "Can't drop the pod now: it is not available any more"
	case kind == removeKind:
		return "Can't remove " + subject + " now: it is not available any more"
	case kind == startKind:
		return "Can't start " + subject + " now: it is not available any more"
	case rest == "droplet" && phase != "":
		return "Can't stop the Droplet while it is " + map[bool]string{true: "starting", false: "not answering"}[phase == phaseStarting]
	}
	return "Can't stop " + subject + " now: it is not available any more"
}

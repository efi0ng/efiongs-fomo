package words

import (
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

// What a product box is doing, and the one button that goes with it. A box with no Droplet is off: nothing is stored, so
// the readings are all there is.

// ProductBoxPrefix begins what a product box's button is about, the box's name after it: "stop:box:NAME".
const ProductBoxPrefix = "box:"

type boxState int

const (
	stateUnread     boxState = iota // DigitalOcean cannot be read
	stateOff                        // no Droplet
	stateStarting                   // its Start runs
	stateStopping                   // its Stop runs, or just ended well and DigitalOcean still lists the Droplet
	statePoweredOff                 // a Droplet that is powered off in DigitalOcean, and still paid for
	stateUp
)

// boxStops are the kinds of a product box's button that stop it.
var boxStops = []string{stopKind, stopNowKind}

func stateOfBox(in Inputs, p productBox) boxState {
	running := in.running()
	d := p.Droplet
	switch {
	case contains(running, startKind+":"+p.source()):
		return stateStarting
	case stopRuns(running, p) || d.OK() && d.V.Up && justStopped(in, p):
		return stateStopping
	case !d.OK():
		return stateUnread
	case !d.V.Up:
		return stateOff
	case d.V.Off:
		return statePoweredOff
	}
	return stateUp
}

func stopRuns(running []string, p productBox) bool {
	for _, kind := range boxStops {
		if contains(running, kind+":"+p.source()) {
			return true
		}
	}
	return false
}

// justStopped is whether the newest ended command of this box is a stop that ended well so lately that DigitalOcean's
// list may not have caught up. Another box's command since then changes nothing.
func justStopped(in Inputs, p productBox) bool {
	if !in.Activity.OK() {
		return false
	}
	var last sources.Ended
	for _, e := range in.Activity.V.Ended {
		if _, on, _ := strings.Cut(e.Action, ":"); on == p.source() {
			last = e
		}
	}
	kind, _, _ := strings.Cut(last.Action, ":")
	return contains(boxStops, kind) && last.Well && last.Age < settleSeconds*time.Second
}

// boxOffNamed is whether the box file's product box of this name is off.
func (in Inputs) boxOffNamed(name string) bool {
	for _, p := range in.Products {
		if p.Name == name {
			return stateOfBox(in, p) == stateOff
		}
	}
	return false
}

// offBox is the name of the repository's product box when it is off, else "".
func (in Inputs) offBox(repository string) string {
	if name := in.BoxOf[strings.ToLower(repository)]; in.boxOffNamed(name) {
		return name
	}
	return ""
}

// stoppingBoxes are the names of the product boxes a Stop runs on.
func stoppingBoxes(in Inputs, running []string) []string {
	var names []string
	for _, p := range in.Products {
		if stopRuns(running, p) {
			names = append(names, p.Name)
		}
	}
	return names
}

// boxConflicts is whether a running command keeps every button of this box back: a Start or Stop of the central Droplet
// or of the box, or one that cannot be read and so may be either.
func boxConflicts(running []string, p productBox) bool {
	for _, id := range running {
		kind, on, _ := strings.Cut(id, ":")
		if id == sources.UnreadableID || (on == "droplet" || on == p.source()) && (kind == startKind || contains(stopKinds, kind)) {
			return true
		}
	}
	return false
}

// boxButton is the one button of a product box, nil for none. A box is built with the central Droplet's logins and says it
// is idle only to it, so a Start and a plain Stop need that Droplet ready; while it is down the box can still be stopped,
// by force.
func boxButton(in Inputs, p productBox, state boxState) *Action {
	running := in.running()
	central := in.Droplet
	// With the command logs unread, nothing says that no command runs.
	if !in.Activity.OK() || !central.OK() || central.Absent || boxConflicts(running, p) {
		return nil
	}
	ready := central.V.Up && phases(in, running).by["droplet"] == ""
	var a Action
	switch {
	case state == stateOff && ready && len(running) == 0:
		a = button(startKind+":"+p.source(), "Start", toneGo, nil)
	case state == stateUp && ready:
		a = button(stopKind+":"+p.source(), "Stop", tonePlain, nil)
	case state == stateUp && !central.V.Up:
		a = button(stopNowKind+":"+p.source(), "Stop…", tonePlain, &Ask{"Stop " + p.Name + " now?",
			"The central Droplet is down, so nobody can tell whether a job runs on " + p.Name + ". Such a job is lost.", "Stop now", "Keep running"})
	default:
		return nil
	}
	return &a
}

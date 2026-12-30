package words

import (
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

// The line under the warnings: where the last command stands in plain words; its output stays in its log, which a failed command
// offers to open.
const (
	leftBehindCode = 3 // exit code of stop_start: the Droplet is stopped but DigitalOcean still holds something of the box
	readyCode      = 4 // exit code of stop_start: the Droplet was ready by then, so nothing was stopped
)

// ActivityView is the last command: its words, whether it runs ("running"), ended well ("done") or did not ("failed"), a note
// and, when it failed, the log's name for the Open log link.
type ActivityView struct {
	Text  string `json:"text"`
	State string `json:"state"`
	Note  string `json:"note"`
	Log   string `json:"log"`
}

// progressWords is what a command says in the window, one plain line for each state: running, done, failed.
func progressWords(id, title string) (running, done, failed string) {
	kind, rest, _ := strings.Cut(id, ":")
	switch {
	case kind == dropKind || kind == dropForceKind:
		return "Dropping the pod…", "The pod is dropped", "Couldn't drop the pod"
	case kind == removeKind:
		return "Removing the machine…", "The machine is removed", "Couldn't remove the machine"
	}
	subject, upper, ok := subjectOf(rest)
	if !ok {
		return title + "…", title + ": done", title + ": failed"
	}
	switch kind {
	case startKind:
		return "Starting " + subject + "…", upper + " is up", "Couldn't start " + subject
	case stopAfterKind:
		return "Stopping " + subject + " after this run…", upper + " is stopped", "Couldn't stop " + subject
	}
	return "Stopping " + subject + "…", upper + " is stopped", "Couldn't stop " + subject
}

// failedSince is the product box's command that failed after the newest command started, the last to end, when the newest
// has not failed itself: another box's command, pressed while it still ran, must not hide how it ended. It is said until
// a command is started after it.
func failedSince(a sources.Activity) (found sources.Ended, ok bool) {
	if !a.Running && (a.ExitCode == nil || *a.ExitCode != 0) {
		return found, false
	}
	for _, e := range a.Ended {
		if _, on, _ := strings.Cut(e.Action, ":"); !strings.HasPrefix(on, ProductBoxPrefix) || e.Well || e.Age >= a.Since {
			continue
		}
		if !ok || e.Age < found.Age {
			found, ok = e, true
		}
	}
	return found, ok
}

func activityView(in Inputs) *ActivityView {
	a := in.Activity
	if !a.OK() || a.V.Title == "" {
		return nil
	}
	if e, ok := failedSince(a.V); ok {
		_, _, failed := progressWords(e.Action, "")
		return &ActivityView{Text: failed, State: "failed", Note: "details in the log", Log: e.Log}
	}
	running, done, failed := progressWords(a.V.Action, a.V.Title)
	if a.V.Action == startDropletID && a.V.OnProducts { // the central Droplet is up: what is left, and what can fail, is a product box
		running, failed = refreshingProducts, "Couldn't refresh a product box"
	}
	state, text := "running", running
	if !a.V.Running {
		state, text = "failed", failed
		if a.V.ExitCode != nil && *a.V.ExitCode == 0 {
			state, text = "done", done
		}
	}
	view := &ActivityView{Text: text, State: state}
	if state == "failed" {
		view.Note, view.Log = "details in the log", a.V.Log
	}
	if kindOfID(a.V.Action) == stopStartKind && a.V.ExitCode != nil && *a.V.ExitCode == leftBehindCode {
		view.Text, view.State, view.Note = "Something was left in DigitalOcean", "failed", "see the log"
		view.Log = a.V.Log
	}
	if kindOfID(a.V.Action) == stopStartKind && a.V.ExitCode != nil && *a.V.ExitCode == readyCode {
		view.Text, view.State, view.Note = "The Droplet is ready, so nothing was stopped", "failed", "press Stop again"
		view.Log = a.V.Log
	}
	return view
}

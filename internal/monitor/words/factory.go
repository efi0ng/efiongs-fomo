package words

import (
	"fmt"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/results"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

// Factory is the Factory on this computer: the Monitor and the package of each project's checkout, with the newest release of each when
// it is known (empty: not known, so nothing is said of it).
type Factory struct {
	Monitor  Release
	Packages []PackageRelease
	Failure  string // why the last update stopped, in words
	Back     string // the release Go back starts; empty when there is none
	Install  string // the release Install starts (one that was not tried again by itself); empty when none
}

// Release is a release the computer has and the newest one that is out.
type Release struct{ Tag, Newest string }

// PackageRelease is the package placed in one project's checkout.
type PackageRelease struct {
	Project string
	Release
}

// oneSpend is one total of every project's day (the newest day read): the sums of each kind, under the limits the projects share.
func oneSpend(r Reading[[]sources.SpendToday]) Reading[sources.SpendToday] {
	out := Reading[sources.SpendToday]{Label: r.Label, Pending: r.Pending, CantTell: r.CantTell, Absent: r.Absent, Why: r.Why}
	if !r.OK() {
		return out
	}
	// Only the newest UTC day counts: a project last read before midnight has spent nothing of today yet.
	newest := ""
	for _, s := range r.V {
		newest = max(newest, s.Day)
	}
	for _, s := range r.V {
		if s.Day != newest {
			continue
		}
		out.V.Day, out.V.Cap, out.V.ModelCap = s.Day, s.Cap, s.ModelCap
		out.V.Spent += s.Spent
		out.V.ScheduledUnread = out.V.ScheduledUnread || s.ScheduledUnread
		for _, k := range s.Kinds {
			i := 0
			for i < len(out.V.Kinds) && out.V.Kinds[i].Kind != k.Kind {
				i++
			}
			if i == len(out.V.Kinds) {
				out.V.Kinds = append(out.V.Kinds, results.Spend{Kind: k.Kind})
			}
			out.V.Kinds[i].Cost += k.Cost
			out.V.Kinds[i].Runs += k.Runs
		}
	}
	return out
}

// releaseWords is "v0.1.0 · newest", "v0.1.0 · newer: v0.2.0", or the tag alone while the newest is not known.
func releaseWords(r Release) string {
	switch {
	case r.Tag == "":
		return "can't tell"
	case r.Newest == "":
		return r.Tag
	case r.Newest == r.Tag:
		return r.Tag + " · newest"
	}
	return r.Tag + " · newer: " + r.Newest
}

// factoryRows are the Monitor's line and the package's: one line for the package when every project has the same one, else one for each
// project.
func factoryRows(f Factory) []Row {
	rows := []Row{releaseRow("Factory Monitor", f.Monitor)}
	same := true
	for _, p := range f.Packages {
		same = same && p.Release == f.Packages[0].Release
	}
	switch {
	case len(f.Packages) == 0:
		rows = append(rows, releaseRow("Factory package", Release{}))
	case same:
		rows = append(rows, releaseRow("Factory package", f.Packages[0].Release))
	default:
		for _, p := range f.Packages {
			rows = append(rows, releaseRow(fmt.Sprintf("Factory package · %s", p.Project), p.Release))
		}
	}
	if f.Failure != "" {
		rows = append(rows, Row{Dot: "down", Name: "Last update", Sub: f.Failure})
	}
	return rows
}

func releaseRow(name string, r Release) Row {
	dot := "up"
	switch {
	case r.Tag == "":
		dot = "unknown"
	case r.Newest != "" && r.Newest != r.Tag:
		dot = "busy"
	}
	return Row{Dot: dot, Name: name, Sub: releaseWords(r)}
}

// VersionWords is the foot's version: the Monitor's own, as it was built.
func VersionWords(tag string) string {
	if tag == "" {
		return "monitor version: can't tell"
	}
	return "monitor " + tag
}

// The update buttons' ids. They run the Monitor's own update command, not a project's tool.
const updateKind = "update"

const (
	UpdateBackID    = "update:back"
	UpdateInstallID = "update:install"
	UpdateAutoID    = "update:auto" // the unattended update: no button, but its log is named like one
)

// factoryActions are Go back and Install, when the Factory view has a release for them.
func factoryActions(f Factory) []Action {
	actions := []Action{}
	if f.Install != "" {
		actions = append(actions, button(UpdateInstallID, "Install "+f.Install, toneGo, nil))
	}
	if f.Back != "" {
		actions = append(actions, button(UpdateBackID, "Go back to "+f.Back, tonePlain, &Ask{Question: "Go back to " + f.Back + "?",
			Detail: "The Monitor restarts as that release. The release you leave is not installed again by itself.", Confirm: "Go back", Keep: "Stay"}))
	}
	return actions
}

// BusyWhy is why an update must wait, in words, or "" when nothing is running: a command, or a merge run on the Droplet. A reading that
// cannot tell counts as running, so an update never starts on a guess.
func BusyWhy(results []sources.Result, setup Setup) string {
	if setup.Refused {
		return ""
	}
	in := InputsOf(results, setup)
	switch {
	case !in.Activity.OK():
		return "it is not known whether a command is running"
	case len(in.running()) > 0:
		return "a command is running"
	case in.DropletMerge.Pending || in.DropletMerge.CantTell:
		return "it is not known whether a merge run is going"
	}
	if _, merging := mergingOf(in); merging {
		return "a merge run is going"
	}
	return ""
}

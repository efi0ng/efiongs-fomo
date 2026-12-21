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
}

// Release is a release the computer has and the newest one that is out.
type Release struct{ Tag, Newest string }

// PackageRelease is the package placed in one project's checkout.
type PackageRelease struct {
	Project string
	Release
}

// oneSpend is one total of every project's day: the sums of each kind, under the limits the projects share.
func oneSpend(r Reading[[]sources.SpendToday]) Reading[sources.SpendToday] {
	out := Reading[sources.SpendToday]{Label: r.Label, Pending: r.Pending, CantTell: r.CantTell, Absent: r.Absent, Why: r.Why}
	if !r.OK() {
		return out
	}
	for _, s := range r.V {
		out.V.Day, out.V.Cap, out.V.ModelCap = s.Day, s.Cap, s.ModelCap
		out.V.Spent += s.Spent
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

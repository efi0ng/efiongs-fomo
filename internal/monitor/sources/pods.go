package sources

import (
	"slices"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/project"
)

// PodNames tell whose a rented machine is by the beginning of its name: each listed project's Factory settings say how its review, session,
// landing and trial pods begin. A machine whose name begins no listed way is not the Factory's.
type PodNames []PodName

// PodName is one beginning, with the project and the kind of pod (see project.Pod) it names; a central Droplet's pool
// pods are no project's.
type PodName struct{ Project, Kind, Begin string }

// PodNamesOf is the beginnings of every listed project's pods, the longest first so that a pod is taken for the most exact beginning.
func PodNamesOf(names map[string]project.Facts) PodNames {
	var all PodNames
	for name, f := range names {
		for _, p := range f.Pods {
			if p.Begin != "" {
				all = append(all, PodName{name, p.Kind, p.Begin})
			}
		}
	}
	return all.longestFirst()
}

// With is the names and the central Droplet's pool's (project.Central), nil on a computer with none.
func (n PodNames) With(central *project.Box) PodNames {
	if central == nil {
		return n
	}
	all := slices.Clone(n)
	for _, p := range central.Pods {
		all = append(all, PodName{Kind: p.Kind, Begin: p.Begin})
	}
	return all.longestFirst()
}

func (n PodNames) longestFirst() PodNames {
	slices.SortFunc(n, func(a, b PodName) int {
		if len(a.Begin) != len(b.Begin) {
			return len(b.Begin) - len(a.Begin)
		}
		return strings.Compare(a.Project+a.Kind, b.Project+b.Kind)
	})
	return n
}

// Of is the pod name's project and kind; false for a machine that is not the Factory's.
func (n PodNames) Of(machine string) (PodName, bool) {
	for _, p := range n {
		if strings.HasPrefix(machine, p.Begin) {
			return p, true
		}
	}
	return PodName{}, false
}

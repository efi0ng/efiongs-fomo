package sources

import (
	"slices"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/project"
)

// PodNames tell whose a rented machine is by the beginning of its name: the box file says how its pool's review, session, landing and
// trial pods begin. A machine whose name begins no listed way is not the Factory's.
type PodNames []project.Pod

// PodNamesOf is the beginnings of the central Droplet's pool's pods (project.Central), the longest first so that a pod is taken for
// the most exact beginning; nil on a computer with no box file.
func PodNamesOf(central *project.Box) PodNames {
	if central == nil {
		return nil
	}
	var all PodNames
	for _, p := range central.Pods {
		if p.Begin != "" {
			all = append(all, p)
		}
	}
	slices.SortFunc(all, func(a, b project.Pod) int {
		if len(a.Begin) != len(b.Begin) {
			return len(b.Begin) - len(a.Begin)
		}
		return strings.Compare(a.Kind, b.Kind)
	})
	return all
}

// Of is the beginning the machine's name starts with, and so its kind; false for a machine that is not the Factory's.
func (n PodNames) Of(machine string) (project.Pod, bool) {
	for _, p := range n {
		if strings.HasPrefix(machine, p.Begin) {
			return p, true
		}
	}
	return project.Pod{}, false
}

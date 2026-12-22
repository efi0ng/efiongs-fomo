package words

import (
	"fmt"
	"strings"
)

// podWarnings are the pods nobody should be paying for or waiting on (owner: warn only past 45 minutes idle):
//   - red, "N pods should be gone": a session idle over 45 minutes with everything pushed, a review's or an audit's pod idle (not
//     leased) over 30. Money goes on being spent. Each pod has its Drop button, labelled by name when several are named.
//   - amber, "N sessions are blocked" / "are idle": a session idle over 45 minutes with unpushed work. It costs rent but removing
//     it would lose that work, so it is no red and no button. A pod whose state is not known, or whose unpushed work is not known,
//     warns of nothing.
func podWarnings(pods []pod) []Warning {
	var gone, blockedList, idleList []string
	var drops []Action
	var names []string
	for _, p := range pods {
		if p.gone() {
			if a := p.drop(); a != nil {
				drops, names = append(drops, *a), append(names, p.Name)
			}
		}
		switch {
		case p.Session != nil:
			s := p.Session
			switch {
			case s.Phase == notRemoved:
				gone = append(gone, fmt.Sprintf("%s: idle %s, everything pushed.", p.Name, ageWords(float64(s.IdleS))))
			case s.IdleS > sessionGoneS && s.Unpushed != nil && *s.Unpushed:
				line := fmt.Sprintf("%s: idle %s, unpushed.", p.Name, ageWords(float64(s.IdleS)))
				if s.Phase == blocked {
					blockedList = append(blockedList, line)
				} else {
					idleList = append(idleList, line)
				}
			}
		case p.gone():
			gone = append(gone, fmt.Sprintf("%s: idle %s.", p.Name, ageWords(float64(p.Detail.IdleS))))
		}
	}
	var found []Warning
	if len(gone) > 0 {
		named := []Action{}
		for i, a := range drops {
			if len(drops) > 1 {
				a.Label = "Drop " + names[i] + "…"
			}
			named = append(named, a)
		}
		found = append(found, Warning{Level: Red, Title: countWords(len(gone), "pod should be gone.", "pods should be gone."), Detail: strings.Join(gone, " "), Actions: named})
	}
	for _, l := range []struct {
		lines []string
		word  string
	}{{blockedList, "blocked"}, {idleList, "idle"}} {
		if len(l.lines) > 0 {
			found = append(found, Warning{Level: Amber, Title: countWords(len(l.lines), "session is "+l.word+".", "sessions are "+l.word+"."), Detail: strings.Join(l.lines, " ")})
		}
	}
	return found
}

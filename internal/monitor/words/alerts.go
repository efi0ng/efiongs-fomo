package words

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

const (
	amberAfter  = 24 * time.Hour
	redAfter    = 48 * time.Hour
	reasonChars = 120 // a failed provider's reason, as long as the pool line says it
)

// Warning is something wrong, with its fix in words. Source is the runner it is about, whose line takes its colour.
type Warning struct {
	Level     string   `json:"level"` // red: money is going to waste; amber: look at it
	Title     string   `json:"title"`
	Detail    string   `json:"detail"`
	Link      string   `json:"link,omitempty"` // a page it opens in the browser, and the words on its button
	LinkWords string   `json:"linkWords,omitempty"`
	Actions   []Action `json:"actions"` // the buttons that fix it: Remove machine, for the machines it names
	Source    string   `json:"-"`
}

// verdict is what the rules make of one machine; level is empty when nothing is wrong.
type verdict struct {
	Machine sources.Machine
	Level   string
	Detail  string
}

func stopped(m sources.Machine) string {
	price := "its price is not known"
	if m.DiskPerHour != nil {
		price = Hourly(*m.DiskPerHour) + " an hour"
	}
	return "stopped, its disk is still billed (" + price + ")"
}

// judge is the rules for one landing machine: whether a merge run is going on (run).
func judge(m sources.Machine, run mergeRun) verdict {
	if m.Status == sources.Stopped {
		return verdict{m, Red, stopped(m)}
	}
	switch run {
	case mergeUnknown:
		return verdict{m, "", "can't tell if a merge run is going on"}
	case mergeBusy:
		return verdict{m, "", "merge run"}
	}
	return verdict{m, Red, "no merge run is going on"}
}

func machinesWord(n int) string {
	if n == 1 {
		return "1 GPU machine"
	}
	return fmt.Sprintf("%d GPU machines", n)
}

// machineWarnings is one red warning for the landing machines doing nothing; a machine whose removal runs has no Remove button.
func machineWarnings(verdicts []verdict, running []string) []Warning {
	var unused []verdict
	for _, v := range verdicts {
		if v.Level == Red {
			unused = append(unused, v)
		}
	}
	if len(unused) == 0 {
		return nil
	}
	parts := make([]string, len(unused))
	machines := make([]sources.Machine, len(unused))
	for i, v := range unused {
		parts[i], machines[i] = v.Machine.Card+": "+v.Detail+".", v.Machine
	}
	actions := []Action{}
	for _, a := range removeActions(machines) {
		if !contains(running, a.ID) {
			actions = append(actions, a)
		}
	}
	return []Warning{{Level: Red, Title: machinesWord(len(unused)) + " doing nothing.", Detail: strings.Join(parts, " "), Actions: actions}}
}

// dropletWarning is amber at 24 hours idle and red at 48, counted only over the time both History inputs and the Droplet's
// creation cover; "at least" when that is only a lower bound. With several projects it is the least of their idle times: a
// merge of any of them is use.
func dropletWarning(in Inputs) []Warning {
	if in.mergeRun() != mergeIdle || !in.DropletMerge.OK() || !in.DropletMerge.V.Up || !in.Droplet.OK() || !in.Droplet.V.Up ||
		in.Droplet.V.CreatedAt.IsZero() || !in.Merged.OK() || len(in.Merged.V) == 0 {
		return nil
	}
	var observed []sources.ObservedMerge
	if in.DropletMerge.V.LastMerge != nil {
		observed = append(observed, *in.DropletMerge.V.LastMerge)
	}
	var idle time.Duration
	lowerBound := false
	for i, m := range in.Merged.V {
		if m.Activity == nil {
			return nil
		}
		each, bound, ok := m.Activity.IdleFor(in.Droplet.V.CreatedAt, observed)
		if !ok {
			return nil
		}
		if i == 0 || each < idle {
			idle, lowerBound = each, bound
		}
	}
	if idle < amberAfter {
		return nil
	}
	level, words := Amber, ""
	if idle >= redAfter {
		level = Red
	}
	if lowerBound {
		words = "at least "
	}
	return []Warning{{Level: level, Title: "The Droplet has been idle for " + words + DurationWords(idle.Seconds()) + ".",
		Detail: "It costs money while it is up; stop it when no merge is coming.", Source: "droplet"}}
}

// overCap: today's pod-run spend has reached the daily mark, when one is set (DAILY_CAP_USD, a setting; owner, 2026-11-30). Nothing stops: runs go on.
func overCap(r Reading[sources.SpendToday]) bool {
	return r.OK() && r.V.Cap > 0 && r.V.Spent >= r.V.Cap-1e-9
}

func spendWarning(r Reading[sources.SpendToday]) []Warning {
	if !overCap(r) {
		return nil
	}
	about := ""
	if r.V.ScheduledUnread { // the total lacks scheduled runs, as the bar's figure says
		about = "~"
	}
	return []Warning{{Level: Amber, Title: fmt.Sprintf("Pod runs have cost %s$%.2f of $%.2f today.", about, r.V.Spent, r.V.Cap),
		Detail: "The day's total is over; runs go on."}}
}

// poolWarnings: one amber for each provider the pool could not list. The pool goes on with the others, so nothing is lost but the
// sight of it; with the pool itself unreadable there is nothing to say of its providers.
func poolWarnings(r Reading[sources.Pool]) []Warning {
	if !r.OK() {
		return nil
	}
	var found []Warning
	for _, f := range r.V.Failed {
		found = append(found, Warning{Level: Amber, Title: providerName(f.Provider) + " isn't answering the pod pool.", Detail: oneLine(f.Error, reasonChars)})
	}
	return found
}

// oneLine is s on one line, cut to limit characters (the last one "…" when it was cut): characters, not bytes.
func oneLine(s string, limit int) string {
	line := []rune(strings.Join(strings.Fields(s), " "))
	if len(line) <= limit {
		return string(line)
	}
	return string(line[:limit-1]) + "…"
}

// machinesOf is every machine the providers list: the landing machines, which the rules judge and which a warning may
// offer to remove, and the pool's pods (a review's, an audit's, a session's), which the pool service and each pod's own guard remove, so
// no rule judges them and no button offers to remove them.
func machinesOf(in Inputs) (machines, pool []sources.Machine) {
	for _, r := range []Reading[sources.Machines]{in.RunPod, in.VastAI} {
		for _, m := range r.V.Machines {
			if m.Landing() {
				machines = append(machines, m)
			} else {
				pool = append(pool, m)
			}
		}
	}
	return machines, pool
}

// assess is every pod and the warnings, red first, from the latest readings.
func assess(in Inputs) ([]pod, []Warning) {
	machines, _ := machinesOf(in)
	run := in.mergeRun()
	verdicts := make([]verdict, len(machines))
	for i, m := range machines {
		verdicts[i] = judge(m, run)
	}
	pods := podsOf(in, verdicts)
	found := machineWarnings(verdicts, in.running())
	for _, more := range [][]Warning{podWarnings(pods), dropletWarning(in), spendWarning(in.Spend), poolWarnings(in.Pool), boxMemoryWarning(in), productWarnings(in)} {
		found = append(found, more...)
	}
	sort.SliceStable(found, func(i, j int) bool { return found[i].Level == Red && found[j].Level != Red })
	return pods, found
}

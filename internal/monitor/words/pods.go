package words

import (
	"fmt"
	"sort"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

// The Pods group: every pod the providers list is one row and one cost, whatever its kind; the pool's lease and idle detail
// and the pod's own report are what the row says of it. The price, the age and the count come from the provider's
// row only.
const (
	auditPlan   = "map-audit" // the plan an audit's lease carries (the Factory daemon's audit)
	reviewIdleS = 30 * 60     // a review's or an audit's pod idle this long, not leased, should be gone
)

// Kinds, in the order the table lists them.
const (
	kindSession = iota
	kindReview
	kindLanding
)

// pod is one pod of the table with everything that is known of it.
type pod struct {
	Name     string // as the row says it
	Key      string // the provider's name for it: what a Drop names
	Kind     int
	Machine  *sources.Machine // nil when no provider list has it
	Detail   *sources.PoolPod // nil when the pool does not list it or could not be asked
	Session  *session         // sessions only
	Verdict  *verdict         // landing machines, which the old rules judge, only
	PoolWhy  string           // why the pool's detail is missing, in words
	Refused  string           // why its plain drop, the newest command, ended refused (dev-pod's "refused"), else ""
	Dropping bool             // its drop command runs now
}

// gone is whether nobody should be paying for it: a session idle past the limit with everything pushed, a review's or an audit's pod
// idle (not leased) past its own.
func (p pod) gone() bool {
	switch {
	case p.Session != nil:
		return p.Session.Phase == notRemoved
	case p.Verdict == nil && p.Detail != nil && p.Detail.Lease == nil && p.Detail.IdleS > reviewIdleS:
		return true
	}
	return false
}

func (p pod) leased() bool { return p.Detail != nil && p.Detail.Lease != nil }

// audit is a review pod holding the map audit's lease.
func (p pod) audit() bool { return p.leased() && p.Detail.Lease.Plan == auditPlan }

func (p pod) kindWord() string {
	switch {
	case p.Kind == kindSession:
		return "Session"
	case p.audit():
		return "Audit"
	case p.Kind == kindReview:
		return "Review"
	}
	return "Landing"
}

// poolPodName is a session's or review's plan, "Map audit" for an audit, else the machine's name.
func poolPodName(name string, detail *sources.PoolPod) string {
	switch {
	case detail == nil || detail.Lease == nil || detail.Lease.Plan == "":
		return name
	case detail.Lease.Plan == auditPlan:
		return "Map audit"
	}
	return detail.Lease.Plan
}

// podsOf is one pod for each machine the providers list and each pod only the pool lists, in the table's order. verdicts are the old
// rules' words on the landing machines.
func podsOf(in Inputs, verdicts []verdict) []pod {
	var answer *sources.Pool
	why := unreadWords(in.Pool.Pending, in.Pool.Why)
	if in.Pool.OK() {
		answer = &in.Pool.V
	}
	_, pool := machinesOf(in)
	var pods []pod
	for _, r := range sources.JoinPool(pool, answer, in.Names) {
		p := pod{Name: poolPodName(r.Name, r.Detail), Key: r.Name, Refused: refusalFor(in, r.Name), Dropping: dropping(in, r.Name), Kind: kindReview, Machine: r.Machine, Detail: r.Detail, PoolWhy: why}
		if strings.HasSuffix(r.Kind, "session") {
			s := sessionOf(reportOf(in.Reports, r.Name))
			if r.Machine == nil && wasDropped(in, r.Name) {
				s.Phase = dropped
			}
			p.Kind, p.Session = kindSession, &s
		}
		pods = append(pods, p)
	}
	landing := landingName(in, verdicts)
	for i := range verdicts {
		v := &verdicts[i]
		p := pod{Name: v.Machine.Name, Kind: kindLanding, Machine: &v.Machine, Verdict: v}
		if landing != "" {
			p.Name = landing
		}
		pods = append(pods, p)
	}
	sort.SliceStable(pods, func(i, j int) bool { return pods[i].Kind < pods[j].Kind })
	return pods
}

// landingName is the pull request the runner says it is testing, when there is one landing pod; else "".
func landingName(in Inputs, verdicts []verdict) string {
	if number, _, _ := mergingPR(in); len(verdicts) == 1 && number != 0 {
		return fmt.Sprintf("PR #%d", number)
	}
	return ""
}

// PodRow is one line of the table: what the pod is, its look, and its three figures.
type PodRow struct {
	Dot        string   `json:"dot"`  // busy, wait, bad, warn, unknown, or "" (grey)
	Tone       string   `json:"tone"` // colours the second line: wait (blue) or red; "" is grey
	Name       string   `json:"name"`
	Sub        string   `json:"sub"`
	Up         string   `json:"up"`
	Rent       string   `json:"rent"`
	Model      string   `json:"model"`
	ModelHover string   `json:"modelHover,omitempty"`
	Key        string   `json:"key"`    // what the page keeps to know which row is open
	Detail     []string `json:"detail"` // the open row's lines: its machine and price, the unpushed work of a session
	Drop       *Action  `json:"drop"`   // the pod's Drop, when one is offered
}

// PodsView is the Pods group: the rows and a note when there is none. Count is nil while a provider is unread.
type PodsView struct {
	Count *int     `json:"count"`
	Rows  []PodRow `json:"rows"`
	Empty string   `json:"empty"`
}

const noFigure = "–"

func (p pod) upWords() string {
	switch {
	case p.Machine != nil && p.Machine.AgeS != nil:
		return ageWords(*p.Machine.AgeS)
	case p.Machine == nil && p.Detail != nil:
		return ageWords(float64(p.Detail.AgeS))
	}
	return noFigure
}

// rentWords is the provider's price an hour times how long it has been up: only the provider's row has either.
func (p pod) rentWords() string {
	if p.Machine == nil || p.Machine.AgeS == nil {
		return noFigure
	}
	return fmt.Sprintf("$%.2f", p.Machine.CostsPerHour()**p.Machine.AgeS/3600)
}

func (p pod) row() PodRow {
	row := PodRow{Name: p.Name, Key: p.key(), Up: p.upWords(), Rent: p.rentWords(), Model: noFigure, Detail: p.detailLines(), Drop: p.drop()}
	switch {
	case p.Session != nil:
		row.Dot, row.Tone = p.Session.look()
		row.Sub = p.kindWord() + " · " + p.Session.sub()
		row.Model, row.ModelHover = p.Session.model()
	case p.Verdict != nil:
		row.Dot, row.Tone = map[string]string{Red: "bad", Amber: "warn", "": "busy"}[p.Verdict.Level], map[string]string{Red: "red"}[p.Verdict.Level]
		row.Sub = p.kindWord() + " · " + p.Verdict.Detail
	default:
		row.Dot, row.Tone, row.Sub = p.reviewLook()
	}
	return row
}

// reviewLook is a review's or an audit's dot, tone and words: leased is at work, idle past the limit is red, and with no detail
// from the pool nothing is said of its lease or idle time.
func (p pod) reviewLook() (dot, tone, sub string) {
	word := p.kindWord()
	switch {
	case p.Detail == nil:
		return "unknown", "", "Review pool · " + p.PoolWhy
	case p.leased():
		return "busy", "", word
	case p.Detail.IdleS > reviewIdleS:
		return "bad", "red", word + " · idle " + ageWords(float64(p.Detail.IdleS))
	}
	return "", "", word + " · idle " + ageWords(float64(p.Detail.IdleS))
}

// podsGroup is the Pods group: a row for each pod, a row saying so for a provider that cannot be read, and the balances.
func podsGroup(in Inputs, pods []pod) PodsView {
	rows := []PodRow{}
	for _, p := range pods {
		rows = append(rows, p.row())
	}
	for _, r := range []Reading[sources.Machines]{in.RunPod, in.VastAI} {
		if !r.OK() {
			rows = append(rows, PodRow{Dot: "unknown", Name: r.Label, Sub: unread(r), Up: noFigure, Rent: noFigure, Model: noFigure})
		}
	}
	view := PodsView{Rows: rows}
	if in.RunPod.OK() && in.VastAI.OK() {
		count := len(pods)
		view.Count = &count
	}
	if len(rows) == 0 {
		view.Empty = "No pods"
	}
	return view
}

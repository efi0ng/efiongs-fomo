package words

import (
	"fmt"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

// A session's state is decided here from its pod's last report, in this order, the first that fits: its report is not
// news, it is idle past 45 minutes with everything pushed (the guard should have removed it), it waits for the pull request's
// tests, it is blocked, it works, it is idle.
const (
	reportStaleS = 3 * 60  // a report older than this, or none, is "can't tell"
	sessionGoneS = 45 * 60 // idle this long with everything pushed: should be gone (the guard's own rule is 30 minutes)
)

type phase int

const (
	cantTell      phase = iota // no report in the last 3 minutes, or one that is not understood
	haltedForPlan              // the harness stopped for want of the subscription: its login was refused, or the plan's limit is reached
	notRemoved
	waitingForTests
	blocked
	working
	idle
	dropped // its drop ended well and no provider lists it: the pool's list and the report are the last of it
)

// stoppedWords are a stopped session's words by the pod's reason. Only the vault's own warning asks for a sign-in: a pod's token also
// lapses when the monitor was closed.
var stoppedWords = map[string]string{"login": "no token", "limit": "plan limit"}

// session is what a pod's report makes of its session.
type session struct {
	Phase    phase
	IdleS    int64 // as of now: the report's idle time plus how long ago it was sent; 0 while the guard sees work
	Unpushed *bool
	Detail   []string         // the pod's own words on what is unpushed
	GoesInS  *int64           // as of now
	Spend    sources.PodSpend // the model cost by the report's plan or money marks
	Stopped  string           // "login" or "limit" when the pod says why the session stopped, else ""
	Harness  string
}

// reportOf is the pod's report; nil when the reports could not be read, or the pod sent none.
func reportOf(r Reading[sources.Reports], job string) *sources.PodReport {
	if !r.OK() {
		return nil
	}
	return r.V.Of(job)
}

func sessionOf(r *sources.PodReport) session {
	if r == nil || r.Body == nil || r.ReceivedS < 0 || r.ReceivedS > reportStaleS {
		return session{Phase: cantTell}
	}
	b := r.Body
	s := session{Unpushed: b.Unpushed, Detail: b.Detail, Spend: b.Spend(), Stopped: b.Stopped, Harness: b.Harness}
	if !b.Working {
		s.IdleS = b.IdleS + r.ReceivedS
	}
	if b.GoesInS != nil {
		left := max(*b.GoesInS-r.ReceivedS, 0)
		s.GoesInS = &left
	}
	pushed, unpushed := b.Unpushed != nil && !*b.Unpushed, b.Unpushed != nil && *b.Unpushed
	switch {
	case b.Stopped != "":
		s.Phase = haltedForPlan
	case !b.Working && s.IdleS > sessionGoneS && pushed:
		s.Phase = notRemoved
	case !b.Working && b.Tests:
		s.Phase = waitingForTests
	case b.Turn == "asking" || (b.Turn == "over" && !b.Working && unpushed):
		s.Phase = blocked
	case b.Working || b.Turn == "running":
		s.Phase = working
	default:
		s.Phase = idle
	}
	return s
}

// tail is what a blocked or idle session adds: the work not pushed, or when the guard removes it.
func (s session) tail() string {
	switch {
	case s.Unpushed != nil && *s.Unpushed:
		return " · unpushed"
	case s.Unpushed != nil && s.GoesInS != nil:
		return " · goes in " + ageWords(float64(*s.GoesInS))
	}
	return ""
}

// unpushedWords are the open row's line on the work not pushed: the pod's own words, as it sent them.
func (s session) unpushedWords() string {
	switch {
	case s.Unpushed == nil:
		return "Can't tell if there's unpushed work"
	case !*s.Unpushed:
		return "Everything is pushed"
	case len(s.Detail) == 0:
		return "Unpushed work"
	}
	return "Unpushed: " + strings.Join(s.Detail, "; ")
}

// sub is the row's words after "Session · ".
func (s session) sub() string {
	switch s.Phase {
	case haltedForPlan:
		return stoppedWords[s.Stopped]
	case notRemoved:
		return "idle " + ageWords(float64(s.IdleS)) + " · not removed"
	case waitingForTests:
		return "waiting for tests"
	case blocked:
		return "blocked" + s.tail()
	case working:
		return "working"
	case idle:
		return "idle" + s.tail()
	case dropped:
		return "dropped"
	}
	return "can't tell"
}

// look is the dot and the tone of the row's second line.
func (s session) look() (dot, tone string) {
	switch s.Phase {
	case notRemoved, haltedForPlan:
		return "bad", "red"
	case blocked:
		return "wait", "wait"
	case working:
		return "busy", ""
	case cantTell:
		return "unknown", ""
	}
	return "", ""
}

// model is the session's model cost, marked "~" because it is an estimate; the plan's use is the estimate marked S ("~$X S"), after any money:
// "~$X + ~$Y S". "can't tell" when the report gives none or a model has no price and nothing else is known: never $0.
func (s session) model() (figure, hover string) {
	sp := s.Spend
	switch {
	case s.Phase == cantTell: // no report in time: the price is not the reason
		return "can't tell", "No report from the pod in the last 3 minutes"
	case sp.Plan && !sp.Money:
		if sp.PlanUnpriced && sp.PlanUSD == 0 {
			return "can't tell", "No price for the model"
		}
		if sp.PlanUnpriced {
			return fmt.Sprintf("~$%.2f S", sp.PlanUSD), "Partly known: a model has no price"
		}
		return fmt.Sprintf("~$%.2f S", sp.PlanUSD), planUse
	case sp.Partial:
		return "can't tell", "No price for the model"
	case sp.Plan && sp.PlanUnpriced && sp.PlanUSD == 0:
		return fmt.Sprintf("~$%.2f + ? S", sp.USD), moneyAndPlanUse
	case sp.Plan && sp.PlanUnpriced:
		return fmt.Sprintf("~$%.2f + ~$%.2f S", sp.USD, sp.PlanUSD), moneyAndPlanUse
	case sp.Plan:
		return fmt.Sprintf("~$%.2f + ~$%.2f S", sp.USD, sp.PlanUSD), moneyAndPlanUse
	}
	return fmt.Sprintf("~$%.2f", sp.USD), moneyUse
}

// ageWords is a time as the pods table says it: "8m", "1h 12m".
func ageWords(seconds float64) string {
	minutes := int(max(seconds, 0) / 60)
	if minutes >= 60 {
		return fmt.Sprintf("%dh %02dm", minutes/60, minutes%60)
	}
	return fmt.Sprintf("%dm", minutes)
}

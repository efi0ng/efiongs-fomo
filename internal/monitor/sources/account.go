package sources

import (
	"strings"
	"time"
)

// The fomo-factory account's model use: the Factory's `model-use` reporter sends it to the broker as pods' reports (the launcher of
// `dev-pod target session` runs it), and the Monitor reads it from `cistore.reports` (accountreports.go), keeping the sessions in its state folder.
const quickFixFolder = "dev"

// AccountSession is one top-level harness session of the account with its subagents. Read is false for one the reader could not read:
// its figures are not known, never 0.
type AccountSession struct {
	Harness, ID, Folder string
	First, Last         time.Time // zero when the reader could not tell
	Read                bool
	Providers           map[string]ModelSpend
	Days                map[string]map[string]ModelSpend
}

// Name is what History calls the session: the plan its working folder is the worktree of, or "quick fix" for one started in the
// account's clone. The folder is a Windows path, read with backslashes whatever machine this is.
func (s AccountSession) Name() string {
	parts := strings.FieldsFunc(s.Folder, func(r rune) bool { return r == '\\' || r == '/' })
	for i, p := range parts {
		if strings.EqualFold(p, "worktrees") && i+1 < len(parts) {
			return parts[i+1]
		}
	}
	switch {
	case len(parts) == 0:
		return "fomo-factory"
	case strings.EqualFold(parts[len(parts)-1], quickFixFolder):
		return "quick fix"
	}
	return parts[len(parts)-1]
}

// CanBillMoney is whether the session used, or may have used, money: an entry not marked plan use, or a session that could not be read.
func (s AccountSession) CanBillMoney() bool {
	if !s.Read {
		return true
	}
	for _, p := range s.Providers {
		if p.Plan == nil || !*p.Plan {
			return true
		}
	}
	return false
}

// Account is every session the Monitor keeps of the account, as of the last reading. Known is whether anything about the account is
// known: a report came or the state file was read; an account never heard of is nothing, not partial. Partial is what the reading itself
// says is missing: the newest report says so, its working state is stale and the use can bill money, or the state file cannot be read.
type Account struct {
	Sessions []AccountSession
	Known    bool
	Partial  bool
}

// CanBillMoney is whether the use known so far may have billed money (what a stale report's route is for a pod).
func (a Account) CanBillMoney() bool {
	for _, s := range a.Sessions {
		if s.CanBillMoney() {
			return true
		}
	}
	return false
}

// CanBillOn is whether the session may have billed money on day (YYYY-MM-DD): it has an entry of that day not marked plan use, or it could
// not be read.
func (s AccountSession) CanBillOn(day string) bool {
	if !s.Read {
		return true
	}
	for _, p := range s.Days[day] {
		if p.Plan == nil || !*p.Plan {
			return true
		}
	}
	return false
}

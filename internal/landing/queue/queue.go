package queue

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
)

// UpdateError is the description of the status that says GitHub refused to update a branch.
const UpdateError = "GitHub could not update the branch"

// MergeWait is how long GitHub has to auto-merge a pull request that is approved and passed.
const MergeWait = 5 * time.Minute

// WaitsForFinalSubmit is the reason a pull request that still carries a draft submit's marker does not land.
const WaitsForFinalSubmit = "Waits for the final submit"

// What the queue does next with one pull request, or with the queue as a whole.
const (
	ActionWait   = "wait"   // something is running or too recent to judge
	ActionSkip   = "skip"   // nothing to do for this pull request
	ActionTest   = "test"   // start a test
	ActionUpdate = "update" // bring the branch up to date with the target
	ActionMerge  = "merge"  // merge a recorded audit's pull request: only that kind ever gets it
)

var planRef = regexp.MustCompile(`^wip/([a-z0-9][a-z0-9-]*)$`)

// PlanSlug is the plan of a pull request's head branch wip/<plan>, and false for any other shape.
func PlanSlug(ref string) (string, bool) {
	m := planRef.FindStringSubmatch(ref)
	if m == nil {
		return "", false
	}
	return m[1], true
}

// OwnedStatuses are the landing bot's statuses of the landing context, in the order given (GitHub lists them newest
// first): never borrow another author's green or try count.
func OwnedStatuses(rows []githubapp.Status, bot string) []githubapp.Status {
	var own []githubapp.Status
	for _, row := range rows {
		if row.Context == landing.StatusContext && row.Creator == bot {
			own = append(own, row)
		}
	}
	return own
}

// SuccessBase is the base commit a success status names, and false for any status that is not a success of that text.
func SuccessBase(s githubapp.Status) (string, bool) {
	if s.State != "success" {
		return "", false
	}
	return landing.PassedBase(s.Description)
}

// MergeConflict is the description of a status that says the branch conflicts with the target.
const MergeConflict = "Merge conflict"

// UpdateStatus is the status of a refused branch update. GitHub also answers 422 for stale heads and other validation
// errors, so a conflict is only believed when the pull request was seen to conflict.
func UpdateStatus(code int, conflicted bool) (state, description string) {
	if (code == 409 || code == 422) && conflicted {
		return "failure", MergeConflict
	}
	return "error", UpdateError
}

// Eligible says whether the queue may take the pull request, and when it is one the queue knows but holds back, why.
// A pull request into another branch is none of its business (false, no reason).
func Eligible(pr githubapp.Pull, repo, target, draftMarker string) (bool, string) {
	if pr.Base.Ref != target {
		return false, ""
	}
	if pr.Draft {
		return false, "the PR is a draft"
	}
	if WaitsForSubmit(pr, draftMarker) {
		return false, WaitsForFinalSubmit
	}
	if _, ok := PlanSlug(pr.Head.Ref); !ok {
		return false, fmt.Sprintf("its branch `%s` is not `wip/<plan>`, the only shape the landing takes", pr.Head.Ref)
	}
	if pr.Head.Repo.FullName != repo {
		return false, "the branch is not in this repository"
	}
	return true, ""
}

// WaitsForSubmit says the body still carries a draft submit's marker: map coupling has not run for it, so it does not
// land even when marked ready and approved. An empty marker is never carried.
func WaitsForSubmit(pr githubapp.Pull, draftMarker string) bool {
	return draftMarker != "" && strings.Contains(pr.Body, draftMarker)
}

// Candidate is a pull request with what the queue knows of it: the landing bot's statuses of its head (newest first),
// the owner's approval time (zero for none), whether it is behind the target and when the owner last put the
// accept-flaky label on (zero for never).
//
// An Audit is a pull request the daemon's own map caretaker recorded, whose limits the loop checked: Broken is the limit it
// breaks ("" for none), ChangesRequested says the owner asked for changes, and its approval counts for nothing.
type Candidate struct {
	PR               githubapp.Pull
	Statuses         []githubapp.Status
	Approval         time.Time
	Behind           bool
	LabelAt          time.Time
	Audit            bool
	Base             string // the target's current commit, read for an audit
	Broken           string
	ChangesRequested bool
}

// Tries is how many tests this head has had started: the landing bot's pending statuses.
func (c Candidate) Tries() int {
	n := 0
	for _, s := range c.Statuses {
		if s.State == "pending" {
			n++
		}
	}
	return n
}

func (c Candidate) approved() bool { return !c.Approval.IsZero() }

// signal is the owner's newest word on the head: an approval, or the accept-flaky label.
func (c Candidate) signal() time.Time {
	if c.LabelAt.After(c.Approval) {
		return c.LabelAt
	}
	return c.Approval
}

// IsUpdateError says the status is the one a refused branch update leaves.
func IsUpdateError(s githubapp.Status) bool {
	return s.State == "error" && s.Description == UpdateError
}

// Retry says a newest status of failure or error is to be tried again: the owner has spoken since (approved again, or
// set the label), or it was an error of the test machinery, which gets one more try, but not when the one before it
// was an error of another job too. A failure of the branch waits for a new owner signal.
func Retry(c Candidate) bool {
	newest := c.Statuses[0]
	if newest.State != "failure" && newest.State != "error" {
		return false
	}
	if c.signal().After(newest.CreatedAt) {
		return true
	}
	if newest.State != "error" {
		return false
	}
	previous := ""
	for _, s := range c.Statuses[1:] {
		if s.State != "pending" && !IsUpdateError(s) && (newest.TargetURL == "" || s.TargetURL != newest.TargetURL) {
			previous = s.State
			break
		}
	}
	return c.Tries() < 2 && previous != "error"
}

// retryUpdate decides a branch whose last status says GitHub refused to update it: a second refusal since the owner's
// last word stops, with the reason said once.
func retryUpdate(c Candidate) (string, string) {
	if !c.Behind {
		return ActionSkip, ""
	}
	signal := c.signal()
	if len(c.Statuses) >= 2 && IsUpdateError(c.Statuses[0]) && IsUpdateError(c.Statuses[1]) &&
		!c.Statuses[0].CreatedAt.Before(signal) && !c.Statuses[1].CreatedAt.Before(signal) {
		return ActionSkip, UpdateError + " after two attempts; re-approve or set `accept-flaky-tests` to retry"
	}
	return ActionUpdate, ""
}

// ActionFor is what to do with one candidate, and the reason it waits when it is held back, to be said once.
func ActionFor(c Candidate, now time.Time) (action, message string) {
	if c.Audit {
		return auditFor(c)
	}
	history := c.Statuses
	state := ""
	if len(history) > 0 {
		state = history[0].State
	}
	if state == "pending" {
		return ActionWait, ""
	}
	if c.approved() && !c.PR.AutoMergeOn() {
		return ActionSkip, "auto-merge is off"
	}
	if len(history) > 0 && IsUpdateError(history[0]) {
		return retryUpdate(c)
	}
	if state == "failure" || state == "error" {
		if Retry(c) {
			return ActionTest, ""
		}
		return ActionSkip, ""
	}
	if !c.approved() {
		if len(history) > 0 {
			return ActionSkip, ""
		}
		return ActionTest, ""
	}
	if c.Behind {
		return ActionUpdate, ""
	}
	if len(history) == 0 {
		return ActionTest, ""
	}
	if _, ok := SuccessBase(history[0]); !ok {
		return ActionTest, ""
	}
	return mergeWait(c.Approval, history[0].CreatedAt, now)
}

// mergeWait waits for GitHub to auto-merge a pull request approved and passed, and past MergeWait says why it has not.
func mergeWait(approval, passed, now time.Time) (string, string) {
	since := approval
	if passed.After(since) {
		since = passed
	}
	if now.Sub(since) < MergeWait {
		return ActionWait, ""
	}
	return ActionSkip, "GitHub has not auto-merged five minutes after approval and passing checks; check the PR's merge requirements"
}

// Ordered is the candidates in the order the queue takes them: the approved by approval time then number (the oldest
// approval first), then the audits by number (a tested audit is not left behind unapproved work's speculative tests, and
// holds nothing up: it waits only for the approved), then the unapproved by creation time then number.
func Ordered(candidates []Candidate) []Candidate {
	var approved, unapproved, audits []Candidate
	for _, c := range candidates {
		switch {
		case c.Audit:
			audits = append(audits, c)
		case c.approved():
			approved = append(approved, c)
		default:
			unapproved = append(unapproved, c)
		}
	}
	sort.SliceStable(audits, func(i, j int) bool { return audits[i].PR.Number < audits[j].PR.Number })
	sort.SliceStable(approved, func(i, j int) bool {
		a, b := approved[i], approved[j]
		return a.Approval.Before(b.Approval) || (a.Approval.Equal(b.Approval) && a.PR.Number < b.PR.Number)
	})
	sort.SliceStable(unapproved, func(i, j int) bool {
		a, b := unapproved[i], unapproved[j]
		return a.PR.CreatedAt.Before(b.PR.CreatedAt) || (a.PR.CreatedAt.Equal(b.PR.CreatedAt) && a.PR.Number < b.PR.Number)
	})
	return append(append(approved, audits...), unapproved...)
}

// Choice is what the queue does next: an action, the candidate it is for (nil for a wait with nothing chosen), and the
// waiting reasons met on the way, by pull request number; Order is those numbers in the order the reasons were met.
type Choice struct {
	Action    string
	Candidate *Candidate
	Waiting   map[int]string
	Order     []int
}

// Choose is the next action: the first candidate, in order, whose action is not a skip; a wait with no candidate when
// every one is skipped.
func Choose(candidates []Candidate, now time.Time) Choice {
	choice := Choice{Action: ActionWait, Waiting: map[int]string{}}
	for _, c := range Ordered(candidates) {
		action, message := ActionFor(c, now)
		if message != "" {
			choice.Waiting[c.PR.Number] = message
			choice.Order = append(choice.Order, c.PR.Number)
		}
		if action != ActionSkip && choice.Candidate == nil {
			c := c
			choice.Action, choice.Candidate = action, &c
		}
	}
	return choice
}

package words

import (
	"fmt"
	"sort"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/landing/queue"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

const (
	stTesting   = "testing"
	stFailed    = "failed"
	stBroke     = "broke"
	stTurn      = "turn"
	stDraft     = "draft"
	stReapprove = "reapprove"
	stReview    = "review"
	stHeld      = "held"
	stConflict  = "conflict"
)

var stateOrder = []string{stTesting, stConflict, stFailed, stBroke, stReapprove, stReview, stTurn, stDraft, stHeld}

// stateWords are a state's chip and the chip's tone.
var stateWords = map[string][2]string{
	stTesting: {"Testing", "amber"}, stFailed: {"Tests failed", "red"}, stBroke: {"Test run broke", "red"},
	stTurn: {"Waits its turn", "muted"}, stDraft: {"Draft", "muted"}, stReapprove: {"Re-approve", "amber"},
	stReview: {"Needs your review", "blue"}, stHeld: {"Can't merge", "red"},
	stConflict: {"Conflicts with the target", "amber"},
}

var stateDots = map[string]string{stTesting: "busy", stFailed: "bad", stBroke: "bad", stHeld: "bad", stConflict: "bad"}

type prState struct {
	Number    int
	Plan, URL string
	State     string
	Detail    string
	Target    string // the branch the project lands on
	order     int    // the place of its project in the list
}

// planOf is the plan of the pull request's branch wip/<plan>, else the branch's own name.
func planOf(pr githubapp.Pull) string {
	if slug, ok := queue.PlanSlug(pr.Head.Ref); ok {
		return slug
	}
	return pr.Head.Ref
}

func stateOf(q sources.PullRequests, pr sources.OpenPull, state, detail string) prState {
	return prState{Number: pr.Number, Plan: planOf(pr.Pull), URL: pr.HTMLURL, State: state, Detail: detail, Target: q.Target}
}

// staleApproval: the owner approved, but not the commit the pull request is at now (a push since), and GitHub did not keep it.
func staleApproval(pr sources.OpenPull, owner string) bool {
	latest := queue.LatestReview(pr.Pull, owner)
	return latest != nil && latest.State == "APPROVED"
}

// boxOffWords is what a test that waits for a product box that is off says.
func boxOffWords(box string) string { return "waiting: " + box + " is off" }

// retryLeft is whether the queue will still try a test run that broke. A refused branch update is no test run.
func retryLeft(q sources.PullRequests, pr sources.OpenPull) bool {
	return !queue.IsUpdateError(landingStatus(pr)) &&
		queue.Retry(queue.Candidate{PR: pr.Pull, Statuses: pr.Statuses, Approval: pr.Approval, LabelAt: pr.LabelAt})
}

// queueTakes is whether the queue would test or merge the pull request at all, by its own rules, so that only its box can
// be what it waits for. A test already pending runs its course.
func queueTakes(q sources.PullRequests, pr sources.OpenPull) bool {
	repo := q.Repository
	if strings.EqualFold(repo, pr.Head.Repo.FullName) { // the settings may write the name in another case than GitHub
		repo = pr.Head.Repo.FullName
	}
	eligible, _ := queue.Eligible(pr.Pull, repo, q.Target, q.DraftMarker)
	byHand := !pr.Approval.IsZero() && !pr.AutoMergeOn() && landingStatus(pr).State != "pending"
	return eligible && !byHand
}

// stateFor is a pull request's state. off is the name of its product's box when that is off, else "".
func stateFor(q sources.PullRequests, pr sources.OpenPull, held bool, off string) prState {
	approved := !pr.Approval.IsZero()
	switch {
	case pr.Draft:
		detail := "still a draft"
		if approved {
			detail = "approved, but still a draft"
		}
		return stateOf(q, pr, stDraft, detail)
	case pr.Mergeable != nil && !*pr.Mergeable:
		detail := "the branch must merge " + q.Target
		if approved {
			detail = "approved · " + detail
		}
		return stateOf(q, pr, stConflict, detail)
	case queue.WaitsForSubmit(pr.Pull, q.DraftMarker):
		return stateOf(q, pr, stDraft, strings.ToLower(queue.WaitsForFinalSubmit))
	case held:
		return stateOf(q, pr, stHeld, "its branch is not named wip/<plan>, so it cannot be merged")
	}
	status := landingStatus(pr)
	if off != "" && !queueTakes(q, pr) {
		off = ""
	}
	if off != "" && (status.State == "" || status.State == "pending" || status.State == "error" && retryLeft(q, pr)) {
		return stateOf(q, pr, stTurn, boxOffWords(off))
	}
	switch status.State {
	case "pending":
		return stateOf(q, pr, stTesting, status.Description)
	case "failure":
		return stateOf(q, pr, stFailed, status.Description)
	case "error":
		return stateOf(q, pr, stBroke, status.Description)
	case "success":
		if approved && off != "" { // it may still need an update of its branch, which only a test on the box follows
			return stateOf(q, pr, stTurn, "approved · merges by itself, or waits: "+off+" is off")
		}
		if approved {
			return stateOf(q, pr, stTurn, "approved · waiting for GitHub to merge")
		}
		if staleApproval(pr, q.Owner) {
			return stateOf(q, pr, stReapprove, "pushed since your approval")
		}
		return stateOf(q, pr, stReview, "waiting for your approval")
	default:
		return stateOf(q, pr, stTurn, "waiting for tests")
	}
}

// landingStatus is the landing's newest status of the head: the statuses are newest first.
func landingStatus(pr sources.OpenPull) githubapp.Status {
	if len(pr.Statuses) == 0 {
		return githubapp.Status{}
	}
	return pr.Statuses[0]
}

// unlandable is whether the approved pull request cannot be taken whatever the queue says: its head branch is not wip/<plan> (the
// landing job names its run and its branch after the plan).
func unlandable(pr sources.OpenPull, landing bool) bool {
	_, ok := queue.PlanSlug(pr.Head.Ref)
	return landing && !pr.Approval.IsZero() && !ok
}

func pullRequestStates(all []sources.PullRequests, offBox func(repository string) string) []prState {
	var out []prState
	for i, q := range all {
		off := ""
		if q.Landing {
			off = offBox(q.Repository)
		}
		for _, pr := range q.Pulls {
			if pr.Base.Ref == q.Target {
				s := stateFor(q, pr, unlandable(pr, q.Landing), off)
				s.order = i
				out = append(out, s)
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := stateRank(out[i].State), stateRank(out[j].State)
		return a < b || a == b && (out[i].order < out[j].order || out[i].order == out[j].order && out[i].Number < out[j].Number)
	})
	return out
}

func stateRank(state string) int {
	for i, s := range stateOrder {
		if s == state {
			return i
		}
	}
	return len(stateOrder)
}

// PullRow is one open pull request's line: its state's chip and the chip's tone.
type PullRow struct {
	Dot  string `json:"dot"`
	Name string `json:"name"`
	URL  string `json:"url"`
	Sub  string `json:"sub"`
	Chip string `json:"chip"`
	Tone string `json:"tone"`
}

func pullRow(s prState) PullRow {
	dot := stateDots[s.State]
	if dot == "" {
		dot = "down"
	}
	words := stateWords[s.State]
	if s.State == stConflict {
		words[0] = "Conflicts with " + s.Target
	}
	return PullRow{Dot: dot, Name: fmt.Sprintf("#%d %s", s.Number, s.Plan), URL: s.URL, Sub: s.Detail, Chip: words[0], Tone: words[1]}
}

// PullsView is the open pull requests of the Merges tab: the count (nil while unknown) and a line each.
type PullsView struct {
	Count *int      `json:"count"`
	Rows  []PullRow `json:"rows"`
	Note  string    `json:"note"`
}

// pullsGroup shows every repository that could be read: one that cannot says so in the note and leaves the others shown, with no count.
func pullsGroup(r Reading[[]sources.PullRequests], states []prState) PullsView {
	if !someRead(r) {
		return PullsView{Rows: []PullRow{}, Note: unread(r)}
	}
	count := len(states)
	view := PullsView{Rows: make([]PullRow, 0, count)}
	for _, s := range states {
		view.Rows = append(view.Rows, pullRow(s))
	}
	switch {
	case !r.OK():
		view.Note = unread(r)
	case count == 0:
		view.Note = "No open pull requests"
	}
	if r.OK() {
		view.Count = &count
	}
	return view
}

// someRead is whether a reading of several repositories has any read: all of them, or some while another cannot be read.
func someRead(r Reading[[]sources.PullRequests]) bool { return r.OK() || (r.CantTell && len(r.V) > 0) }

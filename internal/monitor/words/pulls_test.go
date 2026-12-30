package words

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

const owner = "owner"

// pull is an open pull request as the queue reads it. approved: "current" (the owner approved its head), "old" (an earlier commit) or
// "" (no approval); approvals are in the order of the numbers.
func pull(number int, ref, approved string, draft bool) sources.OpenPull {
	sha := fmt.Sprintf("sha%d", number)
	var pr githubapp.Pull
	pr.Number, pr.Draft, pr.Head.SHA, pr.Head.Ref, pr.Base.Ref = number, draft, sha, fmt.Sprintf(ref, number), "main"
	pr.HTMLURL = fmt.Sprintf("https://github.com/example-org/sample-app/pull/%d", number)
	open := sources.OpenPull{Pull: pr}
	commit := map[string]string{"current": sha, "old": "older"}[approved]
	if commit != "" {
		at := time.Date(2026, 11, 25, 9, number, 0, 0, time.UTC)
		open.Pull.Reviews = []githubapp.Review{{ID: int64(number), State: "APPROVED", CommitID: commit, SubmittedAt: at}}
		open.Pull.Reviews[0].User.Login = owner
		if approved == "current" {
			open.Approval = at
		}
	}
	return open
}

func plain(number int) sources.OpenPull { return pull(number, "wip/plan-%d-demo", "current", false) }

func withStatus(pr sources.OpenPull, state, description string) sources.OpenPull {
	pr.Statuses = []githubapp.Status{{State: state, Description: description}}
	return pr
}

const draftMarker = "<!-- draft submit -->"

func queueOf(prs ...sources.OpenPull) sources.PullRequests {
	return sources.PullRequests{Project: sample, Owner: owner, Target: "main", DraftMarker: draftMarker, Landing: true, Pulls: prs}
}

func TestEveryStateOfAQueueIsNamedInTheOrderTheListShowsThem(t *testing.T) {
	held := plain(5)
	held.Body = "Closes ISSUE-5\n\n" + draftMarker + "\n"
	otherBase := plain(2)
	otherBase.Base.Ref = "release"
	// GitHub kept the approval across a push: the queue's own reading counts it from when it was given.
	carried := withStatus(pull(11, "wip/plan-%d-demo", "old", false), "success", "")
	carried.Approval = time.Date(2026, 11, 25, 9, 11, 0, 0, time.UTC)
	prs := queueOf(plain(9), withStatus(plain(8), "success", ""), held, otherBase,
		withStatus(pull(6, "wip/plan-%d-demo", "", false), "pending", "running"),
		withStatus(plain(7), "failure", "suite red"), withStatus(plain(4), "error", "no pod"),
		withStatus(pull(3, "wip/plan-%d-demo", "", false), "success", ""),
		withStatus(pull(1, "wip/plan-%d-demo", "old", false), "success", ""), pull(10, "feature/x", "current", false), carried)
	type row struct {
		number       int
		chip, detail string
	}
	want := []row{
		{6, "Testing", "running"}, {7, "Tests failed", "suite red"}, {4, "Test run broke", "no pod"},
		{1, "Re-approve", "pushed since your approval"}, {3, "Needs your review", "waiting for your approval"},
		{8, "Waits its turn", "approved · waiting for GitHub to merge"}, {9, "Waits its turn", "waiting for tests"},
		{11, "Waits its turn", "approved · waiting for GitHub to merge"},
		{5, "Draft", "waits for the final submit"}, {10, "Can't merge", "its branch is not named wip/<plan>, so it cannot be merged"},
	}
	var have []row
	for _, s := range pullRequestStates([]sources.PullRequests{prs}, (Inputs{}).offBox) {
		have = append(have, row{s.Number, pullRow(s).Chip, s.Detail})
	}
	if !reflect.DeepEqual(have, want) {
		t.Errorf("got %v\nwant %v", have, want)
	}
}

func TestADraftIsADraftApprovedOrNotAndAConflictWithMasterIsAWarningApprovedOrNot(t *testing.T) {
	conflicting := func(pr sources.OpenPull) sources.OpenPull { no := false; pr.Mergeable = &no; return pr }
	got := pullRequestStates([]sources.PullRequests{queueOf(
		pull(1, "wip/plan-%d-demo", "", true), pull(2, "wip/plan-%d-demo", "current", true), pull(3, "wip/plan-%d-demo", "old", true),
		conflicting(plain(4)), conflicting(pull(5, "wip/plan-%d-demo", "", false)), conflicting(withStatus(plain(6), "failure", "conflict")), conflicting(pull(7, "wip/plan-%d-demo", "", true)), plain(8))}, (Inputs{}).offBox)
	have := map[int][2]string{}
	order := []int{}
	for _, s := range got {
		have[s.Number] = [2]string{s.State, s.Detail}
		order = append(order, s.Number)
	}
	want := map[int][2]string{
		1: {"draft", "still a draft"}, 2: {"draft", "approved, but still a draft"}, 3: {"draft", "still a draft"},
		4: {"conflict", "approved · the branch must merge main"}, 5: {"conflict", "the branch must merge main"}, 6: {"conflict", "approved · the branch must merge main"},
		7: {"draft", "still a draft"}, 8: {"turn", "waiting for tests"},
	}
	if !reflect.DeepEqual(have, want) || !reflect.DeepEqual(order, []int{4, 5, 6, 8, 1, 2, 3, 7}) {
		t.Errorf("got %v in order %v\nwant %v", have, order, want)
	}
	if row := pullRow(prState{Number: 4, Plan: "p", State: stConflict, Target: "main"}); row.Chip != "Conflicts with main" || row.Tone != "amber" || row.Dot != "bad" {
		t.Errorf("%+v", row)
	}
	if row := pullRow(prState{Number: 1, Plan: "p", State: stDraft}); row.Chip != "Draft" || row.Tone != "muted" {
		t.Errorf("%+v", row)
	}
}

func TestTheMergesTabListsThePullRequestsWithALinkACountAndTheSpendBarAndSaysWhyWhenItCannot(t *testing.T) {
	merging := mergingOn(2, "")
	spend := ok("spend", "s", sources.SpendToday{Cap: 10, Spent: 1.2})
	view := decide(dropletUp, merging, ok("pulls", "p", queueOf(withStatus(plain(2), "pending", "running"), withStatus(pull(3, "wip/plan-%d-demo", "", false), "success", ""))), spend).Merges
	rows := view.Pulls.Rows
	if view.Pulls.Count == nil || *view.Pulls.Count != 2 || rows[0] != (PullRow{"busy", "#2 plan-2-demo", "https://github.com/example-org/sample-app/pull/2", "running", "Testing", "amber"}) ||
		rows[1].Chip != "Needs your review" || rows[1].Tone != "blue" || view.Spend.Figure != "$1.20 of $10.00" || view.Spend.Near {
		t.Errorf("%+v", view)
	}
	over := ok("spend", "s", sources.SpendToday{Cap: 10, Spent: 12, Kinds: nil})
	if row := decide(dropletUp, ok("pulls", "p", queueOf(withStatus(plain(2), "pending", "running"))), over).Merges.Pulls.Rows[0]; row.Chip != "Testing" || row.Tone != "amber" {
		t.Errorf("a day over the cap holds the next one back: %+v", row)
	}
	for _, c := range []struct {
		name  string
		pulls sources.Result
		note  string
	}{{"cannot", failed("pulls", "p", "GitHubError: no key"), "can't tell · GitHubError: no key"}, {"not asked", pending("pulls", "p"), "checking…"},
		{"none open", ok("pulls", "p", queueOf()), "No open pull requests"}} {
		if got := decide(c.pulls).Merges.Pulls; got.Note != c.note || len(got.Rows) != 0 || (c.name == "none open") != (got.Count != nil && *got.Count == 0) {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
	if got := decide(failed("pulls", "p", "x"), failed("spend", "s", "OSError: down")); got.Merges.Spend.Figure != "can't tell · OSError: down" || got.Header.Colour != "green" {
		t.Errorf("the headline is not touched by the open list or the spend: %+v %s", got.Merges.Spend, got.Header.Colour)
	}
}

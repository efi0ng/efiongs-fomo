package queue

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
)

const (
	bot   = "acme-landing[bot]"
	owner = "the-owner"
)

var (
	base = strings.Repeat("b", 40)
	head = strings.Repeat("a", 40)
	t0   = time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
)

func at(minutes int) time.Time { return t0.Add(time.Duration(minutes) * time.Minute) }

func status(state, description string, minutes int) githubapp.Status {
	return githubapp.Status{State: state, Context: landing.StatusContext, Description: description, CreatedAt: at(minutes), Creator: bot}
}

func pullAt(number int, sha string) githubapp.Pull {
	p := githubapp.Pull{Number: number, CreatedAt: at(number)}
	p.Head.SHA, p.Head.Ref, p.Head.Repo.FullName, p.Base.Ref = sha, "wip/plan-"+string(rune('a'+number)), "acme/widgets", "main"
	p.AutoMerge = &struct{}{}
	return p
}

func review(login, state, commit string, minutes int, id int64) githubapp.Review {
	r := githubapp.Review{ID: id, State: state, CommitID: commit, SubmittedAt: at(minutes)}
	r.User.Login = login
	return r
}

// Claim 1: only the landing bot's statuses count as a result or a try, so a forged green is no green.
func TestOnlyTheLandingBotsStatusesCountAsAResultOrATry(t *testing.T) {
	forged := status("success", landing.PassedText(base), 5)
	forged.Creator = "someone-else"
	otherContext := status("success", landing.PassedText(base), 6)
	otherContext.Context = "ci/other"
	rows := []githubapp.Status{otherContext, forged, status("pending", "Testing on bbbbbbbb (try 1)", 1)}
	owned := OwnedStatuses(rows, bot)
	if len(owned) != 1 || owned[0].State != "pending" {
		t.Fatalf("owned statuses %+v", owned)
	}
	c := Candidate{PR: pullAt(1, head), Statuses: OwnedStatuses(rows[:2], bot), Approval: at(2)}
	if action, _ := ActionFor(c, at(30)); action != ActionTest || c.Tries() != 0 {
		t.Fatalf("a forged green was taken as a result: %s, tries %d", action, c.Tries())
	}
}

// Claim 2: an approval counts only for the current head, or where GitHub kept it.
func TestAnApprovalCountsOnlyForTheCurrentHeadOrWhereGitHubKeptIt(t *testing.T) {
	old := strings.Repeat("0", 40)
	dismissedByHand := githubapp.Event{Event: "review_dismissed"}
	dismissedByHand.DismissedReview.ReviewID, dismissedByHand.DismissedReview.State = 1, "APPROVED"
	dismissedRequest := githubapp.Event{Event: "review_dismissed"}
	dismissedRequest.DismissedReview.ReviewID, dismissedRequest.DismissedReview.State = 2, "CHANGES_REQUESTED"
	cases := []struct {
		name      string
		reviews   []githubapp.Review
		events    []githubapp.Event
		preserved bool
		want      time.Time
		asked     bool
	}{
		{"approved this head", []githubapp.Review{review(owner, "APPROVED", head, 3, 1)}, nil, false, at(3), false},
		{"approved an older head", []githubapp.Review{review(owner, "APPROVED", old, 3, 1)}, nil, false, time.Time{}, true},
		{"approved an older head and GitHub kept it", []githubapp.Review{review(owner, "APPROVED", old, 3, 1)}, nil, true, at(3), true},
		{"someone else approved", []githubapp.Review{review("not-owner", "APPROVED", head, 3, 1)}, nil, true, time.Time{}, false},
		{"approved, then asked for changes", []githubapp.Review{review(owner, "APPROVED", head, 3, 1), review(owner, "CHANGES_REQUESTED", head, 4, 2)}, nil, true, time.Time{}, false},
		{"approved, then the approval was dismissed by hand", []githubapp.Review{review(owner, "DISMISSED", head, 3, 1)}, []githubapp.Event{dismissedByHand}, true, time.Time{}, false},
		{"approved, a later change request was dismissed", []githubapp.Review{review(owner, "APPROVED", head, 3, 1), review(owner, "DISMISSED", head, 4, 2)}, []githubapp.Event{dismissedRequest}, false, at(3), false},
	}
	for _, tc := range cases {
		pr := pullAt(1, head)
		pr.NodeID, pr.Reviews, pr.Events = "node-1", tc.reviews, tc.events
		asked := false
		got, err := ApprovalAt(context.Background(), pr, owner, func(context.Context, string) (bool, error) { asked = true; return tc.preserved, nil })
		if err != nil || !got.Equal(tc.want) || asked != tc.asked {
			t.Errorf("%s: approved at %v (want %v), GitHub asked %v (want %v), error %v", tc.name, got, tc.want, asked, tc.asked, err)
		}
	}
	pr := pullAt(1, head)
	pr.NodeID, pr.Reviews = "node-1", []githubapp.Review{review(owner, "APPROVED", old, 3, 1)}
	if _, err := ApprovalAt(context.Background(), pr, owner, func(context.Context, string) (bool, error) { return false, errors.New("down") }); err == nil {
		t.Error("a failed read of GitHub's review decision was taken as an answer")
	}
}

// Claim 3: a machinery error is retried once; a branch failure waits for a new owner signal.
func TestAMachineryErrorIsRetriedOnceAndABranchFailureWaitsForTheOwner(t *testing.T) {
	pend := func(m int) githubapp.Status { return status("pending", "Testing on bbbbbbbb (try 1)", m) }
	withURL := func(s githubapp.Status, url string) githubapp.Status { s.TargetURL = url; return s }
	cases := []struct {
		name     string
		statuses []githubapp.Status
		approval time.Time
		label    time.Time
		want     bool
	}{
		{"first machinery error", []githubapp.Status{status("error", "no pod", 3), pend(1)}, at(0), time.Time{}, true},
		{"second machinery error", []githubapp.Status{status("error", "no pod", 6), pend(4), status("error", "no pod", 3), pend(1)}, at(0), time.Time{}, false},
		{"the same job's error twice is one", []githubapp.Status{withURL(status("error", "no pod", 4), "u1"), withURL(status("error", "x", 3), "u1"), pend(1)}, at(0), time.Time{}, true},
		{"branch failure", []githubapp.Status{status("failure", "Tests failed", 3), pend(1)}, at(0), time.Time{}, false},
		{"branch failure, approved again after it", []githubapp.Status{status("failure", "Tests failed", 3), pend(1)}, at(4), time.Time{}, true},
		{"branch failure, label set after it", []githubapp.Status{status("failure", "Tests failed", 3), pend(1)}, at(0), at(5), true},
		{"second machinery error, approved again after it", []githubapp.Status{status("error", "no pod", 6), pend(4), status("error", "no pod", 3), pend(1)}, at(7), time.Time{}, true},
		{"a success is not retried", []githubapp.Status{status("success", landing.PassedText(base), 3)}, at(4), time.Time{}, false},
	}
	for _, tc := range cases {
		c := Candidate{PR: pullAt(1, head), Statuses: tc.statuses, Approval: tc.approval, LabelAt: tc.label}
		if got := Retry(c); got != tc.want {
			t.Errorf("%s: retry %v, want %v", tc.name, got, tc.want)
		}
	}
}

// Claim 4: every outcome of "what comes next" is reached, in the queue's order.
func TestEveryOutcomeOfWhatComesNextIsReachedInTheQueuesOrder(t *testing.T) {
	passedStatus := status("success", landing.PassedText(base), 10)
	updateError := func(m int) githubapp.Status { return status("error", UpdateError, m) }
	noAutoMerge := pullAt(1, head)
	noAutoMerge.AutoMerge = nil
	cases := []struct {
		name    string
		c       Candidate
		now     time.Time
		action  string
		message string
	}{
		{"a test is pending", Candidate{PR: pullAt(1, head), Statuses: []githubapp.Status{status("pending", "Testing", 9)}, Approval: at(1)}, at(20), ActionWait, ""},
		{"approved with auto-merge off", Candidate{PR: noAutoMerge, Approval: at(1)}, at(20), ActionSkip, "auto-merge is off"},
		{"never tested, not approved", Candidate{PR: pullAt(1, head)}, at(20), ActionTest, ""},
		{"tested and not approved", Candidate{PR: pullAt(1, head), Statuses: []githubapp.Status{passedStatus}}, at(20), ActionSkip, ""},
		{"approved and never tested", Candidate{PR: pullAt(1, head), Approval: at(1)}, at(20), ActionTest, ""},
		{"approved, passed on an older text", Candidate{PR: pullAt(1, head), Statuses: []githubapp.Status{status("success", "ok", 10)}, Approval: at(1)}, at(20), ActionTest, ""},
		{"approved and behind", Candidate{PR: pullAt(1, head), Statuses: []githubapp.Status{passedStatus}, Approval: at(1), Behind: true}, at(20), ActionUpdate, ""},
		{"approved, passed, merging", Candidate{PR: pullAt(1, head), Statuses: []githubapp.Status{passedStatus}, Approval: at(1)}, at(12), ActionWait, ""},
		{"approved, passed, not merged in five minutes", Candidate{PR: pullAt(1, head), Statuses: []githubapp.Status{passedStatus}, Approval: at(1)}, at(16), ActionSkip,
			"GitHub has not auto-merged five minutes after approval and passing checks; check the PR's merge requirements"},
		{"the update was refused once", Candidate{PR: pullAt(1, head), Statuses: []githubapp.Status{updateError(5)}, Approval: at(1), Behind: true}, at(20), ActionUpdate, ""},
		{"the update was refused twice", Candidate{PR: pullAt(1, head), Statuses: []githubapp.Status{updateError(6), updateError(5)}, Approval: at(1), Behind: true}, at(20), ActionSkip,
			UpdateError + " after two attempts; re-approve or set `accept-flaky-tests` to retry"},
		{"the update was refused twice, then approved again", Candidate{PR: pullAt(1, head), Statuses: []githubapp.Status{updateError(6), updateError(5)}, Approval: at(7), Behind: true}, at(20), ActionUpdate, ""},
		{"the update was refused and the branch caught up", Candidate{PR: pullAt(1, head), Statuses: []githubapp.Status{updateError(5)}, Approval: at(1)}, at(20), ActionSkip, ""},
		{"failed and approved again", Candidate{PR: pullAt(1, head), Statuses: []githubapp.Status{status("failure", "Tests failed", 5)}, Approval: at(6)}, at(20), ActionTest, ""},
		{"failed and waiting for the owner", Candidate{PR: pullAt(1, head), Statuses: []githubapp.Status{status("failure", "Tests failed", 5)}, Approval: at(1)}, at(20), ActionSkip, ""},
	}
	for _, tc := range cases {
		if action, message := ActionFor(tc.c, tc.now); action != tc.action || message != tc.message {
			t.Errorf("%s: %s %q, want %s %q", tc.name, action, message, tc.action, tc.message)
		}
	}

	// The order: the oldest approval first (ties by number), then the unapproved by creation time.
	late, early := pullAt(5, head), pullAt(4, head)
	unapprovedOld, unapprovedNew := pullAt(2, head), pullAt(3, head)
	unapprovedNew.CreatedAt = at(1)
	queue := []Candidate{{PR: unapprovedOld}, {PR: late, Approval: at(9)}, {PR: unapprovedNew}, {PR: early, Approval: at(9)}}
	var order []int
	for _, c := range Ordered(queue) {
		order = append(order, c.PR.Number)
	}
	if want := []int{4, 5, 3, 2}; len(order) != 4 || order[0] != want[0] || order[1] != want[1] || order[2] != want[2] || order[3] != want[3] {
		t.Fatalf("order %v, want %v", order, want)
	}
	choice := Choose(queue, at(20))
	if choice.Action != ActionTest || choice.Candidate.PR.Number != 4 {
		t.Fatalf("chose %s for %v", choice.Action, choice.Candidate)
	}
	skipped := Candidate{PR: noAutoMerge, Approval: at(1)}
	choice = Choose([]Candidate{skipped}, at(20))
	if choice.Action != ActionWait || choice.Candidate != nil || choice.Waiting[1] != "auto-merge is off" {
		t.Fatalf("with everything skipped: %+v", choice)
	}
	if choice = Choose(nil, at(20)); choice.Action != ActionWait || choice.Candidate != nil {
		t.Fatalf("an empty queue: %+v", choice)
	}
}

func TestOnlyAPlanBranchOfThisRepositoryIntoTheTargetIsEligible(t *testing.T) {
	good := pullAt(1, head)
	draft, marked, foreign, odd, elsewhere := good, good, good, good, good
	draft.Draft = true
	marked.Body = "text\n<!-- acme-submit: draft -->"
	foreign.Head.Repo.FullName = "other/widgets"
	odd.Head.Ref = "feature/x"
	elsewhere.Base.Ref = "release"
	cases := []struct {
		name   string
		pr     githubapp.Pull
		ok     bool
		reason string
	}{
		{"a plan branch", good, true, ""},
		{"another target", elsewhere, false, ""},
		{"a draft", draft, false, "the PR is a draft"},
		{"a draft submit's body", marked, false, WaitsForFinalSubmit},
		{"another branch shape", odd, false, "its branch `feature/x` is not `wip/<plan>`, the only shape the landing takes"},
		{"another repository", foreign, false, "the branch is not in this repository"},
	}
	for _, tc := range cases {
		if ok, reason := Eligible(tc.pr, "acme/widgets", "main", "<!-- acme-submit: draft -->"); ok != tc.ok || reason != tc.reason {
			t.Errorf("%s: %v %q", tc.name, ok, reason)
		}
	}
	if ok, _ := Eligible(marked, "acme/widgets", "main", ""); !ok {
		t.Error("a project with no draft marker holds nothing back for one")
	}
}

func resultFor(outcome string, mods func(*Result)) Result {
	read, zero, none := true, 0, "full"
	r := Result{Outcome: outcome, BranchHead: &head, Base: &base, ResultRead: &read, ExitStatus: &zero, Scope: &none, Tree: []byte(`"` + strings.Repeat("c", 40) + `"`)}
	if mods != nil {
		mods(&r)
	}
	return r
}

func TestAResultGivesTheStatusOnlyForItsOwnHeadAndBase(t *testing.T) {
	other := strings.Repeat("d", 40)
	notRead, one, none := false, 1, "none"
	cases := []struct {
		name         string
		result       Result
		state, words string
	}{
		{"tested", resultFor("tested", nil), "success", "Tests passed on " + base},
		{"tested, no checks needed", resultFor("tested", func(r *Result) { r.Scope = &none }), "success", "No checks needed on " + base},
		{"tested, tree is no commit id", resultFor("tested", func(r *Result) { r.Tree = []byte(`"abc"`) }), "error", "No counted test result"},
		{"tested, result file not read", resultFor("tested", func(r *Result) { r.ResultRead = &notRead }), "error", "No counted test result"},
		{"tested, exit status not zero", resultFor("tested", func(r *Result) { r.ExitStatus = &one }), "error", "No counted test result"},
		{"another head", resultFor("tested", func(r *Result) { r.BranchHead = &other }), "error", "No counted test result for this head and base"},
		{"another base", resultFor("suite_red", func(r *Result) { r.Base = &other }), "error", "No counted test result for this head and base"},
		{"suite red", resultFor("suite_red", nil), "failure", "Tests failed"},
		{"suite red, result file not read", resultFor("suite_red", func(r *Result) { r.ResultRead = &notRead; r.Message = "the pod said" }), "error", "the pod said"},
		{"merge conflict needs no result file", resultFor("merge_conflict", func(r *Result) { r.ResultRead = nil }), "failure", "Merge conflict"},
		{"static red", resultFor("static_red", nil), "failure", "Static checks failed"},
		{"gate red", resultFor("gate_red", nil), "failure", "Test gate failed"},
		{"stopped, other head", resultFor("stopped", func(r *Result) { r.BranchHead = &other; r.Message = "no pod fit" }), "error", "no pod fit"},
		{"nothing said", Result{}, "error", "Missing result"},
	}
	for _, tc := range cases {
		if state, words := ResultStatus(tc.result, head, base); state != tc.state || words != tc.words {
			t.Errorf("%s: %s %q, want %s %q", tc.name, state, words, tc.state, tc.words)
		}
	}
	for code, conflicted := range map[int]bool{409: true, 422: true} {
		if state, words := UpdateStatus(code, conflicted); state != "failure" || words != "Merge conflict" {
			t.Errorf("update %d: %s %q", code, state, words)
		}
	}
	if state, words := UpdateStatus(422, false); state != "error" || words != UpdateError {
		t.Errorf("a stale head is no conflict: %s %q", state, words)
	}
}

// Claim 5: the job's static-only retest reads the status text the daemon writes.
func TestTheStaticRetestReadsTheTextTheDaemonWrites(t *testing.T) {
	none := "none"
	for name, r := range map[string]Result{"passed": resultFor("tested", nil), "no checks": resultFor("tested", func(r *Result) { r.Scope = &none })} {
		state, words := ResultStatus(r, head, base)
		if got, ok := landing.PassedBase(words); !ok || got != base || state != "success" {
			t.Errorf("%s: %q is read as %q, %v", name, words, got, ok)
		}
		if got, ok := SuccessBase(githubapp.Status{State: state, Description: words}); !ok || got != base {
			t.Errorf("%s: the queue reads %q as %q, %v", name, words, got, ok)
		}
	}
	for _, words := range []string{"Tests passed on abc", "Tests passed on " + base + " ", "tests passed on " + base, "Testing on bbbbbbbb (try 1)"} {
		if _, ok := landing.PassedBase(words); ok {
			t.Errorf("%q is read as a success", words)
		}
	}
	if _, ok := SuccessBase(githubapp.Status{State: "failure", Description: landing.PassedText(base)}); ok {
		t.Error("a failure is a success by its words")
	}
}

func TestAnAuditAlreadyUpToDateAfterARefusedUpdateIsTestedNotUpdatedAgain(t *testing.T) {
	c := Candidate{Audit: true, Statuses: []githubapp.Status{{State: "error", Description: UpdateError}}}
	if action, _ := ActionFor(c, t0); action != ActionTest {
		t.Fatalf("up to date: %s, want %s", action, ActionTest)
	}
	c.Behind = true
	if action, _ := ActionFor(c, t0); action != ActionUpdate {
		t.Fatalf("behind: %s, want %s", action, ActionUpdate)
	}
}

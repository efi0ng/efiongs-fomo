package daemon

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/queue"
	"github.com/efi0ng/efiongs-fomo/internal/mapcaretaker"
)

const (
	auditBranch = "wip/map-caretaker-2026-12-21"
	auditorBot  = "audit[bot]"
)

type fakeRecords struct {
	standing Standing
	record   AuditRecord
	err      error
}

func (f *fakeRecords) Recorded(context.Context, time.Time, string, int) (AuditRecord, Standing, error) {
	return f.record, f.standing, f.err
}

type fakeReads struct {
	commits  []githubapp.Commit
	files    []githubapp.PullFile
	notOnTgt map[string]bool
}

func (f *fakeReads) PullCommits(context.Context, int) ([]githubapp.Commit, error) {
	return f.commits, nil
}
func (f *fakeReads) PullFiles(context.Context, int) ([]githubapp.PullFile, error) {
	return f.files, nil
}
func (f *fakeReads) OnBranch(_ context.Context, sha, _ string) (bool, error) {
	return !f.notOnTgt[sha], nil
}

type mergeCall struct {
	number     int
	head, text string
}

type fakeMerger struct {
	calls []mergeCall
	err   error
}

func (f *fakeMerger) MergePull(_ context.Context, number int, sha, title string) error {
	f.calls = append(f.calls, mergeCall{number, sha, title})
	return f.err
}

// joined is the tree the daemon's own merge of two commits gives in these tests.
func joined(first, second string) string { return "tree-" + first[:7] + "-" + second[:7] }

// auditRig is a loop with an audit's pull request #11 in the clean state: recorded, one commit, the audited card changed,
// tests passed on the target. Each case breaks it in one way.
type auditRig struct {
	*rig
	records *fakeRecords
	reads   *fakeReads
	merger  *fakeMerger
	told    map[int]string
	pull    githubapp.Pull
	land    *AuditLanding
}

func newAuditRig(t *testing.T) *auditRig {
	r := newRig(t)
	a := &auditRig{rig: r, records: &fakeRecords{standing: AuditRecordedOK, record: AuditRecord{Head: sha('a'), Card: "a.md"}},
		merger: &fakeMerger{}, told: map[int]string{}}
	a.reads = &fakeReads{commits: []githubapp.Commit{{SHA: sha('a'), Parents: []string{sha('0')}}},
		files: []githubapp.PullFile{{Name: "docs/map/a.md", Status: "modified"}}, notOnTgt: map[string]bool{}}
	a.pull.Number, a.pull.State, a.pull.CreatedAt = 11, "open", t0.Add(-time.Hour)
	a.pull.Head.SHA, a.pull.Head.Ref, a.pull.Head.Repo.FullName, a.pull.Base.Ref = sha('a'), auditBranch, repo, "main"
	a.pull.User.Login = auditorBot
	a.passed(sha('a'))
	land := &AuditLanding{Records: a.records, GitHub: a.reads, Author: auditorBot, Target: "main", Now: func() time.Time { return t0 },
		Settings: mapcaretaker.Settings{BranchPrefix: "wip/map-caretaker-", CardDir: "docs/map", PrinciplesCard: "principles.md", Protected: []string{"quality-profile.md"}},
		Tree: func(_ context.Context, _ int, first, second string) (string, error) {
			return joined(first, second), nil
		}}
	a.land = land
	r.loop.Hooks.Audit, r.loop.Merger = land.Check, a.merger
	r.loop.Hooks.CannotLand = func(n int, _, why string) { a.told[n] = why }
	r.loop.Hooks.Prepare = (&CardReview{Commits: func(_ context.Context, number int) ([]string, error) {
		if number != 11 {
			return []string{"Plan step\n\nPart of X-1"}, nil
		}
		return []string{"Cards\n\nCard-reviewed: docs/map/a.md\nCard-invariants-judged: docs/map/a.md"}, nil
	}}).Prepare
	return a
}

// passed records a landing pass of the head on the target.
func (a *auditRig) passed(head string) {
	a.gh.statuses[head] = []githubapp.Status{{ID: 1, State: "success", Context: landing.StatusContext, Description: landing.PassedText(a.gh.target), Creator: bot, CreatedAt: t0}}
}

// pass runs one pass with the audit's pull request open (and any other the test put in gh.open).
func (a *auditRig) pass() {
	a.t.Helper()
	a.gh.open = append([]githubapp.Pull{a.pull}, a.gh.open...)
	a.rig.mustPass()
	a.gh.open = a.gh.open[1:]
}

// changes is an audit's own merge of the target into the pull request, as the daemon's update makes it.
func (a *auditRig) updateMerge(previous, second, mergedSHA, tree string) githubapp.Commit {
	return githubapp.Commit{SHA: mergedSHA, Parents: []string{previous, second}, Tree: tree}
}

func TestEachLimitOfAnAuditsPullRequestAloneStopsItsMerge(t *testing.T) {
	for name, c := range map[string]struct {
		set  func(a *auditRig)
		want string
	}{
		"the author is another":                {func(a *auditRig) { a.pull.User.Login = "someone" }, "its author is someone"},
		"the first commit is not the record's": {func(a *auditRig) { a.records.record.Head = sha('9') }, "first commit is not the audit's recorded"},
		"a later commit is no merge": {func(a *auditRig) {
			a.reads.commits = append(a.reads.commits, githubapp.Commit{SHA: sha('c'), Parents: []string{sha('a')}})
			a.pull.Head.SHA = sha('c')
			a.passed(sha('c'))
		}, "not an update merge (it has 1 parents)"},
		"an update merge with another tree": {func(a *auditRig) {
			a.reads.commits = append(a.reads.commits, a.updateMerge(sha('a'), sha('1'), sha('c'), "tree-of-something-else"))
			a.pull.Head.SHA = sha('c')
			a.passed(sha('c'))
		}, "has a tree the daemon's own merge"},
		"an update merge of a commit off the target": {func(a *auditRig) {
			a.reads.commits = append(a.reads.commits, a.updateMerge(sha('a'), sha('1'), sha('c'), joined(sha('a'), sha('1'))))
			a.reads.notOnTgt[sha('1')] = true
			a.pull.Head.SHA = sha('c')
			a.passed(sha('c'))
		}, "which is not on main"},
		"the head is not the end of the commits": {func(a *auditRig) {
			a.reads.commits = append(a.reads.commits, a.updateMerge(sha('a'), sha('1'), sha('c'), joined(sha('a'), sha('1'))))
			a.pull.Head.SHA = sha('a')
		}, "is not the end of the audit's commits"},
		"a commit that is not in the chain": {func(a *auditRig) {
			a.reads.commits = append(a.reads.commits, githubapp.Commit{SHA: sha('d'), Parents: []string{sha('0')}})
		}, "neither the audit's nor an update merge"},
		"a protected card changes": {func(a *auditRig) {
			a.reads.files = append(a.reads.files, githubapp.PullFile{Name: "docs/map/quality-profile.md", Status: "modified"})
		}, "protected card docs/map/quality-profile.md"},
		"the principles card changes": {func(a *auditRig) {
			a.reads.files = []githubapp.PullFile{{Name: "docs/map/principles.md", Status: "modified"}}
		}, "protected card docs/map/principles.md"},
		"a protected card is renamed away": {func(a *auditRig) {
			a.reads.files = []githubapp.PullFile{{Name: "docs/map/old.md", Status: "renamed", Previous: "docs/map/quality-profile.md"}}
		}, "protected card docs/map/quality-profile.md"},
		"another card changes": {func(a *auditRig) {
			a.reads.files = append(a.reads.files, githubapp.PullFile{Name: "docs/map/b.md", Status: "modified"})
		}, "docs/map/b.md (modified), which an audit may not"},
		"a file outside the cards changes": {func(a *auditRig) {
			a.reads.files = append(a.reads.files, githubapp.PullFile{Name: "internal/x.go", Status: "modified"})
		}, "internal/x.go (modified), which an audit may not"},
		"the audited card is deleted": {func(a *auditRig) {
			a.reads.files = []githubapp.PullFile{{Name: "docs/map/a.md", Status: "removed"}}
		}, "docs/map/a.md (removed)"},
		"a new card without the index": {func(a *auditRig) {
			a.reads.files = append(a.reads.files, githubapp.PullFile{Name: "docs/map/new.md", Status: "added"})
		}, "its changes are not the card alone"},
		"two new cards": {func(a *auditRig) {
			a.reads.files = []githubapp.PullFile{{Name: "docs/map/a.md", Status: "modified"}, {Name: "docs/map/n1.md", Status: "added"},
				{Name: "docs/map/n2.md", Status: "added"}, {Name: "docs/map/README.md", Status: "modified"}}
		}, "its changes are not the card alone"},
		"the record's card is protected": {func(a *auditRig) { a.records.record.Card = "quality-profile.md" }, "is protected or unnamed"},
		"the tests failed": {func(a *auditRig) {
			a.gh.statuses[sha('a')] = []githubapp.Status{{ID: 2, State: "failure", Context: landing.StatusContext, Description: "Tests failed", Creator: bot, CreatedAt: t0},
				{ID: 1, State: "pending", Context: landing.StatusContext, Description: "Testing", Creator: bot, CreatedAt: t0}}
		}, "its tests did not pass on this head (Tests failed)"},
	} {
		t.Run(name, func(t *testing.T) {
			a := newAuditRig(t)
			c.set(a)
			a.pass()
			if len(a.merger.calls) != 0 || len(a.jobs.started) != 0 {
				t.Fatalf("merges %v, tests started %v: the limit did not stop it", a.merger.calls, a.jobs.started)
			}
			if !strings.Contains(a.told[11], c.want) {
				t.Errorf("the audit's schedule was told %q, want it to say %q", a.told[11], c.want)
			}
			if a.gh.count(11, "Waiting: ") != 1 {
				t.Errorf("the reason was said %d times: %v", a.gh.count(11, "Waiting: "), a.gh.comments[11])
			}
			a.pass()
			if a.gh.count(11, "Waiting: ") != 1 {
				t.Errorf("the reason was said again: %v", a.gh.comments[11])
			}
		})
	}
}

func TestACleanAuditMergesOnceWithTheHeadItCheckedAndSoDoesAnEmptyOneOrASplit(t *testing.T) {
	for name, files := range map[string][]githubapp.PullFile{
		"the card": {{Name: "docs/map/a.md", Status: "modified"}},
		"nothing":  nil,
		"a split": {{Name: "docs/map/a.md", Status: "modified"}, {Name: "docs/map/new.md", Status: "added"},
			{Name: "docs/map/README.md", Status: "modified"}},
	} {
		t.Run(name, func(t *testing.T) {
			a := newAuditRig(t)
			a.reads.files = files
			a.pass()
			want := []mergeCall{{11, sha('a'), "Land map-caretaker-2026-12-21"}}
			if fmt.Sprint(a.merger.calls) != fmt.Sprint(want) || len(a.jobs.started) != 0 {
				t.Fatalf("merges %v, want %v", a.merger.calls, want)
			}
			a.gh.merged = []githubapp.Pull{mergedAs(11, sha('a'), sha('c'), t0)}
			a.mustPass()
			if len(a.merger.calls) != 1 || a.told[11] != "" {
				t.Errorf("merges %v, told %q", a.merger.calls, a.told[11])
			}
		})
	}
}

func TestADaemonsOwnUpdateMergeIsAcceptedAndTestedAgainButTheMergeWaitsForThePass(t *testing.T) {
	a := newAuditRig(t)
	a.reads.commits = append(a.reads.commits, a.updateMerge(sha('a'), sha('1'), sha('c'), joined(sha('a'), sha('1'))))
	a.pull.Head.SHA = sha('c')
	a.pass()
	if len(a.merger.calls) != 0 || len(a.jobs.started) != 1 || a.told[11] != "" {
		t.Fatalf("merges %v, started %v, told %q: the new head has no pass yet", a.merger.calls, a.jobs.started, a.told[11])
	}
}

func TestAMergeIsOnlyForTheTestedHeadOnTheCurrentTargetAndARefusalIsSaidAndReportedOnce(t *testing.T) {
	a := newAuditRig(t)
	a.gh.behind = true
	a.pass()
	if len(a.merger.calls) != 0 || len(a.gh.updates) != 1 {
		t.Fatalf("a branch that is behind: merges %v, updates %v", a.merger.calls, a.gh.updates)
	}
	a.gh.behind = false
	a.merger.err = &githubapp.APIError{Message: "Pull Request is not mergeable", Status: 405}
	for i := 0; i < 3; i++ {
		a.pass()
	}
	if len(a.merger.calls) != 1 || !strings.Contains(a.told[11], "refused to merge") || a.gh.count(11, "refused to merge") != 1 {
		t.Fatalf("merges %v, told %q, comments %v", a.merger.calls, a.told[11], a.gh.comments[11])
	}
}

func TestTheOwnersChangeRequestHoldsAnAuditUntilItIsWithdrawn(t *testing.T) {
	a := newAuditRig(t)
	var review githubapp.Review
	review.ID, review.State, review.CommitID, review.SubmittedAt = 9, "CHANGES_REQUESTED", sha('a'), t0
	review.User.Login = owner
	a.pull.Reviews = []githubapp.Review{review}
	a.pass()
	if len(a.merger.calls) != 0 || a.told[11] != "" {
		t.Fatalf("merges %v, told %q: a change request only waits", a.merger.calls, a.told[11])
	}
	a.pull.Reviews = nil
	a.pass()
	if len(a.merger.calls) != 1 {
		t.Fatalf("merges %v after the request was withdrawn", a.merger.calls)
	}
}

func TestAnAuditComesAfterApprovedPullRequestsAndAWaitingRecordDefersIt(t *testing.T) {
	a := newAuditRig(t)
	a.gh.open = []githubapp.Pull{approved(8, sha('8'))}
	a.pass()
	if len(a.jobs.started) != 1 || a.jobs.started[0] != "pr-test-"+sha('8')+"-1" || len(a.merger.calls) != 0 {
		t.Fatalf("started %v, merges %v: the approved pull request goes first", a.jobs.started, a.merger.calls)
	}
	b := newAuditRig(t)
	b.records.standing = AuditRunning
	b.pass()
	b.records.standing = NotRecorded
	b.pass()
	if len(b.merger.calls) != 0 || len(b.jobs.started) != 0 || b.gh.count(11, CardTurnedBack) != 1 {
		t.Fatalf("merges %v, started %v, comments %v: a running record defers, an unrecorded branch is turned back", b.merger.calls, b.jobs.started, b.gh.comments[11])
	}
}

func TestOnlyARecordedAuditEverTakesTheMergeCallAndAnyOtherPullRequestStillNeedsTheOwner(t *testing.T) {
	a := newAuditRig(t)
	other := approved(8, sha('8'))
	plain := approved(12, sha('9')) // passed its tests, but the owner has not approved it
	plain.Reviews, plain.AutoMerge = nil, nil
	a.gh.statuses[plain.Head.SHA] = a.gh.statuses[sha('a')]
	a.gh.open = []githubapp.Pull{other, plain}
	a.mustPass()
	if len(a.merger.calls) != 0 || len(a.jobs.started) != 1 {
		t.Fatalf("merges %v, started %v: an approved one is tested, an unapproved one with a pass waits for the owner", a.merger.calls, a.jobs.started)
	}
	if err := a.loop.mergeAudit(context.Background(), queue.Candidate{PR: other}); err == nil || len(a.merger.calls) != 0 {
		t.Fatalf("the merge call took an ordinary pull request: %v %v", err, a.merger.calls)
	}
	none := newRig(t) // no audit hook at all: nothing lands unapproved
	pull := a.pull
	none.gh.open = []githubapp.Pull{pull}
	none.gh.statuses[pull.Head.SHA] = a.gh.statuses[sha('a')]
	none.mustPass()
	none.mustPass()
	if len(none.jobs.started) != 0 || len(none.gh.updates) != 0 {
		t.Fatalf("started %v: an audit's branch with no hook is an ordinary unapproved pull request", none.jobs.started)
	}
}

func TestAnUpToDateAuditWhoseGreenIsOfAnOldTargetIsTestedAgainAndNotMerged(t *testing.T) {
	a := newAuditRig(t)
	a.gh.target = sha('d') // the pass names an older target, yet the branch is not behind it
	a.pass()
	if len(a.jobs.started) != 1 || len(a.merger.calls) != 0 {
		t.Fatalf("started %v, merges %v: the old pass is no pass on the current target", a.jobs.started, a.merger.calls)
	}
}

func TestAnOwnersChangeRequestHoldsARedAuditWithoutReplacingIt(t *testing.T) {
	a := newAuditRig(t)
	review := githubapp.Review{ID: 9, State: "CHANGES_REQUESTED", CommitID: sha('a'), SubmittedAt: t0}
	review.User.Login = owner
	a.pull.Reviews = []githubapp.Review{review}
	a.gh.statuses[sha('a')] = []githubapp.Status{{ID: 2, State: "failure", Context: landing.StatusContext, Description: "Tests failed", Creator: bot, CreatedAt: t0},
		{ID: 1, State: "pending", Context: landing.StatusContext, Description: "Testing", Creator: bot, CreatedAt: t0}}
	a.pass()
	if a.told[11] != "" || len(a.jobs.started) != 0 {
		t.Fatalf("told %q, started %v: the owner's word holds it", a.told[11], a.jobs.started)
	}
}

func TestATransientMergeOrTrialMergeErrorIsNotAReasonToDiscardTheAudit(t *testing.T) {
	a := newAuditRig(t)
	a.merger.err = errors.New("connection reset")
	a.gh.open = []githubapp.Pull{a.pull}
	for i := 0; i < 2; i++ {
		if err := a.loop.Pass(context.Background()); err == nil {
			t.Fatal("a failed call was not an error of the pass")
		}
	}
	if len(a.merger.calls) != 2 || a.told[11] != "" {
		t.Fatalf("merges %v, told %q: a network error is tried again, not said as a refusal", a.merger.calls, a.told[11])
	}
	b := newAuditRig(t)
	b.reads.commits = append(b.reads.commits, b.updateMerge(sha('a'), sha('1'), sha('c'), joined(sha('a'), sha('1'))))
	b.pull.Head.SHA = sha('c')
	b.loop.Hooks.Audit = (&AuditLanding{Records: b.records, GitHub: b.reads, Author: auditorBot, Target: "main", Now: func() time.Time { return t0 },
		Settings: mapcaretaker.Settings{BranchPrefix: "wip/map-caretaker-", CardDir: "docs/map", PrinciplesCard: "principles.md"},
		Tree:     func(context.Context, int, string, string) (string, error) { return "", errors.New("git fetch failed") }}).Check
	b.pass()
	if b.told[11] != "" || len(b.jobs.started) != 0 {
		t.Fatalf("told %q, started %v: a failed trial merge waits and is read again", b.told[11], b.jobs.started)
	}
}

func TestAnAuditIsTestedBeforeAnUnapprovedPullRequestsSpeculativeTest(t *testing.T) {
	a := newAuditRig(t)
	delete(a.gh.statuses, sha('a'))
	plain := approved(12, sha('9'))
	plain.Reviews, plain.AutoMerge = nil, nil
	a.gh.open = []githubapp.Pull{plain}
	a.pass()
	if len(a.jobs.started) != 1 || a.jobs.started[0] != "pr-test-"+sha('a')+"-1" {
		t.Fatalf("started %v: the audit's test goes first", a.jobs.started)
	}
}

func TestAChangeRequestThatCameAfterTheQueueReadStillStopsTheMerge(t *testing.T) {
	a := newAuditRig(t)
	review := githubapp.Review{ID: 9, State: "CHANGES_REQUESTED", CommitID: sha('a'), SubmittedAt: t0}
	review.User.Login = owner
	a.gh.freshReviews = []githubapp.Review{review} // the list read had none
	a.pass()
	if len(a.merger.calls) != 0 {
		t.Fatalf("merges %v despite the owner's change request", a.merger.calls)
	}
}

func TestAHeldAuditWhosePendingStatusNamesNoJobDoesNotAbortThePass(t *testing.T) {
	a := newAuditRig(t)
	review := githubapp.Review{ID: 9, State: "CHANGES_REQUESTED", CommitID: sha('a'), SubmittedAt: t0}
	review.User.Login = owner
	a.pull.Reviews = []githubapp.Review{review}
	a.gh.statuses[sha('a')] = []githubapp.Status{{ID: 2, State: "pending", Context: landing.StatusContext, Description: "starting", Creator: bot, CreatedAt: t0}}
	a.pass()
}

func TestAnAuditWhoseBehindReadFailsWaitsAndOtherPullRequestsGoOn(t *testing.T) {
	a := newAuditRig(t)
	a.gh.fail["Behind"] = errors.New("compare failed")
	plain := approved(12, sha('9'))
	plain.Reviews, plain.AutoMerge = nil, nil
	a.gh.open = []githubapp.Pull{plain}
	a.pass()
	if len(a.jobs.started) != 1 || a.jobs.started[0] != "pr-test-"+sha('9')+"-1" || len(a.merger.calls) != 0 {
		t.Fatalf("started %v, merges %v, said %v", a.jobs.started, a.merger.calls, a.said)
	}
}

// With `land` off there is no audit hook: a recorded audit's pull request keeps its card lines and waits for the owner's
// approval like any other; an unrecorded one is still turned back, and nothing is ever merged by the daemon's own call.
func TestWithLandOffARecordedAuditKeepsItsCardLinesAndLandsOnlyByApproval(t *testing.T) {
	landOff := func() *auditRig {
		a := newAuditRig(t)
		a.loop.Hooks.Audit, a.loop.Merger = nil, nil
		review := &CardReview{Commits: func(context.Context, int) ([]string, error) {
			return []string{"Cards\n\nCard-reviewed: docs/map/a.md"}, nil
		}, Audit: a.land.Recognises}
		a.loop.Hooks.Prepare = review.Prepare
		return a
	}
	a := landOff()
	a.pass()
	a.pass()
	if a.gh.count(11, CardTurnedBack) != 0 || len(a.jobs.started) != 0 {
		t.Fatalf("comments %v, started %v: a recorded audit with no approval waits and is not turned back", a.gh.comments[11], a.jobs.started)
	}
	a.pull.Head.SHA = sha('b') // pushed again, and then approved: not yet tested
	approvedPull := approved(11, sha('b'))
	a.pull.Reviews, a.pull.AutoMerge = approvedPull.Reviews, approvedPull.AutoMerge
	a.pass()
	if len(a.jobs.started) != 1 || len(a.merger.calls) != 0 {
		t.Fatalf("started %v, merges %v: the owner's approval takes it through the ordinary queue", a.jobs.started, a.merger.calls)
	}
	b := landOff()
	b.records.standing = NotRecorded
	b.pass()
	if b.gh.count(11, CardTurnedBack) != 1 {
		t.Errorf("comments %v: an unrecorded pull request with the lines is turned back", b.gh.comments[11])
	}
}

func TestASilentProductBoxHoldsTheAuditsMergeUntilItAnswers(t *testing.T) {
	a := newAuditRig(t)
	a.jobs.listError = NoAnswer{"the job service did not answer"}
	a.pass()
	a.pass()
	if len(a.merger.calls) != 0 {
		t.Fatalf("merged behind a silent box: %v", a.merger.calls)
	}
	a.jobs.listError = nil
	a.pass()
	if len(a.merger.calls) != 1 {
		t.Fatalf("merges %v once the box answers; said %v", a.merger.calls, a.said)
	}
}

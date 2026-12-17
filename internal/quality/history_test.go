package quality

import (
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/gitfixture"
)

// merge makes a branch off main that appends lines to tests/a.t and merges it with a merge commit titled title, on day.
func merge(t *testing.T, dir, branch, title, day, lines string) (head, mergeSHA string) {
	t.Helper()
	gitfixture.Git(t, dir, "checkout", "-b", branch)
	gitfixture.Write(t, dir, "tests/a.t", gitfixture.Git(t, dir, "show", "main:tests/a.t")+"\n"+lines+"\n")
	gitfixture.Git(t, dir, "commit", "-am", branch)
	head = gitfixture.Git(t, dir, "rev-parse", "HEAD")
	gitfixture.Git(t, dir, "checkout", "main")
	t.Setenv("GIT_COMMITTER_DATE", day+"T12:00:00+0000")
	gitfixture.Git(t, dir, "merge", "--no-ff", "-m", title, branch)
	return head, gitfixture.Git(t, dir, "rev-parse", "HEAD")
}

func TestALandMergeJoinsItsRunThroughTheSecondParentOnly(t *testing.T) {
	s := load(t, settingsText)
	p := gitfixture.New(t, map[string]string{"tests/a.t": "test \"one\"\n", "src/a.rs": "x\n"}, nil)
	head, mergeSHA := merge(t, p.Main, "one", "Land one", "2026-11-10", "test \"two\"\ntest \"three\"")
	firstParent := gitfixture.Git(t, p.Main, "rev-parse", mergeSHA+"^1")
	_, _ = merge(t, p.Main, "two", "Land two (run 20261111-100000-named)", "2026-11-11", "test \"four\"")
	merge(t, p.Main, "three", "Fix typo (not a landing)", "2026-11-12", "test \"five\"")

	merges := s.LandMerges(p.Main, "main", "")
	if len(merges) != 2 || merges[0].Slug != "two" || merges[1].Slug != "one" || merges[0].RunID != "20261111-100000-named" || merges[1].RunID != "" {
		t.Fatalf("the merge titles pick the landings, newest first: %+v", merges)
	}
	if one := merges[1]; one.Date != "2026-11-10" || one.BranchHead != head || one.Diff.TestsAdded != 2 || one.Diff.TestsRemoved != 0 || !one.Diff.Touched()["tests/a.t"] {
		t.Errorf("the diff is the merge against its first parent: %+v", one)
	}
	if got := s.LandMerges(p.Main, "main", "2026-11-10"); len(got) != 1 || got[0].Slug != "one" {
		t.Errorf("until: %+v", got)
	}

	jobs := []Job{
		{RunID: "20261110-090000-pod", Outcome: "tested", BranchHead: head},
		{RunID: "20261110-080000-red", Outcome: "suite_red", BranchHead: head},
		{RunID: "20261110-230000-trial", Outcome: "tested", BranchHead: mergeSHA},    // the merge itself: never the key
		{RunID: "20261110-230001-trial", Outcome: "tested", BranchHead: firstParent}, // nor the first parent
	}
	joined := JoinRuns(merges, nil, jobs)
	if joined[1].RunID != "20261110-090000-pod" || joined[0].RunID != "20261111-100000-named" {
		t.Errorf("a plan's failures count against its own run: %+v", joined)
	}
	if got := JoinRuns(merges, nil, jobs[2:]); got[1].RunID != "" {
		t.Errorf("a run of the merge or of the first parent joins nothing: %+v", got[1])
	}
}

func TestTestsOnMasterByPeriodComeFromTheNewestCommitNotAfterTheDay(t *testing.T) {
	s := load(t, settingsText)
	t.Setenv("GIT_COMMITTER_DATE", "2026-11-01T12:00:00+0000")
	p := gitfixture.New(t, map[string]string{"tests/a.t": "test \"one\"\n", "src/a.rs": "x\n"}, nil)
	t.Setenv("GIT_COMMITTER_DATE", "2026-11-05T12:00:00+0000")
	gitfixture.Write(t, p.Main, "tests/a.t", "test \"one\"\n  test \"two\"\n  not a test \"x\"\ntest \"three\"\n")
	gitfixture.Git(t, p.Main, "commit", "-am", "more")

	ends := []string{"2026-10-31", "2026-11-03", "2026-11-05", "2026-11-09"}
	got := s.MasterTests(p.Main, "main", "", ends)
	if len(got) != 3 || got["2026-11-03"] != 1 || got["2026-11-05"] != 3 || got["2026-11-09"] != 3 {
		t.Errorf("a day before the first commit has none; a day with no commit shows the last earlier count: %v", got)
	}
	if got := s.MasterTests(p.Main, "main", "2026-11-04", ends); got["2026-11-09"] != 1 || got["2026-11-05"] != 1 {
		t.Errorf("no commit after until counts: %v", got)
	}
	if got := s.MasterTests(p.Main, "nowhere", "", ends); len(got) != 0 {
		t.Errorf("an unreadable target counts nothing: %v", got)
	}
}

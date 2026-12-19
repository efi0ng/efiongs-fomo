package daemon

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/landing/queue"
)

// three merges, newest first, as GitHub gives them.
func threeMerges() []githubapp.Pull {
	return []githubapp.Pull{
		mergedAs(3, sha('3'), sha('c'), t0),
		mergedAs(2, sha('2'), sha('d'), t0.Add(-time.Hour)),
		mergedAs(1, sha('1'), sha('e'), t0.Add(-2*time.Hour)),
	}
}

func TestSeveralMergesSettleNewestFirstAndMakeOneRelease(t *testing.T) {
	r := newRig(t)
	r.gh.merged = threeMerges()
	r.mustPass()
	if want := []string{sha('c'), sha('d'), sha('e')}; !slices.Equal(r.asked, want) {
		t.Fatalf("release asked for %v, want newest first %v", r.asked, want)
	}
	if r.made != 1 {
		t.Fatalf("%d releases made, want one for all three", r.made)
	}
	for _, n := range []int{1, 2, 3} {
		if r.gh.count(n, "- Released as `v1.1.0`") != 1 || r.gh.count(n, "**Landed**") != 1 {
			t.Fatalf("PR %d: %+v", n, r.gh.comments[n])
		}
	}
}

func TestAMergeWithAFailedReadHoldsBackTheOlderOnes(t *testing.T) {
	t.Run("the newest", func(t *testing.T) {
		r := newRig(t)
		r.gh.merged = threeMerges()
		r.gh.failRead[3] = errors.New("GitHub did not answer")
		r.mustPass()
		if len(r.asked) != 0 || len(r.gh.comments[2])+len(r.gh.comments[1]) != 0 {
			t.Fatalf("an older merge was settled first: asked %v", r.asked)
		}
		if !strings.Contains(strings.Join(r.said, "\n"), "PR #3 could not be settled: GitHub did not answer") {
			t.Fatalf("said %v", r.said)
		}
	})
	t.Run("the middle one", func(t *testing.T) {
		r := newRig(t)
		r.gh.merged = threeMerges()
		r.gh.failRead[2] = errors.New("GitHub did not answer")
		r.mustPass()
		if !slices.Equal(r.asked, []string{sha('c')}) || len(r.gh.comments[1]) != 0 || len(r.gh.comments[3]) != 1 {
			t.Fatalf("asked %v", r.asked)
		}
	})
}

func TestAMergeSettledBeforeIsNotSettledAgain(t *testing.T) {
	r := newRig(t)
	r.gh.merged = threeMerges()
	r.mustPass()
	asked := len(r.asked)
	r.mustPass()
	r.restart()
	r.mustPass()
	if len(r.asked) != asked || len(r.gh.comments[1]) != 1 {
		t.Fatalf("asked %v, comments %+v", r.asked, r.gh.comments[1])
	}
}

func TestOnlyThisRepositorysPlanBranchesAreSettled(t *testing.T) {
	r := newRig(t)
	other := mergedAs(5, sha('5'), sha('c'), t0)
	other.Head.Repo.FullName = "someone/fork"
	odd := mergedAs(6, sha('6'), sha('d'), t0)
	odd.Head.Ref = "feature/odd"
	r.gh.merged = []githubapp.Pull{other, odd}
	r.mustPass()
	if len(r.asked) != 0 || len(r.gh.comments) != 0 {
		t.Fatalf("asked %v", r.asked)
	}
}

func TestARefusedReleaseIsKeptUntilItsCommentIsPosted(t *testing.T) {
	r := newRig(t)
	calls := 0
	r.loop.Hooks.Release = func(context.Context, string) (*queue.ReleaseEntry, error) {
		calls++
		return nil, errors.New("the change files are missing.")
	}
	r.gh.merged = []githubapp.Pull{mergedAs(3, sha('3'), sha('c'), t0)}
	r.gh.fail["PostComment"] = errCrash
	r.mustPass() // the comment is lost: the refusal stays
	if !r.exists("settling/" + sha('c') + ".json") {
		t.Fatal("the refusal was not kept")
	}
	r.mustPass()
	if calls != 1 || r.gh.count(3, "- No release was made: the change files are missing. The change files stay") != 1 || r.exists("settling/"+sha('c')+".json") {
		t.Fatalf("release asked %d times, comments %+v", calls, r.gh.comments[3])
	}
}

func TestAMergeSettlesWithNoReleaseHookAtAll(t *testing.T) {
	r := newRig(t)
	r.loop.Hooks.Release = nil
	r.gh.merged = []githubapp.Pull{mergedAs(3, sha('3'), sha('c'), t0)}
	r.mustPass()
	if r.gh.count(3, "**Landed**") != 1 || r.gh.count(3, "Released") != 0 || r.gh.count(3, "No release") != 0 {
		t.Fatalf("comments %+v", r.gh.comments[3])
	}
}

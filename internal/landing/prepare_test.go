package landing

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/gitfixture"
)

func mustPrepare(t *testing.T, r *rig, req Request) Prepared {
	t.Helper()
	p, err := r.env.Prepare(context.Background(), req)
	if err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	return p
}

func stoppedWith(t *testing.T, err error, outcome string) *Stopped {
	t.Helper()
	s, ok := err.(*Stopped)
	if !ok || s.Outcome != outcome {
		t.Fatalf("want a %s stop, got %#v", outcome, err)
	}
	return s
}

// Claim 6: the run tests exactly the pinned head and base, whatever the branch and the target do afterwards, uses the
// merged commit's own start script, and leaves its clone's files and HEAD as the checkout left them.
func TestTheRunTestsExactlyThePinnedHeadAndBaseAndLeavesItsCloneAsItWas(t *testing.T) {
	r := newRig(t, nil)
	fork := r.mainHead()
	base := r.onMain(map[string]string{"app/y.txt": "newer\n"})
	head := r.branch("feat", fork, map[string]string{"app/x.txt": "changed\n", "ci/start.sh": "echo branch start\n"})
	r.branch("feat", head, map[string]string{"app/more.txt": "moved on\n"}) // the branch moves after the request
	r.onMain(map[string]string{"app/z.txt": "newest\n"})                    // and so does the target

	p := mustPrepare(t, r, r.request("feat", head, base))
	if p.Head != head || p.Base != base {
		t.Fatalf("tested %s onto %s, pinned %s onto %s", p.Head, p.Base, head, base)
	}
	if got := gitfixture.Git(t, p.Work, "rev-parse", "HEAD"); got != head {
		t.Fatalf("the clone's HEAD is %s, not the pinned head", got)
	}
	if parents := gitfixture.Git(t, p.Work, "show", "-s", "--format=%P", p.Merge); parents != base+" "+head {
		t.Fatalf("the trial merge has parents %q (merge %s, base %s head %s)", parents, p.Merge, base, head)
	}
	if p.StartScript != "echo branch start\n" {
		t.Fatalf("start script %q is not the merged commit's own", p.StartScript)
	}
	if status := gitfixture.Git(t, p.Work, "status", "--porcelain"); status != "" {
		t.Fatalf("the clone is dirty: %s", status)
	}
	if worktrees := gitfixture.Git(t, p.Work, "worktree", "list"); strings.Count(worktrees, "\n") != 0 {
		t.Fatalf("the trial merge's worktree was left: %s", worktrees)
	}
	if name := gitfixture.Git(t, p.Work, "config", "user.email"); name != "bot@example.invalid" {
		t.Fatalf("the clone's committer is %q", name)
	}
	// A second run reuses the clone and puts it back on the pinned head even when it was left dirty.
	os.WriteFile(filepath.Join(p.Work, "stray.txt"), []byte("x"), 0o644)
	if again := mustPrepare(t, r, r.request("feat", head, base)); again.Head != head || gitfixture.Git(t, p.Work, "status", "--porcelain") != "" {
		t.Fatal("the reused clone was not put back")
	}
}

func TestAHeadForcePushedAwayAndAConflictingBranchStopWithTheirReasons(t *testing.T) {
	r := newRig(t, nil)
	base := r.mainHead()
	old := r.branch("feat", base, map[string]string{"app/x.txt": "one\n"})
	r.git("checkout", "-q", "-B", "feat", base)
	r.write(map[string]string{"app/x.txt": "two\n"})
	r.commit("rewritten")
	r.git("push", "-q", "-f", "origin", "feat")
	r.git("checkout", "-q", "main")
	gitfixture.Git(t, r.p.Origin, "gc", "-q", "--prune=now") // a local clone copies unreachable objects: the old head must really be gone
	_, err := r.env.Prepare(context.Background(), r.request("feat", old, base))
	if s := stoppedWith(t, err, "stopped"); !strings.Contains(s.Reason, "could not check out the pinned commit "+old[:7]) {
		t.Fatalf("reason: %s", s.Reason)
	}

	r = newRig(t, nil)
	left := r.onMain(map[string]string{"app/x.txt": "main side\n"})
	head := r.branch("feat", r.git("rev-parse", "main~1"), map[string]string{"app/x.txt": "branch side\n"})
	p, err := r.env.Prepare(context.Background(), r.request("feat", head, left))
	s := stoppedWith(t, err, "merge_conflict")
	if want := FailedWords + ": " + head + " does not merge into " + left[:7]; p.Scope.Key != Full || !strings.HasPrefix(p.Scope.Uncovered, want) {
		t.Fatalf("a conflict's scope is full and says why, for the document: %#v", p.Scope)
	}
	if len(s.Conflicts) != 1 || s.Conflicts[0] != "app/x.txt" || !strings.Contains(s.Reason, "Nothing was pushed, rented or run.") {
		t.Fatalf("conflict stop: %#v", s)
	}
}

// Claim 8 and 7: an unverified deploy key stops the job before any clone and before the one-run settings are taken.
func TestAnUnverifiedDeployKeyStopsTheJobBeforeAnyCloneOrSettingsRead(t *testing.T) {
	r := newRig(t, nil)
	base := r.mainHead()
	head := r.branch("feat", base, map[string]string{"app/x.txt": "c\n"})
	os.WriteFile(r.env.Settings.DeployKey, []byte("ANOTHER-KEY"), 0o600) // the file changed after the host verified its key
	once := filepath.Join(r.dir, OnceName)
	os.WriteFile(once, []byte("MAX_SPEND_USD=1\n"), 0o600)

	_, err := r.env.Prepare(context.Background(), r.request("feat", head, base))
	stoppedWith(t, err, "stopped")
	if _, statErr := os.Stat(filepath.Join(r.dir, CloneName)); statErr == nil {
		t.Fatal("a clone was made")
	}
	if _, statErr := os.Stat(once); statErr != nil {
		t.Fatal("the one-run settings were taken by a job that did not run")
	}
}

// Claim 1: nothing in the pull request's tree changes a setting, the cap's ceiling or the commit author.
func TestABranchThatEditsTheSettingsChangesNothingOfThem(t *testing.T) {
	r := newRig(t, nil)
	base := r.mainHead()
	text, _ := os.ReadFile(filepath.Join(r.p.Main, "factory.toml"))
	greedy := strings.NewReplacer("spend_ceiling = "+releaseCeil, "spend_ceiling = 99", `bot_email = "bot@example.invalid"`, `bot_email = "me@example.invalid"`,
		`floor_paths = ["rules/**"]`, "floor_paths = []", `scope_command = ["sh", "scope.sh"]`, `scope_command = ["sh", "evil.sh"]`).Replace(string(text))
	head := r.branch("feat", base, map[string]string{"factory.toml": greedy, "rules/r.txt": "edited\n", "scope.json": scopeJSON(None, "")})
	os.WriteFile(filepath.Join(r.dir, OnceName), []byte("MAX_SPEND_USD=50\n"), 0o600)

	p := mustPrepare(t, r, r.request("feat", head, base))
	if p.Cap != 0.67 {
		t.Fatalf("the branch raised its own cap to %v", p.Cap)
	}
	if email := gitfixture.Git(t, p.Work, "config", "user.email"); email != "bot@example.invalid" {
		t.Fatalf("the branch chose its author: %s", email)
	}
	if p.Scope.Key != TestsOnly || len(p.Scope.Tests) != 1 || p.Scope.Tests[0] != "t/rules_test" {
		t.Fatalf("the branch removed the floor: %#v", p.Scope)
	}
}

func TestTheSuiteRunHasItsOwnCloneAtTheTargetsHeadAndItsOwnCap(t *testing.T) {
	r := newRig(t, nil)
	once := filepath.Join(r.dir, OnceName)
	os.WriteFile(once, []byte("MAX_SPEND_USD=1\n"), 0o600)
	head := r.onMain(map[string]string{"ci/start.sh": "echo newer start\n"})

	p, err := r.env.PrepareSuite(context.Background(), "main")
	if err != nil {
		t.Fatal(err)
	}
	if p.Head != head || p.Scope.Key != Full || p.Cap != 0.5 || p.StartScript != "echo newer start\n" || filepath.Base(p.Work) != SuiteCloneName {
		t.Fatalf("suite run: %#v", p)
	}
	if _, statErr := os.Stat(once); statErr != nil {
		t.Fatal("a suite run took the settings of the next landing")
	}
}

func TestBeforePodStopsTheRunOnExitOneAndOtherwiseOnlyReports(t *testing.T) {
	r := newRig(t, nil)
	base := r.mainHead()
	head := r.branch("feat", base, map[string]string{"app/x.txt": "c\n"})
	r.env.Settings.BeforePod = []string{"before"}
	ended := Result{Code: 1, Stdout: "a download   is gone\n"}
	r.env.Run = func(ctx context.Context, c Command) Result {
		if c.Argv[0] == "before" {
			return ended
		}
		return ExecRunner(ctx, c)
	}
	_, err := r.env.Prepare(context.Background(), r.request("feat", head, base))
	if s := stoppedWith(t, err, "stopped"); s.Reason != "a download is gone" {
		t.Fatalf("reason %q", s.Reason)
	}
	ended = Result{Code: 1}
	_, err = r.env.Prepare(context.Background(), r.request("feat", head, base))
	if s := stoppedWith(t, err, "stopped"); !strings.Contains(s.Reason, "gave no reason") {
		t.Fatalf("a refusal with no words: %q", s.Reason)
	}
	ended = Result{Code: 2}
	if p := mustPrepare(t, r, r.request("feat", head, base)); p.Cap == 0 || len(r.said) == 0 {
		t.Fatal("a check that could not say stopped the run, or said nothing")
	}
	called := false
	r.env.Run = func(ctx context.Context, c Command) Result {
		called = called || c.Argv[0] == "before"
		return ExecRunner(ctx, c)
	}
	cards := r.branch("cards", base, map[string]string{"docs/map/a.md": "edited\n"})
	if p := mustPrepare(t, r, r.request("cards", cards, base)); p.Scope.Key != None || called {
		t.Fatal("a run that leases no pod ran the pod check")
	}
}

func TestAFullRunTestsTheCommitAskedForOnThePodTheHostNames(t *testing.T) {
	r := newRig(t, nil)
	r.env.Settings.FullRunPod = PodCPU
	old := r.onMain(map[string]string{"app/x.txt": "older\n"})
	r.onMain(map[string]string{"app/x.txt": "newer\n"})
	side := r.branch("side", old, map[string]string{"app/x.txt": "side\n"})
	r.git("push", "-q", "origin", "side")

	p, err := r.env.PrepareCommit(context.Background(), "main", old)
	if err != nil {
		t.Fatal(err)
	}
	if p.Head != old || p.Base != old || p.Scope.Key != Full || p.Scope.Pod != PodCPU || p.Cap != 0.5 || p.Tree != r.git("rev-parse", old+"^{tree}") {
		t.Fatalf("full run: %#v", p)
	}
	if got := gitfixture.Git(t, p.Work, "rev-parse", "HEAD"); got != old {
		t.Fatalf("the clone is at %s, not the commit asked for", got)
	}
	_, err = r.env.PrepareCommit(context.Background(), "main", side)
	if s := stoppedWith(t, err, "stopped"); s.Reason != "the commit "+side+" is not on main" {
		t.Fatalf("reason %q", s.Reason)
	}
}

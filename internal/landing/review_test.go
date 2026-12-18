package landing

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// cancelledStore is ci-logs behind a program: a cancelled context writes nothing.
type cancelledStore struct{ *recordStore }

func (s cancelledStore) PutDir(ctx context.Context, prefix, folder string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.recordStore.PutDir(ctx, prefix, folder)
}

// A run that is interrupted has a run id and may have cost money: its record is still written.
func TestAnInterruptedRunStillLeavesItsRecord(t *testing.T) {
	h := newHarness(t)
	ctx, interrupt := context.WithCancel(context.Background())
	defer interrupt()
	h.job.Store = cancelledStore{h.store}
	h.job.Rent = func(context.Context, Prepared, Rental) (Leased, error) {
		interrupt()
		return Leased{Close: func() {}}, &Stopped{Outcome: "stopped", Reason: "interrupted"}
	}
	if doc := h.job.Test(ctx, h.prepared.Request); doc.RunID == nil || h.store.files["jobs/"+*doc.RunID+".json"] == "" {
		t.Fatalf("no record of the interrupted run: %v, said %q", h.store.files, h.said)
	}
}

// A configured path is matched as written, whatever its alphabet: a floor path that never matched would hold nothing.
func TestAPathPatternMatchesLettersOutsideASCII(t *testing.T) {
	for _, c := range []struct {
		pattern, path string
		want          bool
	}{{"règles/**", "règles/a/b.txt", true}, {"規則/?.txt", "規則/é.txt", true}, {"règles/*", "regles/a", false}} {
		if got := matchAny([]string{c.pattern}, c.path); got != c.want {
			t.Errorf("%s on %s: %v", c.pattern, c.path, got)
		}
	}
}

// With none of the kept names set the scope code gets an empty environment: none at all would mean the job's own.
func TestTheScopeEnvironmentIsNeverTheJobsOwn(t *testing.T) {
	if env := (Env{Environ: []string{"SECRET=x"}}).cleanEnvironment(); env == nil || len(env) != 0 {
		t.Fatalf("%#v", env)
	}
}

// The results are copied back from regular files only: a link in the output folder could name a key of the pod.
func TestTheResultsAreNotCopiedThroughALink(t *testing.T) {
	s := newSteps(t)
	s.pod.out["result.json"], s.pod.out["static.out"] = goodResult, deploySecret
	s.pod.outLinks = map[string]bool{"static.out": true}
	if err := s.run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(s.spec.Out, "results", "static.out")); err == nil {
		t.Error("the link was followed")
	}
	if _, err := os.Stat(filepath.Join(s.spec.Out, "results", "result.json")); err != nil {
		t.Errorf("the result itself: %v", err)
	}
}

// A pod that was not confirmed released may still bill: that is said after a run that ended well too.
func TestAPodNotConfirmedReleasedIsSaidAfterAGoodRunToo(t *testing.T) {
	r := newRent(t)
	r.pool.refuse = errors.New("the broker went away")
	if _, err := r.rent(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.said(), "A pod was not confirmed released (the broker went away)") {
		t.Fatalf("said %q", r.said())
	}
}

// The project's check of a pod is the installed release's, wherever the job itself was started.
func TestThePodCheckRunsInTheInstalledRelease(t *testing.T) {
	r := newRent(t)
	r.env.Release = pinRelease(t)
	r.env.Settings.PodCheck = []string{"sh", "-c", "[ -f the-release ]"}
	if err := os.WriteFile(filepath.Join(r.env.Release, "the-release"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := r.rent(context.Background()); err != nil {
		t.Fatalf("the check did not run there: %v", err)
	}
}

// A run by hand cannot raise its own cap: with no approved revision to read it refuses, whatever its checkout's table
// says, and a whole suite's cap is held to the approved ceiling too.
func TestARunWithNoApprovedCeilingRefusesAndASuiteIsHeldToIt(t *testing.T) {
	r := newRig(t, nil)
	base := r.mainHead()
	head := r.branch("feat", base, map[string]string{"app/x.txt": "c\n"})
	r.env.Settings.SpendDefault, r.env.Settings.SpendCeiling, r.env.Settings.SuiteSpend = 50, 99, 50 // the checkout's own table, edited

	p, err := r.env.PrepareSuite(context.Background(), "main")
	if err != nil || p.Cap != 2.0 {
		t.Errorf("a suite's cap of 50 under an approved ceiling of 2: %v, %v", p.Cap, err)
	}

	r.git("update-ref", "-d", "refs/remotes/origin/main")
	p, err = r.env.Prepare(context.Background(), r.request("feat", head, base))
	if s, ok := err.(*Stopped); !ok || s.Outcome != "stopped" || !strings.Contains(s.Reason, "No spend ceiling can be read from origin/main:factory.toml") {
		t.Errorf("a pull request's run went on with a cap of %v: %v", p.Cap, err)
	}
	p, err = r.env.PrepareSuite(context.Background(), "main")
	if s, ok := err.(*Stopped); !ok || s.Outcome != "stopped" || !strings.Contains(s.Reason, "No spend ceiling can be read") {
		t.Errorf("a suite's run went on with a cap of %v: %v", p.Cap, err)
	}
}

// What the store's program prints may name a key, and these errors reach the pull request's comment: they give the exit
// status and never its words.
func TestAStoreErrorNeverCarriesTheProgramsOwnWords(t *testing.T) {
	c := Cistore{Program: "cistore", Run: func(context.Context, Command) Result {
		return Result{Code: 3, Stderr: "refused: " + tokenSecret, Stdout: tokenSecret}
	}}
	ctx := context.Background()
	_, written := c.Written(ctx, "k", 1)
	_, listed := c.List(ctx, "runs")
	_, _, got := c.Get(ctx, "k")
	for name, err := range map[string]error{"token": c.Token(ctx, "runs", "r1", "out"), "wait": written, "list": listed, "get": got,
		"fetch": c.Fetch(ctx, "k", "out", "sha"), "put-dir": c.PutDir(ctx, "runs/r1", "folder")} {
		if err == nil || strings.Contains(err.Error(), tokenSecret) || !strings.Contains(err.Error(), "exit 3") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

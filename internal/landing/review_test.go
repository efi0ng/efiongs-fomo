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
	r.env.Release = t.TempDir()
	r.env.Settings.PodCheck = []string{"sh", "-c", "[ -f the-release ]"}
	if err := os.WriteFile(filepath.Join(r.env.Release, "the-release"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := r.rent(context.Background()); err != nil {
		t.Fatalf("the check did not run there: %v", err)
	}
}

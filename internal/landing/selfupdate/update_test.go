package selfupdate

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
)

func (r *rig) failed() string {
	data, _ := os.ReadFile(filepath.Join(r.dir, FailedFile))
	return string(data)
}

// A newer release of the project goes through the whole order, in order, and ends with the new program in place.
func TestProjectReleaseGoodUpdateOrderAndSwap(t *testing.T) {
	o := newOrigin(t)
	c := o.clone("xyz-v1.0.0")
	r := newRig(t, c)
	r.began()
	want := o.release("xyz-v1.1.0")
	r.placed[c] = "v2"
	r.later()
	if !r.update() {
		t.Fatal("no swap")
	}
	if got := head(t, c); got != want {
		t.Fatalf("checkout at %s, want the new release %s", got, want)
	}
	if got := strings.Join(r.calls, ","); got != "install,fill,check acme/p1,setup" {
		t.Fatalf("order %s", got)
	}
	if r.programText() != "program v2" || !r.up.Swapped() || r.swaps != 1 || !r.up.Holding() {
		t.Fatalf("program %q swapped %v swaps %d holding %v", r.programText(), r.up.Swapped(), r.swaps, r.up.Holding())
	}
	rec := r.record()
	if rec["tag"] != "xyz-v1.1.0" || rec["commit"] != want || rec["package"] != "v2" || rec["updating_to"] != nil || rec["failure"] != nil || rec["updated_at"] == nil {
		t.Fatalf("record %v", rec)
	}
}

// Each way a project release can fail leaves the old program and the old release, records the failure, and runs the
// set-up again so the box matches the old release.
func TestProjectReleaseFailsAtEachStage(t *testing.T) {
	for _, stage := range []string{"install", "check", "setup", "swap"} {
		t.Run(stage, func(t *testing.T) {
			o := newOrigin(t)
			c := o.clone("xyz-v1.0.0")
			r := newRig(t, c)
			r.began()
			before := head(t, c)
			o.release("xyz-v1.1.0")
			r.placed[c] = "v2"
			if stage == "swap" {
				r.up.Program = filepath.Join(r.dir, "no-such-folder", "landing")
			} else {
				r.fail[stage] = "it broke here"
			}
			r.later()
			if r.update() {
				t.Fatal("swapped")
			}
			if r.programText() != "old program" || head(t, c) != before || r.up.Swapped() || r.up.Holding() || r.swaps != 0 {
				t.Fatalf("not the old daemon: %q at %s", r.programText(), head(t, c))
			}
			rec := r.record()
			failure, _ := rec["failure"].(map[string]any)
			if failure["tag"] != "xyz-v1.1.0" || failure["back_to"] != "xyz-v1.0.0" || failure["reason"] == "" || rec["tag"] != "xyz-v1.0.0" || rec["updating_to"] != nil {
				t.Fatalf("record %v", rec)
			}
			if r.failed() != "xyz-v1.1.0\n" {
				t.Fatalf("failed file %q", r.failed())
			}
			if stage != "install" && stage != "check" && r.calls[len(r.calls)-1] != "setup" {
				t.Fatalf("set-up not run again on the old release: %v", r.calls)
			}
		})
	}
}

// A refused check must leave the program alone: the new one is never put in place before it passed (no working daemon).
func TestProgramIsNotReplacedBeforeItsCheckPassed(t *testing.T) {
	o := newOrigin(t)
	c := o.clone("xyz-v1.0.0")
	r := newRig(t, c)
	r.began()
	o.release("xyz-v1.1.0")
	r.placed[c] = "v2"
	r.fail["check"] = "refused"
	r.later()
	r.update()
	if r.programText() != "old program" {
		t.Fatalf("program is %q", r.programText())
	}
}

// A failed release is not tried again, also after a restart; a newer release is.
func TestFailedReleaseIsNotTriedAgainButANewerIs(t *testing.T) {
	o := newOrigin(t)
	c := o.clone("xyz-v1.0.0")
	r := newRig(t, c)
	r.began()
	o.release("xyz-v1.1.0")
	r.placed[c] = "v2"
	r.placed[c] = "v1"
	r.fail["setup"] = "no"
	r.later()
	r.update()
	r.calls = nil
	for _, restarted := range []bool{false, true} {
		if restarted {
			r.up = &Updater{Dir: r.dir, Daemon: r.up.Daemon, Program: r.program, Setup: r.up.Setup, Jobs: r, Git: r.up.Git, Exec: r.exec, Fill: r.fill,
				Now: r.up.Now, Limits: DefaultLimits, Say: func(string) {}, RunningNow: r.up.RunningNow, Projects: r.up.Projects, Kinds: r.up.Kinds}
			r.began()
		}
		r.later()
		if r.update() || r.called("fill") || r.called("setup") {
			t.Fatalf("tried again (restarted %v): %v", restarted, r.calls)
		}
	}
	delete(r.fail, "setup")
	o.release("xyz-v1.2.0")
	r.later()
	if !r.update() || r.record()["tag"] != "xyz-v1.2.0" {
		t.Fatalf("the newer release was not taken: %v", r.record())
	}
}

// A cache that is not filled is tried again at the next look and is no failed release.
func TestUnfilledCacheIsTriedAgainAndIsNoFailure(t *testing.T) {
	o := newOrigin(t)
	c := o.clone("xyz-v1.0.0")
	r := newRig(t, c)
	r.began()
	before := head(t, c)
	o.release("xyz-v1.1.0")
	r.placed[c] = "v2"
	r.fail["fill"] = "no network"
	r.later()
	if r.update() || r.failed() != "" || r.record()["failure"] != nil || head(t, c) != before {
		t.Fatalf("recorded or moved: %q %v", r.failed(), r.record())
	}
	delete(r.fail, "fill")
	r.later()
	if !r.update() || r.programText() != "program v2" {
		t.Fatal("not tried again")
	}
}

// A new pin with no binary for a tool the running daemon lists (a renamed tool) is refused once: it is recorded as failed,
// the box keeps its release and the next look does not fill the cache again.
func TestAPinLackingAListedToolIsRefusedOnceAndNotTriedAgain(t *testing.T) {
	o := newOrigin(t)
	c := o.clone("xyz-v1.0.0")
	r := newRig(t, c)
	r.began()
	before := head(t, c)
	o.release("xyz-v1.1.0")
	r.placed[c] = "v2"
	r.fail["fill-missing"] = "fomo: no tool old-pass in the pinned suite v2"
	r.later()
	if r.update() || strings.TrimSpace(r.failed()) != "xyz-v1.1.0" || head(t, c) != before || r.programText() != "old program" {
		t.Fatalf("not refused and kept: %q %v", r.failed(), r.record())
	}
	r.placed[c] = "v1" // the move is undone: the checkout holds the running package again
	r.calls = nil
	r.later()
	if r.update() || r.called("fill") {
		t.Fatalf("tried again: %v", r.calls)
	}
}

// A tag counts only when it contains the running commit; the project's release goes before the package.
func TestOnlyAReleaseContainingTheRunningCommitIsTaken(t *testing.T) {
	o := newOrigin(t)
	base := head(t, o.work)
	o.release("xyz-v1.1.0")
	o.sideTag("xyz-v9.0.0", base) // the newest by number, a different line of history
	want := o.release("xyz-v1.2.0")
	c := o.clone("xyz-v1.1.0")
	r := newRig(t, c)
	r.began()
	r.later()
	r.update()
	if got := head(t, c); got != want || r.record()["tag"] != "xyz-v1.2.0" {
		t.Fatalf("took %s (%v), want xyz-v1.2.0", got, r.record()["tag"])
	}
}

func TestProjectReleaseGoesBeforeThePackage(t *testing.T) {
	o := newOrigin(t)
	c := o.clone("xyz-v1.0.0")
	r := newRig(t, c)
	r.began()
	o.release("xyz-v1.1.0")
	r.placed[c] = "v2" // the package moved too
	r.later()
	r.update()
	if r.record()["tag"] != "xyz-v1.1.0" || r.record()["package"] != "v2" || len(r.calls) == 0 || r.calls[0] != "install" {
		t.Fatalf("%v %v", r.record(), r.calls)
	}
	var installs int
	for _, call := range r.calls {
		if call == "install" {
			installs++
		}
	}
	if installs != 1 {
		t.Fatalf("one update brings one install, got %d", installs)
	}
}

// A newer package alone: no project release, the install runs, and the daemon swaps, `tag` unchanged.
func TestPackageUpdate(t *testing.T) {
	o := newOrigin(t)
	c := o.clone("xyz-v1.0.0")
	r := newRig(t, c)
	r.began()
	r.placed[c] = "v2"
	r.later()
	if !r.update() {
		t.Fatal("no swap")
	}
	rec := r.record()
	if rec["tag"] != "xyz-v1.0.0" || rec["package"] != "v2" || rec["package_failure"] != nil || r.programText() != "program v2" {
		t.Fatalf("record %v", rec)
	}
}

func TestSamePackageIsNotAnUpdate(t *testing.T) {
	o := newOrigin(t)
	c := o.clone("xyz-v1.0.0")
	r := newRig(t, c)
	r.began()
	r.later()
	if r.update() || r.called("fill") || r.called("setup") || r.programText() != "old program" {
		t.Fatalf("an update with nothing new: %v", r.calls)
	}
}

// A failed package release is recorded, not tried again (also after a restart), and a newer one is tried.
func TestFailedPackageIsRememberedAndANewerIsTried(t *testing.T) {
	o := newOrigin(t)
	c := o.clone("xyz-v1.0.0")
	r := newRig(t, c)
	r.began()
	r.placed[c] = "v2"
	r.fail["setup"] = "the set-up broke"
	r.later()
	if r.update() || r.programText() != "old program" {
		t.Fatal("swapped on a failed set-up")
	}
	pf, _ := r.record()["package_failure"].(map[string]any)
	if pf["package"] != "v2" || pf["reason"] == "" || r.record()["package"] != "v1" || r.failed() != "" {
		t.Fatalf("record %v", r.record())
	}
	r.calls = nil
	r.later()
	if r.update() || r.called("setup") {
		t.Fatalf("tried the failed package again: %v", r.calls)
	}
	r.placed[c] = "v3"
	delete(r.fail, "setup")
	r.later()
	if !r.update() || r.record()["package"] != "v3" || r.record()["package_failure"] != nil {
		t.Fatalf("newer package: %v", r.record())
	}
}

// Check runs for each project that runs now, and only those: a failing one that does not run cannot refuse the update.
func TestCheckRunsForRunningProjectsOnly(t *testing.T) {
	o := newOrigin(t)
	a, b := o.clone("xyz-v1.0.0"), o.clone("xyz-v1.0.0")
	r := newRig(t, a, b)
	r.began()
	r.running = []string{"acme/p1"}
	r.fail["check acme/p2"] = "p2 would not run"
	r.placed[a], r.placed[b] = "v2", "v2"
	r.later()
	if !r.update() || r.called("check acme/p2") || !r.called("check acme/p1") {
		t.Fatalf("calls %v", r.calls)
	}
}

func TestAProjectThatRunsNowAndFailsUnderTheNewProgramRefusesIt(t *testing.T) {
	o := newOrigin(t)
	a, b := o.clone("xyz-v1.0.0"), o.clone("xyz-v1.0.0")
	r := newRig(t, a, b)
	r.began()
	r.fail["check acme/p2"] = "p2 would not run"
	r.placed[a], r.placed[b] = "v2", "v2"
	r.later()
	if r.update() || r.programText() != "old program" {
		t.Fatal("swapped")
	}
	if pf, _ := r.record()["package_failure"].(map[string]any); !strings.Contains(pf["reason"].(string), "acme/p2") {
		t.Fatalf("record %v", r.record())
	}
}

// Projects whose copies hold different releases (a guard: the box's choice puts one in every copy): the daemon keeps the one it runs, says so, and records no failure.
func TestProjectsPickingDifferentPackagesKeepTheRunningRelease(t *testing.T) {
	o := newOrigin(t)
	a, b := o.clone("xyz-v1.0.0"), o.clone("xyz-v1.0.0")
	r := newRig(t, a, b)
	said := r.said()
	r.began()
	r.placed[a], r.placed[b] = "v2", "v3"
	r.later()
	if r.update() || r.called("fill") || r.programText() != "old program" || r.record()["package_failure"] != nil {
		t.Fatalf("calls %v", r.calls)
	}
	if !slices.ContainsFunc(*said, func(s string) bool { return strings.Contains(s, "different Factory releases") }) {
		t.Fatalf("said %v", *said)
	}
}

func TestLookIsEveryTenMinutesUnlessForced(t *testing.T) {
	o := newOrigin(t)
	c := o.clone("xyz-v1.0.0")
	r := newRig(t, c)
	r.began()
	r.update() // the first look, at the start: nothing newer
	r.placed[c] = "v2"
	if r.update() {
		t.Fatal("looked again at once")
	}
	if ok, _ := r.up.Update(t.Context(), true); !ok {
		t.Fatal("a forced look (after the daemon's own release) did not look")
	}
}

// Only this daemon's own tests run and a newer release is known: the projects start nothing new until they end, then the update happens.
func TestOwnTestsHoldTheProjectsBackThenTheUpdateRuns(t *testing.T) {
	o := newOrigin(t)
	a, b := o.clone("xyz-v1.0.0"), o.clone("xyz-v1.0.0")
	r := newRig(t, a, b)
	r.began()
	r.placed[a], r.placed[b] = "v2", "v2"
	o.release("xyz-v1.1.0") // a newer release is what holds the projects back
	r.later()
	r.jobs = []daemon.Job{{ID: "1", Kind: "p2-test", State: "running"}} // a stopped project's test still in its slot
	if r.update() || !r.up.Holding() || len(r.calls) != 0 {
		t.Fatalf("holding %v calls %v", r.up.Holding(), r.calls)
	}
	r.jobs = nil // the test ended; no new look is due, but the held one is looked at once
	if !r.update() {
		t.Fatalf("no update after the tests ended: %v", r.calls)
	}
}

// Any other job runs: the update waits and landings go on.
func TestAnotherJobMakesTheUpdateWaitWithoutHolding(t *testing.T) {
	o := newOrigin(t)
	c := o.clone("xyz-v1.0.0")
	r := newRig(t, c)
	r.began()
	r.placed[c] = "v2"
	r.later()
	for _, jobs := range [][]daemon.Job{
		{{Kind: "full-suite", State: "running"}},
		{{Kind: "p1-test", State: "running"}, {Kind: "review", State: "running"}},
	} {
		r.jobs = jobs
		if r.update() || r.up.Holding() || len(r.calls) != 0 {
			t.Fatalf("jobs %v: holding %v calls %v", jobs, r.up.Holding(), r.calls)
		}
	}
}

// A job service that does not answer: the update waits and holds nothing back.
func TestJobServiceThatDoesNotAnswerMakesTheUpdateWait(t *testing.T) {
	o := newOrigin(t)
	c := o.clone("xyz-v1.0.0")
	r := newRig(t, c)
	r.began()
	r.placed[c] = "v2"
	r.later()
	r.jobsErr = daemon.NoAnswer{Reason: "no answer"}
	if r.update() || r.up.Holding() || len(r.calls) != 0 {
		t.Fatalf("holding %v calls %v", r.up.Holding(), r.calls)
	}
	r.jobsErr = nil
	if !r.update() {
		t.Fatal("did not update once the service answered")
	}
}

// After a failure the projects go on: nothing stays held.
func TestFailedUpdateReleasesTheHold(t *testing.T) {
	o := newOrigin(t)
	c := o.clone("xyz-v1.0.0")
	r := newRig(t, c)
	r.began()
	r.placed[c] = "v2"
	r.fail["check"] = "no"
	r.later()
	r.update()
	if r.up.Holding() {
		t.Fatal("still holding")
	}
}

// tools.json keeps its old fields with their old meaning; the package fields are new.
func TestToolsJSONKeepsItsFields(t *testing.T) {
	o := newOrigin(t)
	c := o.clone("xyz-v1.0.0")
	r := newRig(t, c)
	r.began()
	rec := r.record()
	for _, key := range []string{"tag", "commit", "updated_at", "updating_to", "failure", "package", "package_failure"} {
		if _, ok := rec[key]; !ok {
			t.Fatalf("key %s missing from %v", key, rec)
		}
	}
	if rec["tag"] != "xyz-v1.0.0" || rec["commit"] != head(t, c) || rec["updated_at"] != nil || rec["package"] != "v1" || len(rec) != 7 {
		t.Fatalf("record %v", rec)
	}
	r.up.Begin(t.Context()) // a restart of the same code keeps the failure and the time of the update
	if r.record()["commit"] != head(t, c) {
		t.Fatal("commit lost")
	}
}

func TestBeginKeepsFailureAndUpdateTimeOfTheSameCode(t *testing.T) {
	o := newOrigin(t)
	c := o.clone("xyz-v1.0.0")
	r := newRig(t, c)
	old := `{"tag":"xyz-v1.0.0","commit":"` + head(t, c) + `","updated_at":"2026-12-18T10:00:00+00:00","updating_to":"xyz-v1.1.0","failure":{"tag":"xyz-v0.9.0","back_to":null,"at":"x","reason":"y"},"package":"v0","package_failure":null}`
	if err := os.WriteFile(filepath.Join(r.dir, ToolsFile), []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	r.began()
	rec := r.record()
	if rec["updated_at"] != "2026-12-18T10:00:00+00:00" || rec["updating_to"] != nil || rec["failure"] == nil || rec["package"] != "v0" {
		t.Fatalf("record %v", rec)
	}
}

// A look that finds nothing newer never holds the projects back, however many of this daemon's tests run.
func TestALookWithNothingNewerNeverHoldsTheProjects(t *testing.T) {
	o := newOrigin(t)
	a, b := o.clone("xyz-v1.0.0"), o.clone("xyz-v1.0.0")
	r := newRig(t, a, b)
	r.began()
	r.update() // the look at the start
	r.later()
	r.calls = nil
	r.jobs = []daemon.Job{{ID: "1", Kind: "p1-test", State: "running"}}
	if r.update() || r.up.Holding() || len(r.calls) != 0 {
		t.Fatalf("nothing newer exists, yet holding %v (calls %v)", r.up.Holding(), r.calls)
	}
	o.release("xyz-v1.1.0")
	r.jobs = []daemon.Job{{ID: "1", Kind: "p1-test", State: "running"}}
	r.later()
	r.calls = nil
	if r.update() || !r.up.Holding() {
		t.Fatalf("a newer release is known and only own tests run: holding %v", r.up.Holding())
	}
}

// A package refused earlier is no fault of a project release that is made later: the release is not recorded as failed.
func TestARefusedPackageIsNotBlamedOnALaterProjectRelease(t *testing.T) {
	o := newOrigin(t)
	c := o.clone("xyz-v1.0.0")
	r := newRig(t, c)
	r.began()
	r.placed[c] = "v2"
	r.fail["check"] = "v2 is broken"
	r.later()
	r.update() // the package is refused and recorded
	before := head(t, c)
	o.release("xyz-v1.1.0")
	r.later()
	if r.update() || r.failed() != "" || r.record()["failure"] != nil || head(t, c) != before {
		t.Fatalf("failed file %q, record %v, checkout moved %v", r.failed(), r.record(), head(t, c) != before)
	}
}

// A daemon that ended after moving the release copy and before the swap puts the copy back and moves again.
func TestAMoveCutShortIsUndoneAndTriedAgain(t *testing.T) {
	o := newOrigin(t)
	c := o.clone("xyz-v1.0.0")
	r := newRig(t, c)
	r.began()
	was := head(t, c)
	o.release("xyz-v1.1.0")
	r.up.noteFrom(move{project: r.up.Projects[0], old: was})
	rec := r.up.readRecord()
	rec.UpdatingTo = ptr("xyz-v1.1.0")
	r.up.save(rec)
	git(t, c, "fetch", "-q", "--tags", "origin")
	git(t, c, "checkout", "-q", "-f", "--detach", "xyz-v1.1.0") // the move's first stage, then the process ended
	r.began()                                                   // the service manager starts the old program
	if head(t, c) != was || r.record()["tag"] != "xyz-v1.0.0" || r.record()["updating_to"] != nil {
		t.Fatalf("copy at %s (was %s), record %v", head(t, c), was, r.record())
	}
	r.later()
	r.calls = nil
	r.placed[c] = "v2"
	if !r.update() || !r.called("setup") || r.record()["tag"] != "xyz-v1.1.0" {
		t.Fatalf("the move was not finished: calls %v, record %v", r.calls, r.record())
	}
}

// A job that starts between the hold and the second look at the job service stops the update: nothing is installed beside it.
func TestAJobThatStartedAfterTheHoldMakesTheUpdateWait(t *testing.T) {
	for name, c := range map[string]struct {
		job  daemon.Job
		hold bool
	}{
		"another project's job": {daemon.Job{ID: "9", Kind: "full-suite", State: "running"}, false},
		"one of its own tests":  {daemon.Job{ID: "9", Kind: "p1-test", State: "running"}, true},
	} {
		o := newOrigin(t)
		cp := o.clone("xyz-v1.0.0")
		r := newRig(t, cp)
		r.began()
		o.release("xyz-v1.1.0")
		r.placed[cp] = "v2"
		r.later()
		r.started = map[int][]daemon.Job{2: {c.job}} // the first question finds none, the one after the hold finds a job
		if r.update() || len(r.calls) != 0 || r.up.Holding() != c.hold || head(t, cp) == "" {
			t.Fatalf("%s: calls %v holding %v", name, r.calls, r.up.Holding())
		}
		r.jobs = nil
		if !r.update() {
			t.Fatalf("%s: the update did not run once the job ended: %v", name, r.calls)
		}
	}
}

// A release that passes under a package refused for a passing reason is taken, and the refusal is cleared.
func TestAReleaseThatPassesUnderARefusedPackageIsTakenAndClearsTheRefusal(t *testing.T) {
	o := newOrigin(t)
	c := o.clone("xyz-v1.0.0")
	r := newRig(t, c)
	r.began()
	r.placed[c] = "v2"
	r.fail["check"] = "a blip"
	r.later()
	r.update() // the package is refused
	if r.record()["package_failure"] == nil {
		t.Fatalf("package not refused: %v", r.record())
	}
	delete(r.fail, "check")
	o.release("xyz-v1.1.0")
	r.later()
	if !r.update() || r.record()["tag"] != "xyz-v1.1.0" || r.record()["package"] != "v2" || r.record()["package_failure"] != nil {
		t.Fatalf("the release was not taken: record %v, calls %v", r.record(), r.calls)
	}
}

// A release that fails under a refused package is remembered as that pair: not held for, installed or recorded failed
// again, while a newer release is tried.
func TestAReleaseFailingUnderARefusedPackageIsNotTriedOrHeldForAgain(t *testing.T) {
	o := newOrigin(t)
	c := o.clone("xyz-v1.0.0")
	r := newRig(t, c)
	r.began()
	r.placed[c] = "v2"
	r.fail["check"] = "v2 is broken"
	r.later()
	r.update() // the package is refused
	o.release("xyz-v1.1.0")
	r.later()
	r.update() // xyz-v1.1.0 fails under v2: remembered, not failed
	if r.failed() != "" {
		t.Fatalf("the release is recorded failed: %q", r.failed())
	}
	for i := 0; i < 2; i++ {
		r.later()
		r.jobs = []daemon.Job{{ID: "1", Kind: "p1-test", State: "running"}}
		r.calls = nil
		if r.update() || r.up.Holding() || r.called("check acme/p1") {
			t.Fatalf("look %d: the pair was held for or tried again: holding %v calls %v", i, r.up.Holding(), r.calls)
		}
	}
	o.release("xyz-v1.2.0")
	delete(r.fail, "check")
	r.jobs = nil
	r.later()
	if !r.update() || r.record()["tag"] != "xyz-v1.2.0" {
		t.Fatalf("a newer release was not tried: record %v calls %v", r.record(), r.calls)
	}
}

// movedAndCut makes a cut-short move of the first project: the copy is at the new tag, the record says updating_to and
// the note says where it was.
func movedAndCut(t *testing.T) (r *rig, copy, was string) {
	t.Helper()
	o := newOrigin(t)
	copy = o.clone("xyz-v1.0.0")
	r = newRig(t, copy)
	r.began()
	was = head(t, copy)
	o.release("xyz-v1.1.0")
	r.up.noteFrom(move{project: r.up.Projects[0], old: was})
	rec := r.up.readRecord()
	rec.UpdatingTo = ptr("xyz-v1.1.0")
	r.up.save(rec)
	git(t, copy, "fetch", "-q", "--tags", "origin")
	git(t, copy, "checkout", "-q", "-f", "--detach", "xyz-v1.1.0")
	return r, copy, was
}

// An undo that fails records nothing new as running and keeps the move for the next start.
func TestAFailedUndoKeepsTheMoveForTheNextStart(t *testing.T) {
	r, copy, was := movedAndCut(t)
	lock := filepath.Join(copy, ".git", "index.lock") // left by the git a crash killed
	if err := os.WriteFile(lock, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := r.up.Begin(context.Background()); err == nil {
		t.Fatal("Begin did not say the undo failed")
	}
	if r.record()["updating_to"] != "xyz-v1.1.0" || r.record()["tag"] == "xyz-v1.1.0" {
		t.Fatalf("record %v", r.record())
	}
	if _, err := os.Stat(filepath.Join(r.dir, FromFile)); err != nil {
		t.Fatal("the note was dropped")
	}
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	r.began() // the next start
	if head(t, copy) != was || r.record()["updating_to"] != nil {
		t.Fatalf("the undo was not tried again: copy at %s (was %s), record %v", head(t, copy), was, r.record())
	}
}

// A move that cannot be undone here is let go: a note for a project the file no longer has is dropped with a message,
// and a record with no note whose commit the copy lacks (nothing moved under this program) is refreshed from the copy.
func TestAMoveThatCannotBeUndoneHereIsLetGo(t *testing.T) {
	r, copy, _ := movedAndCut(t)
	if err := os.WriteFile(filepath.Join(r.dir, FromFile), []byte("acme/other "+head(t, copy)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	now := head(t, copy)
	lines := r.said()
	r.began()
	if head(t, copy) != now || r.record()["updating_to"] != nil || !strings.Contains(strings.Join(*lines, "\n"), "no project acme/other") {
		t.Fatalf("a note for an unknown project: record %v, said %v", r.record(), *lines)
	}
	if _, err := os.Stat(filepath.Join(r.dir, FromFile)); err == nil {
		t.Fatal("the note was kept")
	}
	rec := r.up.readRecord()
	rec.UpdatingTo, rec.Commit = ptr("xyz-v1.1.0"), strings.Repeat("a", 40) // a record the earlier daemon left
	r.up.save(rec)
	r.began()
	if head(t, copy) != now || r.record()["updating_to"] != nil || r.record()["commit"] != now || r.record()["tag"] != "xyz-v1.1.0" {
		t.Fatalf("a recorded commit the copy lacks: record %v", r.record())
	}
}

// A failed undo is tried again by the update while the daemon runs, before it looks at anything else.
func TestAFailedUndoIsRetriedWhileTheDaemonRuns(t *testing.T) {
	r, copy, was := movedAndCut(t)
	lock := filepath.Join(copy, ".git", "index.lock")
	if err := os.WriteFile(lock, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := r.up.Begin(context.Background()); err == nil {
		t.Fatal("the undo did not fail")
	}
	r.later()
	if r.update() || r.record()["updating_to"] != "xyz-v1.1.0" || len(r.calls) != 0 {
		t.Fatalf("the update went on past a move it could not undo: record %v calls %v", r.record(), r.calls)
	}
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	lines := r.said()
	r.later()
	swapped := r.update() // the undo is retried, then the same pass moves again
	if !strings.Contains(strings.Join(*lines, "\n"), "back on "+was[:7]) || !swapped || r.record()["tag"] != "xyz-v1.1.0" || r.record()["updating_to"] != nil {
		t.Fatalf("the undo was not retried: said %v, record %v", *lines, r.record())
	}
	if _, err := os.Stat(filepath.Join(r.dir, FromFile)); err == nil {
		t.Fatal("the note was kept")
	}
}

// A loop that holds the guard is never overtaken by the hold: the update sets it only between two starts, and asks the
// job service again after, so the job the loop started is seen and nothing is installed beside it.
func TestTheHoldIsSetOnlyBetweenTwoStartsOfALoop(t *testing.T) {
	o := newOrigin(t)
	c := o.clone("xyz-v1.0.0")
	r := newRig(t, c)
	r.began()
	o.release("xyz-v1.1.0")
	r.placed[c] = "v2"
	r.later()
	release, holding := r.up.Guard()
	if holding {
		t.Fatal("held before any update")
	}
	asked := make(chan struct{}) // closed when the update's first question to the job service is made
	r.mu.Lock()
	r.onAsk = func(n int) {
		if n == 1 {
			close(asked)
		}
	}
	r.mu.Unlock()
	type outcome struct {
		swapped bool
		err     error
	}
	done := make(chan outcome)
	go func() {
		swapped, err := r.up.Update(context.Background(), false) // not r.update: a test's Fatal is for the test's own goroutine
		done <- outcome{swapped, err}
	}()
	<-asked
	// The loop is between its guard and its start. The update is past its first question and must wait for the guard:
	// were it to go on, it would be done within microseconds, so the bound is only how long a wrong run is waited for.
	select {
	case <-done:
		t.Fatal("the update ran through while a loop was between its guard and its start")
	case <-time.After(100 * time.Millisecond):
	}
	r.setJobs([]daemon.Job{{ID: "9", Kind: "p1-test", State: "running"}})
	release()
	out := <-done
	if out.err != nil {
		t.Fatalf("the update failed instead of waiting: %v", out.err)
	}
	if out.swapped || len(r.calls) != 0 {
		t.Fatalf("the update installed beside the started job: calls %v", r.calls)
	}
	if _, holding := r.up.Guard(); !holding {
		t.Fatal("the hold of the daemon's own running test was not kept")
	}
}

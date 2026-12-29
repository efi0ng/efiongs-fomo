package selfupdate

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
)

func (r *rig) failed() string {
	data, _ := os.ReadFile(filepath.Join(r.dir, FailedFile))
	return string(data)
}

// restart is the same daemon started again: a new updater on the same folder and projects.
func (r *rig) restart() {
	r.up = &Updater{Dir: r.dir, Daemon: r.up.Daemon, Program: r.program, Setup: r.up.Setup, Jobs: r, Release: r.release, Git: r.up.Git, Exec: r.exec, Fill: r.fill, Newest: r.up.Newest,
		Now: r.up.Now, Limits: DefaultLimits, Say: func(string) {}, RunningNow: r.up.RunningNow, Projects: r.up.Projects, Kinds: r.up.Kinds}
	r.began()
}

// A tip that landed on the target is moved to, and the running program checks the moved settings: that is all. Nothing is
// installed, the set-up does not run, the program is not replaced and the daemon is not asked to restart.
func TestAMovedTipIsCheckedAndTakenWithNoInstallSetUpSwapOrRestart(t *testing.T) {
	o := newOrigin(t)
	c := o.clone(head(t, o.work))
	r := newRig(t, c)
	r.began()
	tip := o.commit("a landing")
	if r.update() {
		t.Fatal("a move of the project alone swapped the program")
	}
	if got := head(t, c); got != tip {
		t.Fatalf("the copy is at %s, want the target's tip %s", got, tip)
	}
	if got := strings.Join(r.calls, ","); got != "check acme/p1" {
		t.Fatalf("calls %s, want only the check of the moved settings", got)
	}
	if r.programText() != "old program" || r.up.Swapped() || r.swaps != 0 || r.up.Holding() {
		t.Fatalf("program %q swapped %v swaps %d holding %v", r.programText(), r.up.Swapped(), r.swaps, r.up.Holding())
	}
	rec := r.record()
	if rec["commit"] != tip || rec["updated_at"] == nil || rec["updating_to"] != nil || rec["failure"] != nil || rec["package"] != "v1.0.0" {
		t.Fatalf("record %v", rec)
	}
	if _, err := os.Stat(filepath.Join(r.dir, FromFile)); err == nil {
		t.Fatal("the note of where the copy was is kept after the move")
	}
}

// Claim 1: a tip that fails its check is put back and recorded; it is not tried again, also after a restart, until the target
// moves, and then the new tip is.
func TestAFailedTipIsPutBackAndNotRetriedUntilTheTargetMoves(t *testing.T) {
	for _, stage := range []string{"check", "checkout"} {
		t.Run(stage, func(t *testing.T) {
			o := newOrigin(t)
			c := o.clone(head(t, o.work))
			r := newRig(t, c)
			r.began()
			before := head(t, c)
			bad := o.commit("a bad landing")
			lock := filepath.Join(c, ".git", "index.lock") // a git left behind: the checkout cannot be made
			if stage == "check" {
				r.fail["check"] = "the moved settings failed"
			} else if err := os.WriteFile(lock, nil, 0o644); err != nil {
				t.Fatal(err)
			}
			// A copy not put back stays held: no job starts on a tip that failed its check.
			if r.update() || head(t, c) != before && stage == "check" || r.up.Holding() != (stage == "checkout") || r.swaps != 0 {
				t.Fatalf("not back on %s: at %s, holding %v", before, head(t, c), r.up.Holding())
			}
			rec := r.record()
			if stage == "checkout" { // the copy was not put back while the lock held: the move stays recorded until it is
				if rec["updating_to"] != bad {
					t.Fatalf("a failed put-back dropped the record of the move: %v", rec)
				}
				os.Remove(lock)
				r.later()
				r.update()
				rec = r.record()
			}
			os.Remove(lock)
			failure, _ := rec["failure"].(map[string]any)
			if failure["commit"] != bad || failure["back_to"] != before || failure["reason"] == "" || rec["commit"] != before || rec["updating_to"] != nil {
				t.Fatalf("record %v", rec)
			}
			if r.failed() != "acme/p1 "+bad+"\n" {
				t.Fatalf("failed file %q", r.failed())
			}
			for _, restarted := range []bool{false, true} {
				if restarted {
					r.restart()
				}
				r.calls = nil
				r.later()
				if r.update() || len(r.calls) != 0 || head(t, c) != before {
					t.Fatalf("tried again (restarted %v): %v", restarted, r.calls)
				}
			}
			delete(r.fail, "check")
			good := o.commit("a fixed landing")
			r.later()
			if r.update() || head(t, c) != good || !r.called("check acme/p1") || r.record()["commit"] != good || r.record()["failure"] != nil {
				t.Fatalf("the new tip was not taken: at %s, record %v", head(t, c), r.record())
			}
		})
	}
}

// Both looks are made every LookEvery. A merge the daemon settled asks for the projects' look at once and never for the Factory's
// release, and a look that finds nothing newer installs nothing.
func TestTheLooksArePeriodicAndOnlyAMergeTheDaemonSettledLooksAtOnce(t *testing.T) {
	o := newOrigin(t)
	base := head(t, o.work)
	c := o.clone(base)
	r := newRig(t, c)
	r.began()
	r.update() // the looks at the start: nothing newer
	if r.asks != 1 || len(r.calls) != 0 {
		t.Fatalf("asked %d times, calls %v", r.asks, r.calls)
	}
	o.commit("a merge the daemon did not settle")
	if r.update() || head(t, c) != base {
		t.Fatal("looked again at once")
	}
	settled := o.commit("a merge the daemon settled")
	if ok, _ := r.up.Update(t.Context(), true); ok || head(t, c) != settled {
		t.Fatalf("a settled merge did not move the copy: at %s, want %s", head(t, c), settled)
	}
	if r.asks != 1 || r.called("install") {
		t.Fatalf("a settled merge looked for the Factory release (%d asks) or installed: %v", r.asks, r.calls)
	}
	fallback := o.commit("the fallback finds it")
	r.later()
	if r.update() || head(t, c) != fallback || r.asks != 2 || r.called("install") {
		t.Fatalf("the scheduled look: at %s, %d asks, calls %v", head(t, c), r.asks, r.calls)
	}
}

// A release look asked for (a product box runs another release) is made at once, is kept while another loop updates, and
// brings nothing forward after an install that failed or placed nothing new, since each attempt holds the projects. A
// release already found and waiting for jobs to end is installed whatever an asked look would have read.
func TestAnAskedReleaseLookIsKeptUntilServedButNotBroughtForwardAfterAnInstallThatBroughtNothing(t *testing.T) {
	o := newOrigin(t)
	r := newRig(t, o.clone(head(t, o.work)))
	r.began()
	r.update()     // the looks at the start
	r.up.mu.Lock() // another loop is updating
	r.up.LookForRelease()
	r.update()
	r.up.mu.Unlock()
	if r.asks != 1 {
		t.Fatalf("looked beside another loop's update: %d asks", r.asks)
	}
	r.update()
	if r.asks != 2 {
		t.Fatalf("the asked look was lost: %d asks", r.asks)
	}
	r.newest, r.placed[r.release], r.fail["install"] = "v2.0.0", "v2.0.0", "no network"
	r.up.LookForRelease()
	r.update() // found, and the install fails
	r.up.LookForRelease()
	r.update()
	if r.asks != 3 || !r.called("install") || len(r.calls) != 1 {
		t.Fatalf("after a passing failure: %d asks, calls %v", r.asks, r.calls)
	}
	r.later()
	r.update()
	if r.asks != 4 || len(r.calls) != 2 {
		t.Fatalf("the scheduled look: %d asks, calls %v", r.asks, r.calls)
	}
	delete(r.fail, "install")
	r.placed[r.release] = "v1.0.0" // the install places the release that runs, though the look names a newer one
	r.later()
	r.update()
	r.up.LookForRelease()
	r.update()
	if r.asks != 5 || len(r.calls) != 3 {
		t.Fatalf("after an install that placed nothing new: %d asks, calls %v", r.asks, r.calls)
	}
	r.newest, r.placed[r.release], r.jobs = "v3.0.0", "v3.0.0", []daemon.Job{{Kind: "p1-test"}}
	r.later()
	r.update() // found, and waits for the job to end
	r.up.Newest = func(context.Context) (string, error) { return "", errors.New("no network") }
	r.up.LookForRelease()
	r.jobs = nil
	if !r.update() {
		t.Fatalf("an asked look dropped the release that waited: calls %v", r.calls)
	}
}

// Claim 5: a copy follows the target's tip only: a tag, even a newer one, moves nothing.
func TestOnlyTheTargetsTipIsFollowedNeverATag(t *testing.T) {
	o := newOrigin(t)
	base := head(t, o.work)
	c := o.clone(base)
	r := newRig(t, c)
	r.began()
	o.sideTag("xyz-v9.0.0", base) // made after the copy was cloned
	if ok, _ := r.up.Update(t.Context(), true); ok || head(t, c) != base || len(r.calls) != 0 || git(t, c, "tag", "--list") != "" {
		t.Fatalf("the copy moved or fetched a tag: at %s, tags %q, calls %v", head(t, c), git(t, c, "tag", "--list"), r.calls)
	}
}

// A refused Factory release does not stop a project's move: the two are looked at and moved apart.
func TestAFactoryReleaseRefusedEarlierDoesNotStopAProductMove(t *testing.T) {
	o := newOrigin(t)
	c := o.clone(head(t, o.work))
	r := newRig(t, c)
	r.began()
	r.newest, r.placed[r.release] = "v2.0.0", "v2.0.0"
	r.fail["check"] = "v2 is broken"
	r.update() // the Factory release is refused and recorded
	delete(r.fail, "check")
	tip := o.commit("a landing")
	r.later()
	if r.update() || r.failed() != "" || r.record()["failure"] != nil || head(t, c) != tip || r.record()["package_failure"] == nil {
		t.Fatalf("failed file %q, record %v, copy at %s", r.failed(), r.record(), head(t, c))
	}
}

// A newer Factory release goes through the whole order, in order, and ends with the new program in place.
func TestPackageUpdate(t *testing.T) {
	o := newOrigin(t)
	c := o.clone(head(t, o.work))
	r := newRig(t, c)
	r.began()
	before := head(t, c)
	r.newest, r.placed[r.release] = "v2.0.0", "v2.0.0"
	r.later()
	if !r.update() {
		t.Fatal("no swap")
	}
	if got := strings.Join(r.calls, ","); got != "install,fill,check acme/p1,setup" {
		t.Fatalf("order %s", got)
	}
	rec := r.record()
	if rec["commit"] != before || rec["package"] != "v2.0.0" || rec["package_failure"] != nil || r.programText() != "program v2.0.0" || !r.up.Swapped() || r.swaps != 1 || !r.up.Holding() {
		t.Fatalf("record %v, program %q swaps %d", rec, r.programText(), r.swaps)
	}
}

// With nothing newer than the release the daemon runs, a look installs nothing at all.
func TestSamePackageIsNotAnUpdate(t *testing.T) {
	o := newOrigin(t)
	c := o.clone(head(t, o.work))
	r := newRig(t, c)
	r.began()
	r.later()
	if r.update() || len(r.calls) != 0 || r.programText() != "old program" {
		t.Fatalf("an update with nothing new: %v", r.calls)
	}
	r.newest = "v0.9.0" // a host held below the running release is no update either
	r.later()
	if r.update() || len(r.calls) != 0 {
		t.Fatalf("an older release was installed: %v", r.calls)
	}
}

// A check that refuses the new program leaves the program alone: it is never put in place before the check passed.
func TestProgramIsNotReplacedBeforeItsCheckPassed(t *testing.T) {
	o := newOrigin(t)
	c := o.clone(head(t, o.work))
	r := newRig(t, c)
	r.began()
	r.newest, r.placed[r.release] = "v2.0.0", "v2.0.0"
	r.fail["check"] = "refused"
	r.later()
	r.update()
	if r.programText() != "old program" {
		t.Fatalf("program is %q", r.programText())
	}
}

// A cache that is not filled is tried again at the next look and is no refused release.
func TestUnfilledCacheIsTriedAgainAndIsNoFailure(t *testing.T) {
	o := newOrigin(t)
	c := o.clone(head(t, o.work))
	r := newRig(t, c)
	r.began()
	r.newest, r.placed[r.release] = "v2.0.0", "v2.0.0"
	r.fail["fill"] = "no network"
	r.later()
	if r.update() || r.record()["package_failure"] != nil {
		t.Fatalf("recorded as failed: %v", r.record())
	}
	delete(r.fail, "fill")
	r.later()
	if !r.update() || r.programText() != "program v2.0.0" {
		t.Fatal("not tried again")
	}
}

// A new pin with no binary for a tool the running daemon lists (a renamed tool) is refused once: it is recorded, the box
// keeps its release and the next look does not install or fill the cache again.
func TestAPinLackingAListedToolIsRefusedOnceAndNotTriedAgain(t *testing.T) {
	o := newOrigin(t)
	c := o.clone(head(t, o.work))
	r := newRig(t, c)
	r.began()
	r.newest, r.placed[r.release] = "v2.0.0", "v2.0.0"
	r.fail["fill-missing"] = "fomo: no tool old-pass in the pinned suite v2"
	r.later()
	if r.update() || r.programText() != "old program" {
		t.Fatal("not refused and kept")
	}
	if pf, _ := r.record()["package_failure"].(map[string]any); pf["package"] != "v2.0.0" {
		t.Fatalf("record %v", r.record())
	}
	r.calls = nil
	r.later()
	if r.update() || len(r.calls) != 0 {
		t.Fatalf("tried again: %v", r.calls)
	}
}

// A refused Factory release is recorded and not tried again (also after a restart), and a newer one is tried.
func TestFailedPackageIsRememberedAndANewerIsTried(t *testing.T) {
	o := newOrigin(t)
	c := o.clone(head(t, o.work))
	r := newRig(t, c)
	r.began()
	r.newest, r.placed[r.release] = "v2.0.0", "v2.0.0"
	r.fail["setup"] = "the set-up broke"
	r.later()
	if r.update() || r.programText() != "old program" {
		t.Fatal("swapped on a failed set-up")
	}
	pf, _ := r.record()["package_failure"].(map[string]any)
	if pf["package"] != "v2.0.0" || pf["reason"] == "" || r.record()["package"] != "v1.0.0" || r.failed() != "" {
		t.Fatalf("record %v", r.record())
	}
	// The pods the daemon rents take the release it runs, whatever the folder holds.
	if got := (landing.Env{Release: r.release}).DaemonPackage(); got != "v1.0.0" {
		t.Fatalf("pods would take %q while the daemon runs v1.0.0", got)
	}
	for _, restarted := range []bool{false, true} {
		if restarted {
			r.restart()
		}
		r.calls = nil
		r.later()
		if r.update() || len(r.calls) != 0 {
			t.Fatalf("tried the refused release again (restarted %v): %v", restarted, r.calls)
		}
	}
	r.newest, r.placed[r.release] = "v3.0.0", "v3.0.0"
	delete(r.fail, "setup")
	r.later()
	if !r.update() || r.record()["package"] != "v3.0.0" || r.record()["package_failure"] != nil {
		t.Fatalf("newer package: %v", r.record())
	}
	if got := (landing.Env{Release: r.release}).DaemonPackage(); got != "v3.0.0" {
		t.Fatalf("after the swap pods take %q, want v3.0.0", got)
	}
}

// A daemon with a release folder of its own (a central Droplet) puts that folder back when the set-up fails: what runs
// from it next is the release the daemon is on.
func TestAFailedSetUpPutsTheDaemonsOwnReleaseFolderBack(t *testing.T) {
	o := newOrigin(t)
	c := o.clone(head(t, o.work))
	r := newRig(t, c)
	r.began()
	r.newest, r.placed[r.release] = "v2.0.0", "v2.0.0"
	r.fail["setup"] = "the set-up broke"
	r.later()
	if r.update() || placedPackage(r.release) != "v1.0.0" {
		t.Fatalf("after a failed set-up the folder holds %s; calls %v", placedPackage(r.release), r.calls)
	}
}

// Check runs for each project that runs now, and only those: a failing one that does not run cannot refuse the update.
func TestCheckRunsForRunningProjectsOnly(t *testing.T) {
	o := newOrigin(t)
	base := head(t, o.work)
	a, b := o.clone(base), o.clone(base)
	r := newRig(t, a, b)
	r.began()
	r.running = []string{"acme/p1"}
	r.fail["check acme/p2"] = "p2 would not run"
	r.newest, r.placed[r.release] = "v2.0.0", "v2.0.0"
	r.later()
	if !r.update() || r.called("check acme/p2") || !r.called("check acme/p1") {
		t.Fatalf("calls %v", r.calls)
	}
}

func TestAProjectThatRunsNowAndFailsUnderTheNewProgramRefusesIt(t *testing.T) {
	o := newOrigin(t)
	base := head(t, o.work)
	a, b := o.clone(base), o.clone(base)
	r := newRig(t, a, b)
	r.began()
	r.fail["check acme/p2"] = "p2 would not run"
	r.newest, r.placed[r.release] = "v2.0.0", "v2.0.0"
	r.later()
	if r.update() || r.programText() != "old program" {
		t.Fatal("swapped")
	}
	if pf, _ := r.record()["package_failure"].(map[string]any); !strings.Contains(pf["reason"].(string), "acme/p2") {
		t.Fatalf("record %v", r.record())
	}
}

// A caretaker entry that fails its own check, its login or its settings, is said and holds back no update.
func TestACaretakerEntryThatFailsItsCheckDoesNotHoldBackTheUpdate(t *testing.T) {
	o := newOrigin(t)
	base := head(t, o.work)
	a, b := o.clone(base), o.clone(base)
	r := newRig(t, a, b)
	said := r.said()
	r.began()
	r.fail["check acme/p2"], r.exit = "no login", daemon.EntryCheckFailed
	r.newest, r.placed[r.release] = "v2.0.0", "v2.0.0"
	r.later()
	if !r.update() || !strings.Contains(strings.Join(*said, "\n"), "acme/p2, a caretaker entry, failed") {
		t.Fatalf("not updated, or not said: %v", *said)
	}
}

// Only this daemon's own tests run and a newer tip is known: the projects start nothing new until they end, then the move happens.
func TestOwnTestsHoldTheProjectsBackThenTheUpdateRuns(t *testing.T) {
	o := newOrigin(t)
	base := head(t, o.work)
	a, b := o.clone(base), o.clone(base)
	r := newRig(t, a, b)
	r.began()
	tip := o.commit("a newer tip is what holds the projects back")
	r.later()
	r.jobs = []daemon.Job{{ID: "1", Kind: "p2-test", State: "running"}} // a stopped project's test still in its slot
	if r.update() || !r.up.Holding() || len(r.calls) != 0 {
		t.Fatalf("holding %v calls %v", r.up.Holding(), r.calls)
	}
	r.jobs = nil // the test ended; no new look is due, but the held one is looked at once
	r.update()
	if head(t, a) != tip || head(t, b) != tip || r.up.Holding() {
		t.Fatalf("no move after the tests ended: %v", r.calls)
	}
}

// Any other job runs: the update waits and landings go on.
func TestAnotherJobMakesTheUpdateWaitWithoutHolding(t *testing.T) {
	o := newOrigin(t)
	c := o.clone(head(t, o.work))
	r := newRig(t, c)
	r.began()
	o.commit("a landing")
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
	c := o.clone(head(t, o.work))
	r := newRig(t, c)
	r.began()
	tip := o.commit("a landing")
	r.later()
	r.jobsErr = daemon.NoAnswer{Reason: "no answer"}
	if r.update() || r.up.Holding() || len(r.calls) != 0 {
		t.Fatalf("holding %v calls %v", r.up.Holding(), r.calls)
	}
	r.jobsErr = nil
	r.update()
	if head(t, c) != tip {
		t.Fatal("did not move once the service answered")
	}
}

// After a failure the projects go on: nothing stays held.
func TestFailedUpdateReleasesTheHold(t *testing.T) {
	o := newOrigin(t)
	c := o.clone(head(t, o.work))
	r := newRig(t, c)
	r.began()
	o.commit("a landing")
	r.fail["check"] = "no"
	r.later()
	r.update()
	if r.up.Holding() {
		t.Fatal("still holding")
	}
}

// tools.json names commits where it once named tags; the package fields stay.
func TestToolsJSONKeepsItsFields(t *testing.T) {
	o := newOrigin(t)
	c := o.clone(head(t, o.work))
	r := newRig(t, c)
	r.began()
	rec := r.record()
	for _, key := range []string{"commit", "updated_at", "updating_to", "failure", "package", "package_failure"} {
		if _, ok := rec[key]; !ok {
			t.Fatalf("key %s missing from %v", key, rec)
		}
	}
	if rec["commit"] != head(t, c) || rec["updated_at"] != nil || rec["package"] != "v1.0.0" || len(rec) != 6 {
		t.Fatalf("record %v", rec)
	}
	r.up.Begin(t.Context()) // a restart of the same code keeps the failure and the time of the update
	if r.record()["commit"] != head(t, c) {
		t.Fatal("commit lost")
	}
}

func TestBeginKeepsFailureAndUpdateTimeOfTheSameCode(t *testing.T) {
	o := newOrigin(t)
	c := o.clone(head(t, o.work))
	r := newRig(t, c)
	old := `{"commit":"` + head(t, c) + `","updated_at":"2026-12-18T10:00:00+00:00","updating_to":"` + strings.Repeat("b", 40) + `","failure":{"commit":"` + strings.Repeat("a", 40) + `","back_to":null,"at":"x","reason":"y"},"package":"v0","package_failure":null}`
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
	base := head(t, o.work)
	a, b := o.clone(base), o.clone(base)
	r := newRig(t, a, b)
	r.began()
	r.update() // the look at the start
	r.later()
	r.calls = nil
	r.jobs = []daemon.Job{{ID: "1", Kind: "p1-test", State: "running"}}
	if r.update() || r.up.Holding() || len(r.calls) != 0 {
		t.Fatalf("nothing newer exists, yet holding %v (calls %v)", r.up.Holding(), r.calls)
	}
	tip := o.commit("a landing")
	r.later()
	if r.update() || !r.up.Holding() {
		t.Fatalf("a newer tip is known and only own tests run: holding %v", r.up.Holding())
	}
	// The tip is no longer one to move to (here it failed elsewhere): the refreshed look must free the projects.
	for _, p := range r.up.Projects {
		if err := r.up.addFailed(p.Repo, tip); err != nil {
			t.Fatal(err)
		}
	}
	r.later()
	if r.update() || r.up.Holding() {
		t.Fatalf("the pending tip is gone, yet the projects stay held")
	}
}

// movedAndCut makes a cut-short move of the first project: the copy is at the new tip, the record says updating_to and
// the note says where it was.
func movedAndCut(t *testing.T) (r *rig, copy, was, tip string) {
	t.Helper()
	o := newOrigin(t)
	copy = o.clone(head(t, o.work))
	r = newRig(t, copy)
	r.began()
	was = head(t, copy)
	tip = o.commit("a landing")
	r.up.noteFrom(move{project: r.up.Projects[0], old: was, tip: tip})
	rec := r.up.readRecord()
	rec.UpdatingTo = ptr(tip)
	r.up.save(rec)
	git(t, copy, "fetch", "-q", "origin")
	git(t, copy, "checkout", "-q", "-f", "--detach", tip) // the move's first stage, then the process ended
	return r, copy, was, tip
}

// Claim 4: a daemon that ended after moving the copy puts it back from the note and the record, which name commits, and moves again.
func TestAMoveCutShortIsUndoneAndTriedAgain(t *testing.T) {
	r, c, was, tip := movedAndCut(t)
	if r.record()["updating_to"] != tip {
		t.Fatalf("the record names %v, want the commit %s", r.record()["updating_to"], tip)
	}
	r.began() // the service manager starts the old program
	if head(t, c) != was || r.record()["commit"] != was || r.record()["updating_to"] != nil {
		t.Fatalf("copy at %s (was %s), record %v", head(t, c), was, r.record())
	}
	r.later()
	r.calls = nil
	if r.update() || head(t, c) != tip || !r.called("check acme/p1") || r.called("setup") || r.record()["commit"] != tip {
		t.Fatalf("the move was not finished: calls %v, record %v", r.calls, r.record())
	}
}

// A job that starts between the hold and the second look at the job service stops the update: nothing is moved beside it.
func TestAJobThatStartedAfterTheHoldMakesTheUpdateWait(t *testing.T) {
	for name, c := range map[string]struct {
		job  daemon.Job
		hold bool
	}{
		"another project's job": {daemon.Job{ID: "9", Kind: "full-suite", State: "running"}, false},
		"one of its own tests":  {daemon.Job{ID: "9", Kind: "p1-test", State: "running"}, true},
	} {
		o := newOrigin(t)
		base := head(t, o.work)
		cp := o.clone(base)
		r := newRig(t, cp)
		r.began()
		tip := o.commit("a landing")
		r.later()
		r.started = map[int][]daemon.Job{2: {c.job}} // the first question finds none, the one after the hold finds a job
		if r.update() || len(r.calls) != 0 || r.up.Holding() != c.hold || head(t, cp) != base {
			t.Fatalf("%s: calls %v holding %v", name, r.calls, r.up.Holding())
		}
		r.jobs = nil
		r.update()
		if head(t, cp) != tip {
			t.Fatalf("%s: the move did not run once the job ended: %v", name, r.calls)
		}
	}
}

// An undo that fails records nothing new as running and keeps the move for the next start.
func TestAFailedUndoKeepsTheMoveForTheNextStart(t *testing.T) {
	r, copy, was, tip := movedAndCut(t)
	lock := filepath.Join(copy, ".git", "index.lock") // left by the git a crash killed
	if err := os.WriteFile(lock, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := r.up.Begin(context.Background()); err == nil {
		t.Fatal("Begin did not say the undo failed")
	}
	if r.record()["updating_to"] != tip || r.record()["commit"] == tip {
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
	r, copy, _, tip := movedAndCut(t)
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
	rec.UpdatingTo, rec.Commit = ptr(tip), strings.Repeat("a", 40) // a record the earlier daemon left
	r.up.save(rec)
	r.began()
	if head(t, copy) != now || r.record()["updating_to"] != nil || r.record()["commit"] != now {
		t.Fatalf("a recorded commit the copy lacks: record %v", r.record())
	}
}

// A failed undo is tried again by the update while the daemon runs, before it looks at anything else.
func TestAFailedUndoIsRetriedWhileTheDaemonRuns(t *testing.T) {
	r, copy, was, tip := movedAndCut(t)
	lock := filepath.Join(copy, ".git", "index.lock")
	if err := os.WriteFile(lock, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := r.up.Begin(context.Background()); err == nil {
		t.Fatal("the undo did not fail")
	}
	r.later()
	if r.update() || r.record()["updating_to"] != tip || len(r.calls) != 0 {
		t.Fatalf("the update went on past a move it could not undo: record %v calls %v", r.record(), r.calls)
	}
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	r.setJobs([]daemon.Job{{ID: "9", Kind: "full-suite", State: "running"}})
	r.later()
	if r.update() || head(t, copy) != tip || r.record()["updating_to"] != tip {
		t.Fatalf("the undo checked the old commit out underneath a running job: copy at %s, record %v", head(t, copy), r.record())
	}
	r.setJobs(nil)
	lines := r.said()
	r.later()
	r.update() // the undo is retried, then the same pass moves again
	if !strings.Contains(strings.Join(*lines, "\n"), "back on "+was[:7]) || head(t, copy) != tip || r.record()["commit"] != tip || r.record()["updating_to"] != nil {
		t.Fatalf("the undo was not retried: said %v, record %v", *lines, r.record())
	}
	if _, err := os.Stat(filepath.Join(r.dir, FromFile)); err == nil {
		t.Fatal("the note was kept")
	}
}

// A loop that holds the guard is never overtaken by the hold: the update sets it only between two starts, and asks the
// job service again after, so the job the loop started is seen and nothing is moved beside it.
func TestTheHoldIsSetOnlyBetweenTwoStartsOfALoop(t *testing.T) {
	o := newOrigin(t)
	base := head(t, o.work)
	c := o.clone(base)
	r := newRig(t, c)
	r.began()
	o.commit("a landing")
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
	if out.swapped || len(r.calls) != 0 || head(t, c) != base {
		t.Fatalf("the update moved the copy beside the started job: calls %v", r.calls)
	}
	if _, holding := r.up.Guard(); !holding {
		t.Fatal("the hold of the daemon's own running test was not kept")
	}
}

// A copy left on a tip that failed its check (the put-back failed) moves nothing else and keeps the projects held; a move
// whose record or note cannot be written touches no copy at all. After a restart the first copy is put back from its note.
func TestACopyLeftOnAFailedTipStopsEveryOtherMoveAndAnUnrecordedMoveTouchesNoCopy(t *testing.T) {
	o := newOrigin(t)
	base := head(t, o.work)
	a, b := o.clone(base), o.clone(base)
	r := newRig(t, a, b)
	r.began()
	bad := o.commit("a bad landing")
	r.fail["check acme/p1"] = "the moved settings failed"
	blocked := true
	r.up.Git = func(ctx context.Context, dir string, args ...string) (int, string) {
		if blocked && dir == a && len(args) > 0 && args[len(args)-1] == base {
			return 1, "the old commit cannot be checked out"
		}
		return landing.ExecGit(ctx, dir, args...)
	}
	r.update()
	if head(t, a) != bad || head(t, b) != base || !r.up.Holding() || r.record()["updating_to"] != bad {
		t.Fatalf("p1 at %s, p2 at %s (was %s), holding %v, record %v", head(t, a), head(t, b), base, r.up.Holding(), r.record())
	}
	blocked = false
	r.restart()
	if head(t, a) != base || r.record()["updating_to"] != nil {
		t.Fatalf("the restart left p1 at %s, record %v", head(t, a), r.record())
	}

	c := newOrigin(t)
	was := head(t, c.work)
	copy := c.clone(was)
	r = newRig(t, copy)
	r.began()
	c.commit("a landing")
	if err := os.Remove(filepath.Join(r.dir, ToolsFile)); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(r.dir, ToolsFile), 0o755); err != nil { // the journal cannot be written
		t.Fatal(err)
	}
	r.later()
	r.update()
	if head(t, copy) != was || r.called("check acme/p1") {
		t.Fatalf("a move with no journal touched the copy: at %s (was %s), calls %v", head(t, copy), was, r.calls)
	}
}

// A restart with a job still running (it survived the daemon) does not change the copy under it; the update puts the copy back once no job runs.
func TestAStartWithAJobRunningLeavesTheCutMoveToTheUpdate(t *testing.T) {
	r, copy, was, tip := movedAndCut(t)
	r.jobs = []daemon.Job{{ID: "1", Kind: "full-suite", State: "running"}}
	if err := r.up.Begin(context.Background()); err == nil || head(t, copy) != tip || r.record()["updating_to"] != tip {
		t.Fatalf("a running job: Begin %v, copy at %s, record %v", err, head(t, copy), r.record())
	}
	r.jobs = nil
	r.later()
	r.update()
	if !r.called("check acme/p1") || head(t, copy) != tip || r.record()["updating_to"] != nil || r.record()["commit"] == was {
		t.Fatalf("the update did not undo and then redo the move: copy at %s (was %s), record %v", head(t, copy), was, r.record())
	}
}

// A release whose install into the release folder fails changes neither the folder nor the daemon's program: no set-up
// runs, nothing is recorded against the release, and it is tried again at the next look.
func TestAFailedInstallLeavesTheReleaseFolderAndTheProgramAsTheyWere(t *testing.T) {
	o := newOrigin(t)
	c := o.clone(head(t, o.work))
	r := newRig(t, c)
	r.began()
	r.newest, r.placed[r.release] = "v2.0.0", "v2.0.0"
	r.fail["install"] = "the install failed"
	r.later()
	if r.update() || r.swaps != 0 || r.programText() != "old program" || r.up.Holding() {
		t.Fatalf("after a failed install: swaps %d, program %q, holding %v", r.swaps, r.programText(), r.up.Holding())
	}
	if got := placedPackage(r.release); got != "v1.0.0" || r.called("setup") || r.record()["package_failure"] != nil {
		t.Fatalf("the folder holds %q, calls %v, record %v", got, r.calls, r.record())
	}
	if _, err := os.Stat(filepath.Join(r.release, ".fomo"+toolsUndo)); err == nil {
		t.Fatal("the kept copy of the tooling was left behind")
	}
	delete(r.fail, "install")
	r.fail["install-late"] = "the launcher could not be placed"
	r.later()
	if r.update() || placedPackage(r.release) != "v1.0.0" {
		t.Fatalf("an install that failed after its swap left %q", placedPackage(r.release))
	}
	delete(r.fail, "install-late")
	r.later()
	if !r.update() || r.programText() != "program v2.0.0" {
		t.Fatalf("not tried again: %v", r.calls)
	}
}

// The pods the daemon rents take the release its note names, so a note that cannot be written stops the swap.
func TestAReleaseIsNotSwappedInWhenTheRunningNoteCannotBeWritten(t *testing.T) {
	o := newOrigin(t)
	c := o.clone(head(t, o.work))
	r := newRig(t, c)
	r.began()
	if err := os.Remove(filepath.Join(r.release, ".fomo.running")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(r.release, ".fomo.running"), 0o755); err != nil {
		t.Fatal(err)
	}
	r.newest, r.placed[r.release] = "v2.0.0", "v2.0.0"
	r.later()
	if r.update() || r.swaps != 0 || r.programText() != "old program" {
		t.Fatalf("the program was replaced with its note unwritten: swaps %d, program %q", r.swaps, r.programText())
	}
}

// The install runs in the release folder alone: a project's copy is only read, so nothing of the
// release is put in it and no program of it is run.
func TestAReleaseFolderIsTheOnlyPlaceTheReleaseIsInstalled(t *testing.T) {
	o := newOrigin(t)
	c := o.clone(head(t, o.work))
	r := newRig(t, c)
	release := r.release
	var installed []string
	exec := r.up.Exec
	r.up.Exec = func(ctx context.Context, dir string, argv ...string) (int, string) {
		if len(argv) > 2 && argv[1] == "fomo-agents" {
			installed = append(installed, dir)
		}
		return exec(ctx, dir, argv...)
	}
	r.began()
	r.newest, r.placed[release] = "v2.0.0", "v2.0.0"
	r.later()
	if !r.update() || r.record()["package"] != "v2.0.0" || len(installed) != 1 || installed[0] != release {
		t.Fatalf("installed in %v, record %v", installed, r.record())
	}
	if _, err := os.Stat(filepath.Join(c, ".fomo.running")); err == nil {
		t.Error("the release the daemon runs was noted in a project's copy")
	}
}

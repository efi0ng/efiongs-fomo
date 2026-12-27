package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
)

var (
	head7 = sha('a')
	job7  = "pr-test-" + sha('a') + "-1"
)

// start puts one approved pull request through its first pass: the test is started.
func (r *rig) start() {
	r.t.Helper()
	r.gh.open = []githubapp.Pull{approved(7, head7)}
	r.mustPass()
	if len(r.jobs.started) != 1 {
		r.t.Fatalf("started %v, want one job", r.jobs.started)
	}
}

func TestAnApprovedPullRequestIsTestedMergedAndSettled(t *testing.T) {
	r := newRig(t)
	r.start()

	// The slot's order left its marks: the request file, the pending status naming the base, the job.
	request, ok, err := landing.ReadRequest(r.dir)
	if err != nil || !ok || request.Job != job7 || request.Head != head7 || request.Base != sha('b') || request.Plan != "plan-7" || request.Try != 1 || request.PR != 7 {
		t.Fatalf("request %+v ok %v err %v", request, ok, err)
	}
	raw, _ := os.ReadFile(filepath.Join(r.dir, "landing.json"))
	var fields map[string]any
	_ = json.Unmarshal(raw, &fields)
	if fields["kind"] != "pod" || fields["started"] == "" || fields["accept_flaky"] != false {
		t.Fatalf("landing.json lacks the fields the monitor reads: %s", raw)
	}
	if got := r.gh.of(head7); len(got) != 1 || got[0] != "pending: Testing on bbbbbbbb (try 1)" {
		t.Fatalf("statuses %v", got)
	}
	if url := r.gh.statuses[head7][0].TargetURL; url != "https://github.com/acme/widgets/commit/"+sha('b') {
		t.Fatalf("the pending status links %q", url)
	}

	r.mustPass() // the job still runs: nothing new
	if len(r.jobs.started) != 1 || !r.exists("landing.json") {
		t.Fatalf("a running test was disturbed: started %v", r.jobs.started)
	}

	r.jobs.end(job7, 0)
	r.result(job7, counted(head7, sha('b')))
	r.mustPass()
	if got := r.gh.of(head7)[0]; got != "success: Tests passed on "+sha('b') {
		t.Fatalf("status %q", got)
	}
	if r.gh.count(7, "<!-- "+headMark+": "+job7+" -->") != 1 || r.gh.count(7, "**Tests passed**") != 1 {
		t.Fatalf("comments %+v", r.gh.comments[7])
	}
	if got := r.gh.statuses[head7][0].TargetURL; !strings.Contains(got, "#c1") {
		t.Fatalf("the status does not link the comment: %q", got)
	}
	if r.exists("landing.json") {
		t.Fatal("the note of a posted result stays")
	}

	// GitHub merges it: the next pass settles it with a release, the one after leaves it.
	r.gh.open, r.gh.merged = nil, []githubapp.Pull{mergedAs(7, head7, sha('c'), t0)}
	r.mustPass()
	r.mustPass()
	if len(r.asked) != 1 || r.asked[0] != sha('c') {
		t.Fatalf("release asked for %v", r.asked)
	}
	if r.gh.count(7, "**Landed**") != 1 || r.gh.count(7, "- Released as `v1.1.0`") != 1 || r.gh.count(7, "<!-- "+resultTag+": ") != 2 {
		t.Fatalf("comments %+v", r.gh.comments[7])
	}
}

func TestASuccessNeedsACountedResultOfThisHeadAndBaseWithTheJobsExitCode(t *testing.T) {
	cases := []struct {
		name    string
		jobExit int
		doc     func(map[string]any)
		file    bool
		want    string
	}{
		{"a counted result", 0, func(map[string]any) {}, true, "success"},
		{"another head's result", 0, func(d map[string]any) { d["branch_head"] = sha('x') }, true, "error"},
		{"another base's result", 0, func(d map[string]any) { d["base"] = sha('x') }, true, "error"},
		{"an exit code that is not the job's", 1, func(map[string]any) {}, true, "error"},
		{"a result that was not read", 0, func(d map[string]any) { d["result_read"] = false }, true, "error"},
		{"a pass with no tree", 0, func(d map[string]any) { delete(d, "tree") }, true, "error"},
		{"no result file", 0, func(map[string]any) {}, false, "error"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t)
			r.start()
			r.jobs.end(job7, c.jobExit)
			doc := counted(head7, sha('b'))
			c.doc(doc)
			if c.file {
				r.result(job7, doc)
			}
			r.mustPass()
			if got := r.gh.statuses[head7][0].State; got != c.want {
				t.Fatalf("status %v", r.gh.of(head7))
			}
		})
	}
	t.Run("a job that was killed", func(t *testing.T) {
		r := newRig(t)
		r.start()
		r.jobs.jobs[job7] = Job{ID: job7, Kind: jobKind, State: "killed", Error: "over its time limit"}
		r.mustPass()
		if got := r.gh.of(head7)[0]; got != "error: The test job killed: over its time limit" {
			t.Fatalf("status %q", got)
		}
	})
}

func TestARestartAtAnyPointOfTheSlotStartsNoSecondTestAndLosesNoResult(t *testing.T) {
	pending := func(r *rig) (n int) {
		for _, s := range r.gh.statuses[head7] {
			if s.State == "pending" {
				n++
			}
		}
		return n
	}
	t.Run("after the request file, before the pending status", func(t *testing.T) {
		r := newRig(t)
		r.gh.open = []githubapp.Pull{approved(7, head7)}
		r.gh.fail["PostStatus:pending"] = errCrash
		if err := r.pass(); !errors.Is(err, errCrash) || !r.exists("landing.json") {
			t.Fatalf("pass %v", err)
		}
		r.restart()
		r.mustPass() // the request names a job nobody started: it goes
		r.mustPass()
		if len(r.jobs.started) != 1 || pending(r) != 1 {
			t.Fatalf("started %v, statuses %v", r.jobs.started, r.gh.of(head7))
		}
	})
	t.Run("after the pending status, before the job", func(t *testing.T) {
		r := newRig(t)
		r.gh.open = []githubapp.Pull{approved(7, head7)}
		r.jobs.startErr = errCrash
		if err := r.pass(); !errors.Is(err, errCrash) {
			t.Fatalf("pass %v", err)
		}
		r.restart()
		r.jobs.startErr = nil
		r.mustPass() // the box has no record of the job: the try is waited for, not lost
		if got := r.gh.of(head7); len(got) != 1 || !r.exists("landing.json") || len(r.jobs.started) != 0 {
			t.Fatalf("statuses %v started %v", got, r.jobs.started)
		}
		r.now = r.now.Add(lastWait)
		r.mustPass()
		r.mustPass()
		if len(r.jobs.started) != 1 || r.jobs.started[0] != job7+"-w1" || pending(r) != 1 {
			t.Fatalf("started %v, statuses %v", r.jobs.started, r.gh.of(head7))
		}
	})
	t.Run("when the status read lags behind the post", func(t *testing.T) {
		r := newRig(t)
		r.start()
		posted := r.gh.statuses[head7]
		r.gh.statuses[head7] = nil
		r.mustPass()
		if !r.exists("landing.json") {
			t.Fatal("a job the service knows lost its request when the status read lagged")
		}
		r.gh.statuses[head7] = posted
		r.mustPass()
		if len(r.jobs.started) != 1 || !r.exists("landing.json") || pending(r) != 1 {
			t.Fatalf("started %v, statuses %v", r.jobs.started, r.gh.of(head7))
		}
	})
	t.Run("while the job runs", func(t *testing.T) {
		r := newRig(t)
		r.start()
		r.restart()
		r.mustPass()
		r.mustPass()
		if len(r.jobs.started) != 1 || !r.exists("landing.json") || pending(r) != 1 {
			t.Fatalf("started %v, statuses %v", r.jobs.started, r.gh.of(head7))
		}
	})
	t.Run("with no request file, from the pending status", func(t *testing.T) {
		r := newRig(t)
		r.start()
		if err := os.Remove(filepath.Join(r.dir, "landing.json")); err != nil {
			t.Fatal(err)
		}
		r.restart()
		r.mustPass()
		request, ok, err := landing.ReadRequest(r.dir)
		if err != nil || !ok || request.Job != job7 || request.Base != sha('b') || len(r.jobs.started) != 1 {
			t.Fatalf("request %+v ok %v err %v started %v", request, ok, err, r.jobs.started)
		}
		r.jobs.end(job7, 0)
		r.result(job7, counted(head7, sha('b')))
		r.mustPass()
		if got := r.gh.of(head7)[0]; got != "success: Tests passed on "+sha('b') {
			t.Fatalf("the recovered test lost its result: %v", r.gh.of(head7))
		}
	})
	t.Run("after the comment, before the status", func(t *testing.T) {
		r := newRig(t)
		r.start()
		r.jobs.end(job7, 0)
		r.result(job7, counted(head7, sha('b')))
		r.gh.fail["PostStatus:success"] = errCrash
		if err := r.pass(); !errors.Is(err, errCrash) || !r.exists("landing.json") {
			t.Fatalf("pass %v", err)
		}
		r.restart()
		r.mustPass()
		if r.gh.count(7, "<!-- "+headMark) != 1 || r.gh.statuses[head7][0].State != "success" || r.exists("landing.json") {
			t.Fatalf("comments %d statuses %v", len(r.gh.comments[7]), r.gh.of(head7))
		}
	})
	t.Run("after the status, before the files go", func(t *testing.T) {
		r := newRig(t)
		r.start()
		request, _ := os.ReadFile(filepath.Join(r.dir, "landing.json"))
		r.jobs.end(job7, 0)
		r.result(job7, counted(head7, sha('b')))
		r.mustPass()
		write(t, filepath.Join(r.dir, "landing.json"), string(request))
		r.restart()
		r.mustPass()
		if r.exists("landing.json") || len(r.gh.statuses[head7]) != 2 || len(r.jobs.started) != 1 || len(r.gh.comments[7]) != 1 {
			t.Fatalf("statuses %v started %v", r.gh.of(head7), r.jobs.started)
		}
	})
}

func TestAResultsFilesGoOnlyAfterItsCommentAndItsStatus(t *testing.T) {
	for _, op := range []string{"PostComment", "PostStatus:success"} {
		t.Run("failing "+op, func(t *testing.T) {
			r := newRig(t)
			r.start()
			r.jobs.end(job7, 0)
			r.result(job7, counted(head7, sha('b')))
			r.gh.fail[op] = errCrash
			if err := r.pass(); !errors.Is(err, errCrash) {
				t.Fatalf("pass %v", err)
			}
			if !r.exists("landing.json") {
				t.Fatalf("the slot's note went before %s was posted", op)
			}
			r.mustPass()
			if r.exists("landing.json") || r.gh.statuses[head7][0].State != "success" {
				t.Fatalf("statuses %v", r.gh.of(head7))
			}
		})
	}
}

func TestAPendingStatusMustNameItsBaseByItsOwnLink(t *testing.T) {
	r := newRig(t)
	r.start()
	r.loop.Hooks.Release = nil
	s := &r.gh.statuses[head7][0]
	s.TargetURL = "https://github.com/other/repo/commit/" + sha('b')
	os.Remove(filepath.Join(r.dir, "landing.json"))
	if err := r.pass(); err == nil || !strings.Contains(err.Error(), "does not name its base and try") {
		t.Fatalf("pass %v", err)
	}
}

func TestStopCollectsTheRunningTestAndStartsNothing(t *testing.T) {
	t.Run("an ended test is collected", func(t *testing.T) {
		r := newRig(t)
		r.start()
		r.jobs.end(job7, 0)
		r.result(job7, counted(head7, sha('b')))
		r.gh.open = append(r.gh.open, approved(8, sha('d')))                // another one waits
		r.gh.merged = []githubapp.Pull{mergedAs(9, sha('f'), sha('c'), t0)} // and a merge to settle
		sweeps := 0
		r.loop.Hooks.Sweeps = func(context.Context) (string, error) { sweeps++; return "", nil }
		r.stop = true
		r.mustPass()
		if r.gh.statuses[head7][0].State != "success" || r.exists("landing.json") || len(r.jobs.started) != 1 || len(r.asked) != 0 || sweeps != 0 {
			t.Fatalf("statuses %v started %v", r.gh.of(head7), r.jobs.started)
		}
	})
	t.Run("a running test keeps its request", func(t *testing.T) {
		r := newRig(t)
		r.start()
		r.stop = true
		r.mustPass()
		if !r.exists("landing.json") || len(r.gh.statuses[head7]) != 1 {
			t.Fatalf("statuses %v", r.gh.of(head7))
		}
	})
	t.Run("an empty slot starts nothing", func(t *testing.T) {
		r := newRig(t)
		r.gh.open = []githubapp.Pull{approved(7, head7)}
		r.stop = true
		r.mustPass()
		if len(r.jobs.started) != 0 || r.exists("landing.json") || len(r.gh.statuses[head7]) != 0 {
			t.Fatalf("started %v", r.jobs.started)
		}
	})
	t.Run("the loop waits for the test, collects it and ends", func(t *testing.T) {
		r := newRig(t)
		r.start()
		r.stop = true
		naps := 0
		r.loop.Sleep = func(context.Context, time.Duration) {
			if naps++; naps == 3 {
				r.jobs.end(job7, 0)
				r.result(job7, counted(head7, sha('b')))
			}
		}
		r.loop.Run(context.Background(), false)
		if r.gh.statuses[head7][0].State != "success" || r.exists("landing.json") {
			t.Fatalf("statuses %v", r.gh.of(head7))
		}
	})
}

func TestAHungCallIsCutAtTheLimit(t *testing.T) {
	r := newRig(t)
	r.gh.hang = true
	r.loop.gh = limited{r.gh, 20 * time.Millisecond}
	began := time.Now()
	err := r.pass()
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(began) > 5*time.Second {
		t.Fatalf("pass %v after %v", err, time.Since(began))
	}
	if CallLimit != 30*time.Second {
		t.Fatalf("the limit is %v", CallLimit)
	}
}

func TestABoxWithoutAVerifiedKeyTestsNothing(t *testing.T) {
	r := newRig(t)
	r.settings.DeployKeyProof = filepath.Join(r.dir, "no-proof")
	r.restart()
	r.loop.Box = nil // only a test beside the daemon needs the daemon's own key
	r.gh.open = []githubapp.Pull{approved(7, head7)}
	r.mustPass()
	if len(r.jobs.started) != 0 || r.exists("landing.json") || len(r.gh.statuses[head7]) != 0 || len(r.said) != 1 || r.said[0] != WaitingForKey {
		t.Fatalf("started %v said %v", r.jobs.started, r.said)
	}
}

func TestAJobThatCannotStartIsAStoppedTest(t *testing.T) {
	r := newRig(t)
	r.jobs.startErr = Refused{"no such kind"}
	r.gh.open = []githubapp.Pull{approved(7, head7)}
	r.mustPass()
	if got := r.gh.of(head7); got[0] != "error: The job did not start: no such kind" || r.exists("landing.json") {
		t.Fatalf("statuses %v", got)
	}
	r.jobs.startErr = NoAnswer{"timed out"}
	r.gh.statuses[head7] = nil
	r.mustPass()
	if !r.exists("landing.json") || r.gh.of(head7)[0] != "pending: Testing on bbbbbbbb (try 1)" || !strings.Contains(strings.Join(r.said, "\n"), "No answer starting") {
		t.Fatalf("statuses %v said %v", r.gh.of(head7), r.said)
	}
}

func TestAHeldBackPullRequestIsToldItsReasonOnce(t *testing.T) {
	r := newRig(t)
	draft := approved(7, head7)
	draft.Draft = true
	r.gh.open = []githubapp.Pull{draft}
	r.mustPass()
	r.mustPass()
	if r.gh.count(7, "Waiting: the PR is a draft.") != 1 || len(r.jobs.started) != 0 {
		t.Fatalf("comments %+v", r.gh.comments[7])
	}
}

func TestHeldBackReasonsAreSaidInTheOrderTheyWereMet(t *testing.T) {
	r := newRig(t)
	noAuto := approved(5, sha('5'))
	noAuto.AutoMerge = nil
	draft9, draft2 := approved(9, sha('9')), approved(2, sha('2'))
	draft9.Draft, draft2.Draft = true, true
	// The ones the queue refuses come first, in the order GitHub listed the pull requests; the ones it holds after.
	r.gh.open = []githubapp.Pull{noAuto, draft9, draft2}
	r.mustPass()
	if got := fmt.Sprint(r.gh.posted); got != "[9 2 5]" {
		t.Fatalf("said in the order %s, want [9 2 5]", got)
	}
}

func TestARefusedUpdateIsAStatusAndAComment(t *testing.T) {
	r := newRig(t)
	pr := approved(7, head7)
	r.gh.open = []githubapp.Pull{pr}
	r.gh.behind = true
	r.gh.statuses[head7] = []githubapp.Status{{ID: 3, State: "success", Context: landing.StatusContext, Description: landing.PassedText(sha('0')), CreatedAt: t0.Add(-time.Hour), Creator: bot}}
	r.gh.updateErr = &githubapp.APIError{Message: "merge conflict", Status: 409}
	no := false
	r.gh.mergeable = &no
	r.mustPass()
	if len(r.gh.updates) != 1 || r.gh.of(head7)[0] != "failure: Merge conflict" || r.gh.count(7, "Not landed (merge_conflict)") != 1 ||
		r.gh.count(7, "<!-- "+headMark+": update-"+head7+"-3 -->") != 1 {
		t.Fatalf("statuses %v comments %+v", r.gh.of(head7), r.gh.comments[7])
	}
}

// The request file's time is written as Python's isoformat wrote it: six digits of fraction when there is one, none otherwise.
func TestTheRequestFilesTimeIsPythonsIsoformat(t *testing.T) {
	for at, want := range map[time.Time]string{
		t0:                                    "2026-12-19T10:00:00+00:00",
		t0.Add(500 * time.Millisecond):        "2026-12-19T10:00:00.500000+00:00",
		t0.Add(time.Microsecond):              "2026-12-19T10:00:00.000001+00:00",
		t0.Add(123456*time.Microsecond + 789): "2026-12-19T10:00:00.123456+00:00",
	} {
		r := newRig(t)
		r.loop.Now = func() time.Time { return at }
		r.gh.open = []githubapp.Pull{approved(7, head7)}
		r.mustPass()
		raw, _ := os.ReadFile(filepath.Join(r.dir, "landing.json"))
		var fields map[string]any
		_ = json.Unmarshal(raw, &fields)
		if fields["started"] != want {
			t.Errorf("started %v, want %s", fields["started"], want)
		}
	}
}

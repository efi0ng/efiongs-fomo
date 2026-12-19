package reviewdesk

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
)

// one is a world with one repository and one open pull request on wip/<plan> at head 'a', and its request.
func one(t *testing.T) (*world, *hub) {
	w := newWorld(t, "acme/widgets")
	h := w.hubs[0]
	h.open(7, plan, head('a'))
	h.request(session, plan, head('a'))
	return w, h
}

func jobFor(c byte) string { return "review-" + head(c) }

// Claim 1: the job is asked for only after the started note is on the pull request as read back; a note that cannot be
// posted, or is not there when read, starts nothing (a review paid for twice is the cost).
func TestAJobStartsOnlyAfterItsStartedNoteIsReadBack(t *testing.T) {
	w, h := one(t)
	seen := -1
	w.jobs.onStart = func(string) { seen = h.started() }
	w.pass()
	if got := w.startedJobs(); len(got) != 1 || got[0] != jobFor('a') || seen != 1 {
		t.Fatalf("started %v with %d notes on the PR when the job was asked for", got, seen)
	}
	for name, set := range map[string]func(*hub){
		"the note cannot be posted":         func(h *hub) { h.failPost = true },
		"the note is not there when read":   func(h *hub) { h.hide = marker + "-started" },
		"the pull request cannot be read":   func(h *hub) { h.failRead = true },
		"GitHub hides the note until later": func(h *hub) { h.hide = "Review started" },
	} {
		w, h := one(t)
		set(h)
		w.pass()
		if len(w.startedJobs()) != 0 {
			t.Errorf("%s: a job started", name)
		}
	}
}

// Claim 4: when the job service gives no answer, nothing starts and nothing is answered; a start that is not known to have
// been made is read on the next pass and answered once.
func TestNoAnswerFromTheJobServiceStartsNothingAndAnswersNothing(t *testing.T) {
	w := newWorld(t, "acme/widgets", "acme/gadgets")
	a, b := w.hubs[0], w.hubs[1]
	a.open(7, plan, head('a'))
	b.open(7, plan, head('b'))
	a.request(session, plan, head('a'))
	w.pass() // a's request starts
	w.now = w.now.Add(time.Minute)
	b.request(session, plan, head('b'))
	w.jobs.getErr = daemon.NoAnswer{Reason: "timed out"}
	w.jobs.end(jobFor('a'), "ended", "")
	w.pass()
	if len(w.startedJobs()) != 1 || len(a.answers())+len(b.answers()) != 0 || b.started() != 0 {
		t.Fatalf("with no answer: started %v, answers %v %v", w.startedJobs(), a.answers(), b.answers())
	}
	w.jobs.getErr = nil
	a.failPost = true // the answer cannot be posted: the request stays unanswered and holds the next one back
	w.pass()
	if len(a.answers()) != 0 || b.started() != 0 {
		t.Fatalf("an answer that was not posted let another request start: %v", w.startedJobs())
	}
	a.failPost = false
	w.pass()
	w.pass()
	if got := a.answers(); len(got) != 1 || got[0] != "the job ended without an answer" || b.started() != 1 {
		t.Errorf("a later pass: answers %v, b started %d", got, b.started())
	}

	listed, hl := one(t)
	listed.jobs.listErr = daemon.NoAnswer{Reason: "timed out"} // what runs is not known: no review starts
	listed.pass()
	if len(listed.startedJobs()) != 0 || len(hl.notes(service)) != 0 {
		t.Fatalf("with no list of running jobs: started %v, notes %v", listed.startedJobs(), hl.notes(service))
	}
	c := newWorld(t, "acme/widgets")
	hc := c.hubs[0]
	hc.open(7, plan, head('a'))
	hc.request(session, plan, head('a'))
	c.jobs.startErr = daemon.NoAnswer{Reason: "timed out"} // whether it started is not known
	c.pass()
	if len(hc.answers()) != 0 || hc.started() != 1 {
		t.Fatalf("a start with no answer was answered: %v", hc.answers())
	}
	c.jobs.startErr = nil
	c.pass()
	c.pass()
	if got := hc.answers(); len(got) != 1 || got[0] != "the job service has no record of the job" || len(c.startedJobs()) != 0 {
		t.Errorf("the next pass: answers %v, started %v", got, c.startedJobs())
	}
}

// Claim 2: "not run" is posted only when a fresh read shows no answer, also when the job's result has just arrived.
func TestNotRunIsPostedOnlyWhenAFreshReadShowsNoAnswer(t *testing.T) {
	w, h := one(t)
	w.pass()
	w.jobs.end(jobFor('a'), "ended", "")
	w.jobs.onGet = func(string) { h.result(head('a')) } // the job's result lands as its end is read
	w.pass()
	if got := h.answers(); len(got) != 0 {
		t.Fatalf("answered not run although the result had arrived: %v", got)
	}
	w2, h2 := one(t)
	w2.pass()
	w2.jobs.end(jobFor('a'), "ended", "")
	w2.pass()
	w2.pass()
	if got := h2.answers(); len(got) != 1 {
		t.Errorf("a job that ended with no answer was answered %d times: %v", len(got), got)
	}
}

// Claim 3: a "not run" answer settles only the request it names: a fresh request for the head after an expired one is its
// own, and starts.
func TestARefusalSettlesOnlyTheRequestItNames(t *testing.T) {
	w, h := one(t)
	w.now = w.now.Add(31 * time.Minute)
	h.request(session, plan, head('a'))
	w.pass()
	if got := h.answers(); len(got) != 1 || got[0] != "not started within 30 minutes" {
		t.Fatalf("the expired request was answered %v", got)
	}
	if got := w.startedJobs(); len(got) != 1 {
		t.Fatalf("the fresh request for the head did not start: %v", got)
	}
	if h.started() != 1 || !strings.Contains(h.notes(service)[0], fmt.Sprintf(`"request":%d`, h.comments[7][0].ID)) {
		t.Errorf("the answer does not name the first request: %v", h.notes(service))
	}
}

// Claim 5 and the window: while an update holds the projects no started note is posted; when it takes the hold between the
// note and the start, the request is answered "not run" and no job starts.
func TestNoStartedNoteIsPostedWhileAnUpdateHoldsTheProjects(t *testing.T) {
	w, h := one(t)
	w.guard.holding = true
	w.pass()
	w.pass()
	if len(h.notes(service)) != 0 || len(w.startedJobs()) != 0 {
		t.Fatalf("while held: notes %v, jobs %v", h.notes(service), w.startedJobs())
	}
	w.guard.holding = false
	w.pass()
	if len(w.startedJobs()) != 1 {
		t.Fatalf("after the hold the request did not start: %v", w.startedJobs())
	}
	w2, h2 := one(t)
	w2.guard.holdFrom = 2 // the first look passes; the update takes the hold before the start
	w2.pass()
	if got := h2.answers(); len(w2.startedJobs()) != 0 || len(got) != 1 || !strings.HasPrefix(got[0], "the job was not started") || h2.started() != 1 {
		t.Errorf("a hold taken between the note and the start: jobs %v, answers %v", w2.startedJobs(), got)
	}
}

// Claim 6: the guard is released on every way out of a start (the job started, refused, not known, a crash), and no call to
// GitHub is made under it (the fakes fail the test when one is).
func TestTheUpdatesGuardIsReleasedOnEveryWayOutOfAStart(t *testing.T) {
	for name, set := range map[string]func(*world){
		"started":    func(*world) {},
		"refused":    func(w *world) { w.jobs.startErr = daemon.Refused{Reason: "no job service on this box"} },
		"no answer":  func(w *world) { w.jobs.startErr = daemon.NoAnswer{Reason: "timed out"} },
		"a crash":    func(w *world) { w.jobs.onStart = func(string) { panic("the job client crashed") } },
		"a hold now": func(w *world) { w.guard.holdFrom = 2 },
	} {
		w, _ := one(t)
		set(w)
		w.desk().safePass(context.Background())
		if w.guard.held || w.guard.acquired != w.guard.released {
			t.Errorf("%s: the guard was taken %d times and given back %d (held now: %v)", name, w.guard.acquired, w.guard.released, w.guard.held)
		}
	}
}

var fixed = func() []*regexp.Regexp {
	var out []*regexp.Regexp
	for _, text := range texts {
		out = append(out, regexp.MustCompile("^"+strings.ReplaceAll(regexp.QuoteMeta(text), "%s", "[A-Za-z0-9._/-]+")+"$"))
	}
	return out
}()

// Claim 7: whatever a refusal or the job service says, a public reason is one of the fixed list; the service's own text
// (which may name a path of the box) goes to the log.
func TestAPublicReasonIsOneOfTheFixedListAndTheServicesTextIsOnlyInTheLog(t *testing.T) {
	path := "/example/box/secrets.env"
	cases := map[string]func(*world, *hub){
		"refused": func(w *world, h *hub) { w.jobs.startErr = daemon.Refused{Reason: "cannot read " + path} },
		"killed": func(w *world, h *hub) {
			w.pass()
			w.jobs.end(jobFor('a'), "killed", "out of memory at "+path)
		},
		"no record": func(w *world, h *hub) {
			w.pass()
			delete(w.jobs.jobs, jobFor('a'))
			w.jobs.getErr = nil
		},
		"a state the service invented": func(w *world, h *hub) {
			w.pass()
			w.jobs.end(jobFor('a'), "gone to "+path, "x")
		},
		"moved": func(w *world, h *hub) { h.pulls[0].Head.SHA = head('b') },
		"fork":  func(w *world, h *hub) { h.pulls[0].Head.Repo.FullName = "someone/widgets" },
		"slug":  func(w *world, h *hub) { h.request(session, "Not A Plan "+path, head('a')) },
	}
	for name, set := range cases {
		w, h := one(t)
		set(w, h)
		w.pass()
		w.pass()
		for _, reason := range h.answers() {
			ok := false
			for _, re := range fixed {
				ok = ok || re.MatchString(reason)
			}
			if !ok || strings.Contains(reason, "srv") || strings.Contains(reason, "secrets") {
				t.Errorf("%s: the comment says %q, which is not on the fixed list", name, reason)
			}
		}
		for _, body := range h.notes(service) {
			if strings.Contains(body, path) {
				t.Errorf("%s: a comment holds the job service's text: %s", name, body)
			}
		}
		if len(h.answers()) == 0 {
			t.Errorf("%s: nothing was answered", name)
		}
	}
	w, h := one(t)
	w.jobs.startErr = daemon.Refused{Reason: "cannot read " + path}
	w.pass()
	if !strings.Contains(strings.Join(w.said, "\n"), path) || len(h.answers()) != 1 {
		t.Errorf("the log lacks the service's text: %q", w.said)
	}
}

// Claim 8: a request counts only from a session's login, with its marker as the last line and a full head; a note counts
// only from the service. Strangers start nothing and get no answer.
func TestOnlyTheSessionsRequestsAndTheServicesNotesAreRead(t *testing.T) {
	w := newWorld(t, "acme/widgets")
	h := w.hubs[0]
	h.open(7, plan, head('a'))
	h.request("stranger[bot]", plan, head('a'))
	h.request(service, plan, head('a')) // the service's own login asks nothing
	h.post(7, session, marked().RequestText(plan, head('a'))+"\n\nand more text after the marker")
	h.post(7, session, "> "+strings.ReplaceAll(marked().RequestText(plan, head('a')), "\n", "\n> "))         // a quote
	h.post(7, session, strings.Replace(marked().RequestText(plan, head('a')), head('a'), head('a')[:12], 1)) // a short head
	w.pass()
	if len(w.startedJobs()) != 0 || h.started() != 0 || len(h.answers()) != 0 {
		t.Fatalf("a request that is none started something: %v, notes %v", w.startedJobs(), h.notes(service))
	}
	h.post(7, session, marked().StartedText(head('a')))             // a session's started note is not the service's
	h.post(7, "stranger[bot]", marked().NotRunText(head('a'), "x")) // nor is a stranger's answer
	h.request(session, plan, head('a'))
	w.pass()
	if len(w.startedJobs()) != 1 || len(h.answers()) != 0 {
		t.Errorf("a session's request with notes by others around it: started %v, answers %v", w.startedJobs(), h.answers())
	}
}

// The refusal rules: each is answered once, with its fixed reason, and starts nothing.
func TestARequestThatCannotBeRunIsAnsweredOnceWithAFixedReason(t *testing.T) {
	for name, c := range map[string]struct {
		set  func(*world, *hub)
		want string
	}{
		"the branch moved":         {func(w *world, h *hub) { h.pulls[0].Head.SHA = head('b') }, "the branch has moved to bbbbbbb"},
		"a fork's branch":          {func(w *world, h *hub) { h.pulls[0].Head.Repo.FullName = "someone/widgets" }, "the pull request's branch is not in acme/widgets"},
		"another plan's branch":    {func(w *world, h *hub) { h.pulls[0].Head.Ref = "wip/other-1-plan" }, "the pull request's branch is not wip/" + plan},
		"a plan that is no slug":   {func(w *world, h *hub) { h.request(session, "../etc", head('a')) }, "the request's plan is not a plan slug"},
		"not started in time":      {func(w *world, h *hub) { w.now = w.now.Add(31 * time.Minute) }, "not started within 30 minutes"},
		"the head already has one": {func(w *world, h *hub) { h.result(head('a')); h.request(session, plan, head('a')) }, "this head already has a review result"},
	} {
		w, h := one(t)
		c.set(w, h)
		w.pass()
		w.pass()
		got := h.answers()
		if name == "a plan that is no slug" {
			got = got[:min(1, len(got))]
		}
		if len(got) != 1 || got[0] != c.want || len(w.startedJobs()) != 0 && name != "a plan that is no slug" {
			t.Errorf("%s: answers %v, jobs %v", name, got, w.startedJobs())
		}
	}
	// a second request for a head that was started is refused, and does not answer the first
	w, h := one(t)
	w.pass()
	h.request(session, plan, head('a'))
	w.pass()
	if got := h.answers(); len(got) != 1 || got[0] != "this head's review was already started" || len(w.startedJobs()) != 1 {
		t.Errorf("a second request: answers %v, jobs %v", got, w.startedJobs())
	}
}

// Claim 10: any running job but a pull request test of the daemon's projects holds a review back.
func TestAnyRunningJobButAPullRequestTestHoldsAReviewBack(t *testing.T) {
	for name, c := range map[string]struct {
		running []daemon.Job
		starts  bool
	}{
		"nothing":                        {nil, true},
		"a test of this project":         {[]daemon.Job{{ID: "x", Kind: testJob, State: "running"}}, true},
		"a test of another project":      {[]daemon.Job{{ID: "y", Kind: other, State: "running"}}, true},
		"the scheduled suite":            {[]daemon.Job{{ID: "z", Kind: "full-suite", State: "running"}}, false},
		"a test beside the suite":        {[]daemon.Job{{ID: "x", Kind: testJob, State: "running"}, {ID: "z", Kind: "full-suite", State: "running"}}, false},
		"a review of another repository": {[]daemon.Job{{ID: "r", Kind: kind, State: "running"}}, false},
	} {
		w, _ := one(t)
		w.jobs.other = c.running
		w.pass()
		if got := len(w.startedJobs()) == 1; got != c.starts {
			t.Errorf("%s: started %v, want %v", name, got, c.starts)
		}
	}
}

// Claim 11: one review at a time, and the oldest ready request of all the repositories first.
func TestTheOldestReadyRequestOfAllRepositoriesStartsFirstAndOneAtATime(t *testing.T) {
	w := newWorld(t, "acme/widgets", "acme/gadgets", "acme/gizmos")
	heads := []byte{'c', 'a', 'b'}
	for _, i := range []int{1, 2, 0} { // gadgets asked first, gizmos next, widgets last
		w.hubs[i].open(7, plan, head(heads[i]))
		w.hubs[i].request(session, plan, head(heads[i]))
		w.now = w.now.Add(time.Minute)
	}
	w.pass()
	w.pass() // the first has not answered: nothing else starts
	if got := w.startedJobs(); len(got) != 1 || got[0] != jobFor('a') {
		t.Fatalf("started %v, the oldest request is gadgets' (head a)", got)
	}
	for _, next := range []byte{'b', 'c'} {
		prior := w.startedJobs()[len(w.startedJobs())-1]
		w.jobs.end(prior, "ended", "")
		for i, h := range w.hubs {
			if jobFor(heads[i]) == prior {
				h.result(head(heads[i]))
			}
		}
		w.pass()
		if got := w.startedJobs(); got[len(got)-1] != jobFor(next) || len(got) > 3 {
			t.Fatalf("after %s the next one started is %v", prior, got)
		}
	}
}

// A request is started at most once and answered exactly once, whatever point the daemon is killed at: the desk is cut
// short at each call in turn, a fresh desk takes over, and the job (once asked for) finishes with its result.
func TestEachRequestIsStartedAtMostOnceAndAnsweredOnceThroughARestartAtEveryPoint(t *testing.T) {
	run := func(crashAt int) (*world, *hub, int) {
		w, h := one(t)
		w.now = w.now.Add(time.Minute)
		h.request(session, plan, head('a')) // a second request for the head
		w.crashAt = crashAt
		for i := 0; i < 9; i++ {
			if i >= 4 { // the job takes a few passes, then answers and ends
				for id, j := range w.jobs.jobs {
					if j.State == "running" {
						h.result(head('a'))
						w.jobs.end(id, "ended", "")
					}
				}
			}
			w.pass()
		}
		return w, h, w.calls
	}
	_, _, calls := run(0)
	for at := 1; at <= calls; at++ {
		w, h, _ := run(at)
		first, second := h.comments[7][0].ID, h.comments[7][1].ID
		own := map[int64]int{}
		results := 0
		for _, body := range h.notes(service) {
			for _, id := range []int64{first, second} {
				if strings.Contains(body, "**Review: not run") && strings.Contains(body, fmt.Sprintf(`"request":%d`, id)) {
					own[id]++
				}
			}
			if strings.Contains(body, marker+`: {"head"`) {
				results++
			}
		}
		// the run answers every request of the head asked before it; a request is answered by its own note or by the run, once
		if len(w.startedJobs()) > 1 || h.started() > 1 || own[first]+results != 1 || own[second] > 1 || own[second]+results == 0 {
			t.Errorf("killed at call %d of %d: jobs %v, started notes %d, own answers %v, results %d (notes %q)", at, calls, w.startedJobs(), h.started(), own, results, h.notes(service))
		}
	}
}

// A repository whose settings cannot be read, or do not list the App's own login, is said once and passed over; the others
// are served.
func TestARepositoryThatCannotBeReadOrDoesNotListTheAppIsPassedOver(t *testing.T) {
	w := newWorld(t, "acme/gone", "acme/other-app", "acme/widgets", "acme/down")
	gone, wrong, good, down := w.hubs[0], w.hubs[1], w.hubs[2], w.hubs[3]
	delete(gone.files, "review.toml")
	wrong.files["review.toml"] = fmt.Sprintf("[github]\nmarker = %q\nlogins = [%q]\n", marker, session)
	down.open(7, plan, head('d'))
	down.request(session, plan, head('d'))
	down.failRead = true
	for _, h := range []*hub{wrong, good} {
		h.open(7, plan, head('a'))
		h.request(session, plan, head('a'))
	}
	d := w.desk()
	if !d.Verify(context.Background()) {
		t.Fatal("the desk cannot run although one repository is sound")
	}
	w.said = nil
	d.Pass(context.Background())
	d.Pass(context.Background())
	if got := w.startedJobs(); len(got) != 1 || good.started() != 1 || wrong.started() != 0 {
		t.Errorf("started %v", got)
	}
	said := strings.Join(w.said, "\n")
	for _, want := range []string{"acme/gone: not answered this pass", "acme/other-app: not answered this pass: its review settings do not list the App's own login", "acme/down: its pull requests could not be read"} {
		if strings.Count(said, want) != 1 {
			t.Errorf("%q said %d times in %q", want, strings.Count(said, want), said)
		}
	}
	only := newWorld(t, "acme/gone")
	delete(only.hubs[0].files, "review.toml")
	if only.desk().Verify(context.Background()) {
		t.Error("a desk with nothing it can answer says it can run")
	}
}

// A stop of the daemon lets the desk finish the request it is starting, and it starts none after.
func TestAStopLetsTheDeskFinishTheRequestItIsStarting(t *testing.T) {
	w, h := one(t)
	h.onPost = func(body string) { w.stop = strings.Contains(body, "Review started") || w.stop } // the daemon is told to stop with the note posted
	w.desk().Run(context.Background(), false)
	if len(w.startedJobs()) != 1 || h.started() != 1 {
		t.Fatalf("a stop between the note and the start left %v started, %d notes", w.startedJobs(), h.started())
	}
	w2, h2 := one(t)
	w2.stop = true
	w2.desk().Run(context.Background(), false)
	if len(w2.startedJobs()) != 0 || len(h2.notes(service)) != 0 {
		t.Errorf("a request was started after the stop: %v", w2.startedJobs())
	}
}

// A bot the settings name by a mark is read as the daemon's [reviews.marks] fill it: the desk and the review job read the
// same settings.
func TestASettingsMarkIsFilledFromTheDaemonsMarks(t *testing.T) {
	w, h := one(t)
	h.files["review.toml"] = fmt.Sprintf("[github]\nmarker = %q\nlogins = [\"@SESSION@\", %q]\n", marker, service)
	if w.desk().Pass(context.Background()); len(w.startedJobs()) != 0 {
		t.Fatal("started with an unfilled mark")
	}
	d := w.desk()
	d.Marks = map[string]string{"SESSION": session}
	d.Pass(context.Background())
	if got := w.startedJobs(); len(got) != 1 {
		t.Errorf("started %v with the mark filled", got)
	}
}

// An answer that comes in between the note and the read-back settles the request: no job is asked for.
func TestARequestAnsweredDuringTheReadbackStartsNothing(t *testing.T) {
	w, h := one(t)
	h.onPost = func(body string) {
		if body == marked().StartedText(head('a')) {
			h.post(7, h.bot, marked().NotRunFor(head('a'), "already settled", 1001))
		}
	}
	w.pass()
	if got := w.startedJobs(); len(got) != 0 {
		t.Fatalf("started %v", got)
	}
}

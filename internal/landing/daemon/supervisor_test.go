package daemon

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
)

// readyToTest gives the project the pull request it tests on its first pass.
func (r *rig) readyToTest() { r.gh.open = []githubapp.Pull{approved(7, head7)} }

// sleeper is the loop's pause: the running test ends well, and the daemon is asked to stop at the n-th pause.
func (r *rig) sleeper(sup *Supervisor, n int) func(context.Context, time.Duration) {
	pauses := 0
	return func(context.Context, time.Duration) {
		pauses++
		if j, ok := r.jobs.jobs[job7]; ok && j.State == "running" {
			r.jobs.end(job7, 0)
			r.result(job7, counted(head7, sha('b')))
		}
		if pauses >= n {
			sup.Stop()
		}
	}
}

// said collects the lines of every project, from the goroutines that say them.
type said struct {
	mu    sync.Mutex
	lines []string
}

func (s *said) say(text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lines = append(s.lines, text)
}

func (s *said) has(part string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, l := range s.lines {
		if strings.Contains(l, part) {
			return true
		}
	}
	return false
}

var (
	repoA = Entry{Repo: "acme/widgets", Box: productBoxName}
	repoB = Entry{Repo: "acme/gadgets", Box: productBoxName}
)

// daemonOf is a supervisor over the projects: each is built by its function (a rig's loop, or a failure).
func daemonOf(t *testing.T, log *said, builds map[string]func() (Wiring, error)) *Supervisor {
	t.Helper()
	host := Host{Dir: t.TempDir(), Projects: []Entry{repoA, repoB}}
	return &Supervisor{Host: host, Say: log.say, Jobs: newJobs(), Boxes: map[string]JobService{productBoxName: newJobs()},
		Build: func(_ context.Context, _ Host, e Entry) (Wiring, error) { return builds[e.Repo]() }}
}

func ready(r *rig) func() (Wiring, error) {
	return func() (Wiring, error) { return Wiring{Loop: r.loop}, nil }
}

func badCredentials() (Wiring, error) { return Wiring{}, errors.New("the App key was refused") }

// Claim 1: a project that fails to start leaves the other landing, and the daemon ends 0.
// A mutation that makes one project's failure stop the daemon turns this red (see the report).
func TestAProjectWithBadCredentialsLeavesTheOtherLanding(t *testing.T) {
	good := newRig(t)
	good.readyToTest()
	log := &said{}
	failed := make(chan struct{})
	var once sync.Once
	sup := daemonOf(t, log, map[string]func() (Wiring, error){
		repoA.Repo: func() (Wiring, error) { // the good project starts only after the other one failed
			<-failed
			return ready(good)()
		},
		repoB.Repo: func() (Wiring, error) { defer once.Do(func() { close(failed) }); return badCredentials() },
	})
	good.loop.Sleep = good.sleeper(sup, 1)
	if code := sup.Run(context.Background(), false); code != 0 {
		t.Fatalf("exit %d, want 0: another project runs", code)
	}
	if len(good.jobs.started) != 1 {
		t.Fatalf("the running project started %v, want its test", good.jobs.started)
	}
	if !log.has("acme/gadgets: not running: the App key was refused") {
		t.Fatalf("the failure was not said: %v", log.lines)
	}
}

// Claim 2: the daemon ends with 1 only when no project can run: one project with bad credentials, and two.
func TestTheDaemonEndsWithOneOnlyWhenNoProjectCanRun(t *testing.T) {
	log := &said{}
	both := daemonOf(t, log, map[string]func() (Wiring, error){repoA.Repo: badCredentials, repoB.Repo: func() (Wiring, error) {
		return Wiring{Loop: newRig(t).loop, Verify: func(context.Context) error { return errors.New("only xyz-landing[bot] may write landing/tests") }}, nil
	}})
	if code := both.Run(context.Background(), true); code != 1 {
		t.Fatalf("two failing projects: exit %d, want 1", code)
	}
	one := daemonOf(t, log, map[string]func() (Wiring, error){repoA.Repo: badCredentials})
	one.Host.Projects = one.Host.Projects[:1]
	if code := one.Run(context.Background(), true); code != 1 {
		t.Fatalf("one project with bad credentials: exit %d, want 1", code)
	}
	if !log.has("only xyz-landing[bot] may write landing/tests") {
		t.Fatalf("the landing-bot refusal was not said: %v", log.lines)
	}
}

// Claim 1: a crash in one project's pass is logged and its loop goes on at the next pass; the other project is not
// disturbed.
func TestACrashInAPassIsLoggedAndTheLoopGoesOn(t *testing.T) {
	crashing, steady := newRig(t), newRig(t)
	crashing.readyToTest()
	steady.readyToTest()
	panics := &panicOnce{GitHub: crashing.gh}
	crashing.loop.gh = limited{panics, CallLimit}
	log := &said{}
	sup := daemonOf(t, log, map[string]func() (Wiring, error){repoA.Repo: ready(crashing), repoB.Repo: ready(steady)})
	// The stop comes from the crashing project's second pause, and only once the steady project has made its first pass:
	// on a slow machine it would otherwise come before the steady project ever started.
	steadyPassed := make(chan struct{})
	var once sync.Once
	steadySleep := steady.sleeper(sup, 1<<30)
	steady.loop.Sleep = func(ctx context.Context, d time.Duration) {
		steadySleep(ctx, d)
		once.Do(func() { close(steadyPassed) })
	}
	crashingSleep, pauses := crashing.sleeper(sup, 2), 0
	crashing.loop.Sleep = func(ctx context.Context, d time.Duration) {
		if pauses++; pauses >= 2 {
			select {
			case <-steadyPassed:
			case <-ctx.Done():
			}
		}
		crashingSleep(ctx, d)
	}
	if code := sup.Run(context.Background(), false); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if !log.has("acme/widgets: iteration failed:\nthe pass crashed: boom") {
		t.Fatalf("the crash was not said: %v", log.lines)
	}
	if len(steady.jobs.started) != 1 {
		t.Fatalf("the other project started %v", steady.jobs.started)
	}
	if len(crashing.jobs.started) != 1 {
		t.Fatalf("the crashed project did not go on to test at its next pass: %v", crashing.jobs.started)
	}
}

// panicOnce is a GitHub whose first read crashes.
type panicOnce struct {
	GitHub
	done bool
}

func (p *panicOnce) OpenPRs(ctx context.Context) ([]githubapp.Pull, error) {
	if !p.done {
		p.done = true
		panic("boom")
	}
	return p.GitHub.OpenPRs(ctx)
}

// Claim 1: a project whose GitHub hangs, with a test in its slot, delays only itself.
func TestAHangingProjectWithATestInItsSlotLeavesTheOtherLanding(t *testing.T) {
	hung, other := newRig(t), newRig(t)
	hung.start() // its test is running: landing.json, the pending status, the job
	hung.gh.hang = true
	hung.loop.gh = limited{hung.gh, 20 * time.Millisecond}
	other.readyToTest()
	log := &said{}
	sup := daemonOf(t, log, map[string]func() (Wiring, error){repoA.Repo: ready(hung), repoB.Repo: ready(other)})
	done := make(chan int)
	go func() { done <- sup.Run(context.Background(), true) }()
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("exit %d", code)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("a hanging project held the daemon")
	}
	if len(other.jobs.started) != 1 {
		t.Fatalf("the other project started %v", other.jobs.started)
	}
	if !hung.exists("landing.json") || len(hung.jobs.started) != 1 {
		t.Fatal("the hanging project's test was disturbed")
	}
}

// A stopped or failing project counts as idle once the job service runs no job of it.
func TestAFailingProjectIsIdleOnceNoJobOfItRuns(t *testing.T) {
	log := &said{}
	sup := daemonOf(t, log, map[string]func() (Wiring, error){})
	sup.Host.Projects = []Entry{{Repo: "acme/widgets", JobKind: "widgets-pr-test", Box: productBoxName}, {Repo: "acme/gadgets", JobKind: "gadgets-pr-test", Box: productBoxName}}
	jobs := newJobs()
	sup.Boxes = map[string]JobService{productBoxName: jobs}
	jobs.jobs["a"] = Job{ID: "a", Kind: "something-else", State: "running"}
	if idle, err := sup.Idle(context.Background()); err != nil || !idle {
		t.Fatalf("no job of a project runs: idle %v, %v", idle, err)
	}
	jobs.jobs["b"] = Job{ID: "b", Kind: "gadgets-pr-test", State: "running"}
	if idle, _ := sup.Idle(context.Background()); idle {
		t.Fatal("a job of a project runs: not idle")
	}
	jobs.end("b", 0)
	if idle, _ := sup.Idle(context.Background()); !idle {
		t.Fatal("its job ended: idle")
	}
}

// daemon.stop in the daemon's folder stops every project before it starts a test.
func TestADaemonStopFileStopsEveryProjectBeforeItStartsATest(t *testing.T) {
	r := newRig(t)
	r.readyToTest()
	sup := daemonOf(t, &said{}, map[string]func() (Wiring, error){repoA.Repo: ready(r), repoB.Repo: badCredentials})
	if err := os.WriteFile(filepath.Join(sup.Host.Dir, StopName), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if code := sup.Run(context.Background(), false); code != 0 || len(r.jobs.started) != 0 {
		t.Fatalf("exit %d, started %v", code, r.jobs.started)
	}
}

// runningDesk is a review desk that starts and passes until the daemon stops, so a project's failure does not end it;
// after 10 seconds it stops the daemon, so a project that never runs fails the test instead of holding it.
func runningDesk(sup *Supervisor) func(context.Context, bool, func() bool, func(bool)) {
	return func(_ context.Context, _ bool, stopping func() bool, ready func(bool)) {
		ready(true)
		for end := time.Now().Add(10 * time.Second); !stopping() && time.Now().Before(end); {
			time.Sleep(time.Millisecond)
		}
		sup.Stop()
	}
}

// failsFirst is a check whose first n calls fail as GitHub would on a passing fault.
func failsFirst(n int, calls *int) func(context.Context) error {
	return func(context.Context) error {
		if *calls++; *calls <= n {
			return errors.New("GitHub answered 502")
		}
		return nil
	}
}

// FOMO-213: a project whose first GitHub calls fail is tried again after a growing wait and lands its pull request
// without a restart. A mutation that ends the project at its first failed check turns this red.
func TestAProjectWhoseCheckFailsAtStartIsTriedAgainAndLands(t *testing.T) {
	r := newRig(t)
	r.readyToTest()
	log := &said{}
	calls := 0
	sup := daemonOf(t, log, map[string]func() (Wiring, error){repoA.Repo: func() (Wiring, error) {
		return Wiring{Loop: r.loop, Verify: failsFirst(2, &calls)}, nil
	}})
	sup.Host.Projects = sup.Host.Projects[:1]
	sup.Desk = runningDesk(sup)
	var waited time.Duration
	sup.Sleep = func(_ context.Context, d time.Duration) { waited += d }
	r.loop.Sleep = r.sleeper(sup, 1)
	if code := sup.Run(context.Background(), false); code != 0 {
		t.Fatalf("exit %d, want 0", code)
	}
	if calls != 3 || len(r.jobs.started) != 1 {
		t.Fatalf("checks %d, started %v: want 3 checks and the test started", calls, r.jobs.started)
	}
	if waited != FirstRetry+2*FirstRetry {
		t.Fatalf("waited %s, want %s then twice that", waited, FirstRetry)
	}
	for _, line := range []string{"acme/widgets: not running: GitHub answered 502; trying again in 30s", "trying again in 1m0s"} {
		if !log.has(line) {
			t.Fatalf("%q was not said: %v", line, log.lines)
		}
	}
}

// FOMO-213: a wrong bot login is lasting: the project ends at its first check, with no wait.
func TestAWrongBotLoginEndsTheProjectWithoutTryingAgain(t *testing.T) {
	log := &said{}
	var calls atomic.Int32
	sup := daemonOf(t, log, map[string]func() (Wiring, error){repoA.Repo: func() (Wiring, error) {
		return Wiring{Loop: newRig(t).loop, Verify: func(context.Context) error {
			calls.Add(1)
			return Lasting(errors.New("only xyz-landing[bot] may write landing/tests"))
		}}, nil
	}})
	sup.Host.Projects = sup.Host.Projects[:1]
	var stopper sync.Once
	sup.Desk = func(ctx context.Context, once bool, stopping func() bool, ready func(bool)) {
		ready(true)
		for calls.Load() == 0 { // the desk runs on until the project has been checked
			time.Sleep(time.Millisecond)
		}
		stopper.Do(sup.Stop)
	}
	sup.Sleep = func(context.Context, time.Duration) { t.Error("a lasting failure was waited on") }
	if code := sup.Run(context.Background(), false); code != 0 {
		t.Fatalf("exit %d, want 0: the desk runs", code)
	}
	if calls.Load() != 1 || !log.has("acme/widgets: not running: only xyz-landing[bot] may write landing/tests") || log.has("trying again") {
		t.Fatalf("checks %d, said %v: want one check, said, not tried again", calls.Load(), log.lines)
	}
}

// FOMO-213: when nothing could start, a project still being tried again stops and the daemon ends with 1, so the
// service manager restarts it.
func TestADaemonWithNothingRunningEndsWithOneWhileAProjectWaitsToTryAgain(t *testing.T) {
	log := &said{}
	calls := 0
	sup := daemonOf(t, log, map[string]func() (Wiring, error){repoA.Repo: func() (Wiring, error) {
		return Wiring{Loop: newRig(t).loop, Verify: failsFirst(1<<30, &calls)}, nil
	}})
	sup.Host.Projects = sup.Host.Projects[:1]
	sup.Sleep = func(context.Context, time.Duration) { time.Sleep(time.Millisecond) }
	done := make(chan int)
	go func() { done <- sup.Run(context.Background(), false) }()
	select {
	case code := <-done:
		if code != 1 {
			t.Fatalf("exit %d, want 1", code)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the daemon waited on a project with nothing running")
	}
}

// A project's notes are said under its name when it starts.
func TestAProjectsNotesAreSaidWhenItStarts(t *testing.T) {
	log := &said{}
	sup := daemonOf(t, log, map[string]func() (Wiring, error){repoA.Repo: func() (Wiring, error) {
		return Wiring{Loop: newRig(t).loop, Notes: []string{"no audit lands"}}, nil
	}})
	sup.Host.Projects = sup.Host.Projects[:1]
	if code := sup.Run(context.Background(), true); code != 0 || !log.has("acme/widgets: note: no audit lands") {
		t.Fatalf("exit %d, said %v", code, log.lines)
	}
}

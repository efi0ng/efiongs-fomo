package daemon

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

// A project whose check at start fails is tried again: the first wait is FirstRetry, each next one twice the last, up to
// LastRetry.
const (
	FirstRetry = 30 * time.Second
	LastRetry  = 30 * time.Minute
)

// lasting is a check failure that waiting does not cure: it ends the project.
type lasting struct{ error }

func (l lasting) Unwrap() error { return l.error }

// Lasting marks a check failure that trying again cannot cure (a wrong bot login): the project ends at once.
func Lasting(err error) error { return lasting{err} }

// Wiring is a project made ready: its loop, and Verify, the proof that its credentials work (the landing bot is the one
// that writes `landing/tests`).
type Wiring struct {
	Loop   *Loop
	Verify func(ctx context.Context) error
	// Schedules says each schedule with its last run and next due day, for `landing daemon check`; nil when there are none.
	Schedules func(ctx context.Context) []string
	// Notes are what the owner should know of how the project runs, such as a setting that does nothing: `landing daemon
	// check` prints them and the daemon says them when the project starts.
	Notes []string
}

// Builder makes one project's wiring from its entry in the daemon's file (host): its factory.toml, GitHub clients and folders.
type Builder func(ctx context.Context, host Host, e Entry) (Wiring, error)

// CaretakerWiring is a [[caretaker]] entry made ready, as Wiring is a project.
type CaretakerWiring struct {
	Loop      *CaretakerLoop
	Verify    func(ctx context.Context) error
	Schedules func(ctx context.Context) []string
	Notes     []string
}

// CaretakerBuilder makes a caretaker entry's wiring from its entry and the repository's factory.toml.
type CaretakerBuilder func(ctx context.Context, host Host, c CaretakerEntry) (CaretakerWiring, error)

// Supervisor runs one loop for each project of a daemon's file. A project that cannot start, or that crashes, stops or
// delays only itself.
type Supervisor struct {
	Host  Host
	Build Builder
	// BuildCaretaker makes one [[caretaker]] entry's wiring; needed only where the file has one.
	BuildCaretaker CaretakerBuilder
	// Boxes are the job services of the projects' product boxes, by the box's name.
	Boxes map[string]JobService
	Say   func(string)
	// Desk is the review desk's own life, beside the projects' loops: it calls ready(true) once it is made ready, or
	// ready(false) and returns when it cannot run, then passes until stopping says the daemon was asked to stop (it
	// finishes the request it is starting first). Nil: no desk.
	Desk func(ctx context.Context, once bool, stopping func() bool, ready func(ok bool))
	// Sleep is the pause between a project's checks at start; nil is a real pause.
	Sleep func(ctx context.Context, d time.Duration)

	stop atomic.Bool

	mu      sync.Mutex
	running map[string]bool
}

// Stop asks every loop to stop: each collects the test it has running first and starts nothing.
func (s *Supervisor) Stop() { s.stop.Store(true) }

func (s *Supervisor) stopping() bool {
	if s.stop.Load() {
		return true
	}
	_, err := os.Stat(filepath.Join(s.Host.Dir, StopName))
	return err == nil
}

// Run starts every project and the desk and runs their loops until stopped; once is for one pass of each. It gives 1 when
// neither a project nor the desk could run, else 0.
func (s *Supervisor) Run(ctx context.Context, once bool) int {
	lives := len(s.Host.Projects) + len(s.Host.Caretakers)
	if s.Desk != nil {
		lives++
	}
	started := make(chan bool, lives)
	var wg sync.WaitGroup
	if s.Desk != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.desk(ctx, once, started)
		}()
	}
	for _, e := range s.Host.Projects {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.project(ctx, e, once, started)
		}()
	}
	for _, c := range s.Host.Caretakers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.caretaker(ctx, c, once, started)
		}()
	}
	running := 0
	for range lives {
		if <-started {
			running++
		}
	}
	if running == 0 { // nothing runs: the projects still trying stop, and the service manager restarts the daemon
		s.Stop()
	}
	wg.Wait()
	if running == 0 {
		return 1
	}
	return 0
}

// desk is the review desk's life: whatever goes wrong ends only the desk.
func (s *Supervisor) desk(ctx context.Context, once bool, started chan<- bool) {
	reported := false
	report := func(ok bool) {
		if !reported {
			reported = true
			started <- ok
		}
	}
	defer func() {
		if crash := recover(); crash != nil {
			s.Say(fmt.Sprintf("review desk: stopped, it crashed: %v", crash))
		}
		report(false)
	}()
	s.Desk(ctx, once, s.stopping, report)
}

// project is one project's life: made ready, verified, then its loop. Whatever goes wrong ends only this project.
func (s *Supervisor) project(ctx context.Context, e Entry, once bool, started chan<- bool) {
	reported := false
	report := func(ok bool) {
		if !reported {
			reported = true
			started <- ok
		}
	}
	defer func() {
		if crash := recover(); crash != nil {
			s.Say(fmt.Sprintf("%s: stopped, it crashed: %v", e.Repo, crash))
		}
		report(false)
	}()
	w, err := s.Build(ctx, s.Host, e)
	if err != nil {
		s.Say(fmt.Sprintf("%s: not running: %v", e.Repo, err))
		report(false)
		return
	}
	if !s.verified(ctx, e.Repo, w.Verify, once, report) {
		return
	}
	say, loop := s.Say, w.Loop
	loop.Say = func(text string) { say(e.Repo + ": " + text) }
	for _, note := range w.Notes {
		loop.Say("note: " + note)
	}
	loop.Stopping = s.stopping
	report(true)
	s.mark(e.Repo, true)
	defer s.mark(e.Repo, false)
	loop.Run(ctx, once)
}

// caretaker is one [[caretaker]] entry's life: as a project's, and whatever goes wrong ends only this entry.
func (s *Supervisor) caretaker(ctx context.Context, c CaretakerEntry, once bool, started chan<- bool) {
	reported := false
	report := func(ok bool) {
		if !reported {
			reported = true
			started <- ok
		}
	}
	defer func() {
		if crash := recover(); crash != nil {
			s.Say(fmt.Sprintf("%s: stopped, it crashed: %v", c.Repo, crash))
		}
		report(false)
	}()
	w, err := s.BuildCaretaker(ctx, s.Host, c)
	if err != nil {
		s.Say(fmt.Sprintf("%s: not running: %v", c.Repo, err))
		return
	}
	if !s.verified(ctx, c.Repo, w.Verify, once, report) {
		return
	}
	say, loop := s.Say, w.Loop
	loop.Say = func(text string) { say(c.Repo + ": " + text) }
	for _, note := range w.Notes {
		loop.Say("note: " + note)
	}
	loop.Stopping = s.stopping
	report(true)
	s.mark(c.Repo, true)
	defer s.mark(c.Repo, false)
	loop.Run(ctx, once)
}

// verified checks the project's credentials until they pass: a failure is said and tried again after a growing wait,
// unless it is lasting, the pass is once, or the daemon stops. The first failure reports the project as not started.
func (s *Supervisor) verified(ctx context.Context, repo string, verify func(context.Context) error, once bool, report func(bool)) bool {
	if verify == nil {
		return true
	}
	wait := FirstRetry
	for {
		err := verify(ctx)
		if err == nil {
			return true
		}
		var l lasting
		if once || errors.As(err, &l) || s.stopping() || ctx.Err() != nil {
			s.Say(fmt.Sprintf("%s: not running: %v", repo, err))
			return false
		}
		s.Say(fmt.Sprintf("%s: not running: %v; trying again in %s", repo, err, wait))
		report(false)
		if !s.pause(ctx, wait) {
			return false
		}
		wait = min(2*wait, LastRetry)
	}
}

// pause waits d a second at a time; false when the daemon was asked to stop meanwhile.
func (s *Supervisor) pause(ctx context.Context, d time.Duration) bool {
	nap := s.Sleep
	if nap == nil {
		nap = sleep
	}
	for range int(d / time.Second) {
		if s.stopping() || ctx.Err() != nil {
			return false
		}
		nap(ctx, time.Second)
	}
	return !s.stopping() && ctx.Err() == nil
}

// Idle says no job service of this daemon's product boxes runs a test of one of its projects: a stopped or failing project counts as
// idle once none of its jobs runs. Each service is asked once, and one that cannot be asked, a product box's too, is an
// error: nothing says it is idle.
func (s *Supervisor) Idle(ctx context.Context) (bool, error) {
	asked := map[string]bool{}
	for _, on := range s.Host.Projects {
		if asked[on.Box] {
			continue
		}
		asked[on.Box] = true
		running, err := s.Boxes[on.Box].Running(ctx)
		if err != nil {
			return false, err
		}
		for _, j := range running {
			for _, e := range s.Host.Projects {
				if j.Kind == e.JobKind {
					return false, nil
				}
			}
		}
	}
	return true, nil
}

func (s *Supervisor) mark(repo string, on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running == nil {
		s.running = map[string]bool{}
	}
	s.running[repo] = on
}

// Running is the projects whose loop runs now, in the file's order: a stopped or failing one is not among them.
func (s *Supervisor) Running() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, e := range s.Host.Projects {
		if s.running[e.Repo] {
			out = append(out, e.Repo)
		}
	}
	for _, c := range s.Host.Caretakers {
		if s.running[c.Repo] {
			out = append(out, c.Repo)
		}
	}
	return out
}

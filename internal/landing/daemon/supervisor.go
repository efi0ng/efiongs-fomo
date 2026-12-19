package daemon

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
)

// Wiring is a project made ready: its loop, and Verify, the proof that its credentials work (the landing bot is the one
// that writes `landing/tests`).
type Wiring struct {
	Loop   *Loop
	Verify func(ctx context.Context) error
	// Schedules says each schedule with its last run and next due day, for `landing daemon check`; nil when there are none.
	Schedules func(ctx context.Context) []string
}

// Builder makes one project's wiring from its entry in the daemon's file (host): its factory.toml, GitHub clients and folders.
type Builder func(ctx context.Context, host Host, e Entry) (Wiring, error)

// Supervisor runs one loop for each project of a daemon's file. A project that cannot start, or that crashes, stops or
// delays only itself.
type Supervisor struct {
	Host  Host
	Build Builder
	Jobs  JobService
	Say   func(string)
	// Desk is the review desk's own life, beside the projects' loops: it calls ready(true) once it is made ready, or
	// ready(false) and returns when it cannot run, then passes until stopping says the daemon was asked to stop (it
	// finishes the request it is starting first). Nil: no desk.
	Desk func(ctx context.Context, once bool, stopping func() bool, ready func(ok bool))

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
	lives := len(s.Host.Projects)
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
	running := 0
	for range lives {
		if <-started {
			running++
		}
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
	if err == nil && w.Verify != nil {
		err = w.Verify(ctx)
	}
	if err != nil {
		s.Say(fmt.Sprintf("%s: not running: %v", e.Repo, err))
		report(false)
		return
	}
	say, loop := s.Say, w.Loop
	loop.Say = func(text string) { say(e.Repo + ": " + text) }
	loop.Stopping = s.stopping
	report(true)
	s.mark(e.Repo, true)
	defer s.mark(e.Repo, false)
	loop.Run(ctx, once)
}

// Idle says the job service runs no test of any project of this daemon: a stopped or failing project counts as idle
// once none of its jobs runs.
func (s *Supervisor) Idle(ctx context.Context) (bool, error) {
	running, err := s.Jobs.Running(ctx)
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
	return out
}

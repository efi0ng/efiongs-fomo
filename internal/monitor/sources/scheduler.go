package sources

import (
	"sync"
	"time"
)

// Scheduled is a source with how long to wait after each question: a fixed time, or a function of its latest reading.
type Scheduled struct {
	Source Source
	Every  time.Duration
	Pace   func(Result) time.Duration // when set, it decides instead of Every
}

// Wake asks Woken at once when Watched's reading changes the way Changed says (a merge ended, the merges changed, a command ended).
type Wake struct {
	Watched string
	Changed func(old, new Result) bool
	Woken   string
}

// Scheduler asks each source at its own pace on its own goroutine (a slow or failing source never holds up another) and hands
// every change to push with the latest reading of each source.
type Scheduler struct {
	push     func([]Result)
	wakes    []Wake
	failures func(Result)
	sources  []Scheduled
	wake     map[string]chan struct{}
	stop     chan struct{}
	done     sync.WaitGroup

	mu       sync.Mutex
	readings map[string]Result
	pushMu   sync.Mutex
}

// NewScheduler is a scheduler that has not started. failures (optional) is told every reading, for the monitor's log.
func NewScheduler(sources []Scheduled, push func([]Result), wakes []Wake, failures func(Result)) *Scheduler {
	s := &Scheduler{push: push, wakes: wakes, failures: failures, sources: sources, stop: make(chan struct{}),
		wake: map[string]chan struct{}{}, readings: map[string]Result{}}
	for _, sc := range sources {
		s.wake[sc.Source.Name()] = make(chan struct{}, 1)
		s.readings[sc.Source.Name()] = Pending(sc.Source)
	}
	return s
}

// Start begins asking every source.
func (s *Scheduler) Start() {
	for _, sc := range s.sources {
		s.done.Add(1)
		go s.loop(sc)
	}
}

// Stop ends the loops and waits for them: a question in the middle finishes first.
func (s *Scheduler) Stop() {
	close(s.stop)
	s.done.Wait()
}

// Wake asks a source again at once. A source that keeps something between its questions (a Waker) is told, so it looks again.
// A wake that arrives while the source is being asked is kept (the channel holds one), so it is never lost.
func (s *Scheduler) Wake(name string) {
	for _, sc := range s.sources {
		if sc.Source.Name() == name {
			if w, ok := sc.Source.(Waker); ok {
				w.Woken()
			}
		}
	}
	select {
	case s.wake[name] <- struct{}{}:
	default:
	}
}

// Latest is the newest reading of each source, in the order they were given.
func (s *Scheduler) Latest() []Result {
	s.mu.Lock()
	defer s.mu.Unlock()
	latest := make([]Result, 0, len(s.sources))
	for _, sc := range s.sources {
		latest = append(latest, s.readings[sc.Source.Name()])
	}
	return latest
}

func (s *Scheduler) loop(sc Scheduled) {
	defer s.done.Done()
	name, wake := sc.Source.Name(), s.wake[sc.Source.Name()]
	for {
		select {
		case <-s.stop:
			return
		default:
		}
		select { // before asking, so a wake that arrives during the question is not lost
		case <-wake:
		default:
		}
		result := ReadSafely(sc.Source)
		if s.failures != nil {
			s.failures(result)
		}
		s.mu.Lock()
		old := s.readings[name]
		s.readings[name] = result
		s.mu.Unlock()
		for _, w := range s.wakes {
			if w.Watched == name && w.Changed(old, result) {
				s.Wake(w.Woken)
			}
		}
		s.pushMu.Lock() // the snapshot is taken inside it, so the last push shown is the newest
		s.push(s.Latest())
		s.pushMu.Unlock()
		wait := sc.Every
		if sc.Pace != nil {
			wait = sc.Pace(result)
		}
		timer := time.NewTimer(wait)
		select {
		case <-wake:
		case <-timer.C:
		case <-s.stop:
		}
		timer.Stop()
	}
}

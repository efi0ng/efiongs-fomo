package sources

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// gated is a source whose question waits for the test to let it finish, so the test decides what happens during it.
type gated struct {
	name    string
	asked   chan int
	release chan struct{}
	count   atomic.Int32
	woken   atomic.Int32
}

func newGated(name string) *gated {
	return &gated{name: name, asked: make(chan int, 100), release: make(chan struct{}, 100)}
}

func (g *gated) Name() string  { return g.name }
func (g *gated) Label() string { return g.name }
func (g *gated) Woken()        { g.woken.Add(1) }
func (g *gated) Read() (any, error) {
	n := int(g.count.Add(1))
	g.asked <- n
	<-g.release
	return n, nil
}

const patience = 5 * time.Second

func waitFor(t *testing.T, what string, ch <-chan int) int {
	t.Helper()
	select {
	case n := <-ch:
		return n
	case <-time.After(patience):
		t.Fatalf("timed out waiting for %s", what)
		return 0
	}
}

func TestAWakeDuringAQuestionIsNotLostAndASlowSourceHoldsUpNoOther(t *testing.T) {
	slow, fast, follower := newGated("slow"), newGated("fast"), newGated("follower")
	for range 100 {
		fast.release <- struct{}{}
		follower.release <- struct{}{}
	}
	var pushes sync.Mutex
	var latest []Result
	pushed := make(chan int, 100)
	push := func(r []Result) { pushes.Lock(); latest = r; pushes.Unlock(); pushed <- len(r) }
	changed := func(old, new Result) bool { return old.OK() && new.OK() && old.Value != new.Value }
	s := NewScheduler([]Scheduled{{Source: slow, Every: time.Hour}, {Source: fast, Every: time.Hour}, {Source: follower, Every: time.Hour}},
		push, []Wake{{Watched: "fast", Changed: changed, Woken: "follower"}}, nil)
	s.Start()
	defer s.Stop()

	waitFor(t, "slow's first question", slow.asked)
	waitFor(t, "fast's first question", fast.asked)
	waitFor(t, "follower's first question", follower.asked)
	for { // the pushes come from whichever source answered; wait for the one that shows fast
		waitFor(t, "a push showing fast while slow is still being asked", pushed)
		pushes.Lock()
		shown := latest[1].OK() && latest[2].OK()
		if shown && !latest[0].Pending {
			t.Errorf("slow is still being asked: %+v", latest)
		}
		pushes.Unlock()
		if shown {
			break
		}
	}

	s.Wake("slow")             // during its first question
	slow.release <- struct{}{} // the question ends; the wake kept must ask again at once
	if n := waitFor(t, "slow asked again after a wake that came during its question", slow.asked); n != 2 {
		t.Errorf("slow asked %d times", n)
	}
	if slow.woken.Load() != 1 {
		t.Error("a source that keeps something between questions is told it was woken")
	}

	s.Wake("fast") // its reading changes (1 to 2): the watched rule wakes the follower
	if n := waitFor(t, "follower asked again after fast changed", follower.asked); n != 2 {
		t.Errorf("follower asked %d times", n)
	}
	slow.release <- struct{}{}
}

func TestAPanickingSourceIsCantTellNotACrashAndAnUnavailableSaysWhy(t *testing.T) {
	boom := Named{N: "boom", L: "Boom", Do: func() (any, error) { panic("index out of range") }}
	if r := ReadSafely(boom); !r.CantTell || r.Why != "" || r.Detail == "" || r.Value != nil {
		t.Errorf("panic: %+v", r)
	}
	why := Named{N: "why", L: "Why", Do: func() (any, error) { return nil, unavailable("slot 2 has no readable state") }}
	if r := ReadSafely(why); !r.CantTell || r.Why != "slot 2 has no readable state" || r.OK() {
		t.Errorf("unavailable: %+v", r)
	}
	plain := Named{N: "plain", L: "Plain", Do: func() (any, error) { return nil, errors.New("open x: Access is denied.") }}
	if r := ReadSafely(plain); !r.CantTell || r.Why != "" || r.Detail == "" {
		t.Errorf("an error's text is for the log only: %+v", r)
	}
}

func TestTheFailureLogWritesWhenAFailureStartsChangesAndEndsNeverEveryPoll(t *testing.T) {
	var lines []string
	log := NewFailureLog(func(s string) { lines = append(lines, s) })
	failed := func(detail string) Result {
		return Result{Name: "cloud", Label: "Cloud storage", CantTell: true, Detail: detail}
	}
	for _, r := range []Result{
		Pending(boomSource()), failed("dial tcp: refused"), failed("dial tcp: refused"), failed("timeout"),
		{Name: "cloud", Label: "Cloud storage"}, {Name: "cloud", Label: "Cloud storage"},
	} {
		log.Note(r)
	}
	want := []string{"Cloud storage: can't tell\ndial tcp: refused", "Cloud storage: can't tell\ntimeout", "Cloud storage: can tell again"}
	if len(lines) != len(want) {
		t.Fatalf("lines %q", lines)
	}
	for i := range want {
		if lines[i] != want[i] {
			t.Errorf("line %d %q, want %q", i, lines[i], want[i])
		}
	}
}

func boomSource() Source { return Named{N: "cloud", L: "Cloud storage"} }

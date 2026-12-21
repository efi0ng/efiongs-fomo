package update

import (
	"fmt"
	"time"
)

// readyWithin is how long a new program has to say its window is up.
const readyWithin = time.Minute

// Swap changes the running window for another release's program.
type Swap struct {
	State  string
	Window int    // the pid of the window to replace
	OldExe string // the program that window runs, started again when the new one does not come up
	// Start starts a program apart from this one and returns its pid. End ends a process and says whether it is gone.
	Start func(program string) (pid int, err error)
	End   func(pid int) bool
	Alive func(pid int) bool
	Wait  time.Duration // readyWithin unless a test sets it
	Now   func() time.Time
	Sleep func(time.Duration)
}

// To ends the old window and starts newExe. It returns nil when the new window said it is up within the minute. Otherwise it ends the
// new program and starts the old one again, and the error says why; the old window is then the one running, whatever the error.
func (s Swap) To(newExe string) error {
	if !s.End(s.Window) {
		return fmt.Errorf("the running window could not be ended, so nothing was changed")
	}
	pid, err := s.Start(newExe)
	reason := ""
	switch {
	case err != nil:
		reason = "the new Monitor did not start: " + err.Error()
	default:
		reason = s.waitUp(pid)
	}
	if reason == "" {
		return nil
	}
	if pid != 0 && s.Alive(pid) {
		s.End(pid)
	}
	if _, err := s.Start(s.OldExe); err != nil {
		return fmt.Errorf("%s, and the old Monitor did not start again: %v", reason, err)
	}
	return fmt.Errorf("%s; the old Monitor was started again", reason)
}

// waitUp is "" when the program with this pid reports its window within the time, else why not.
func (s Swap) waitUp(pid int) string {
	wait := s.Wait
	if wait == 0 {
		wait = readyWithin
	}
	for deadline := s.Now().Add(wait); s.Now().Before(deadline); s.Sleep(250 * time.Millisecond) {
		if isReady(s.State, pid) {
			return ""
		}
		if !s.Alive(pid) {
			return "the new Monitor ended before its window was up"
		}
	}
	return fmt.Sprintf("the new Monitor did not say its window was up within %d seconds", int(wait.Seconds()))
}

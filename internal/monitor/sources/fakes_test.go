package sources

import (
	"strings"
	"sync"
	"time"
)

var now = time.Date(2026, 12, 4, 10, 8, 0, 0, time.UTC)

// fakeGit answers a command by its arguments ("show origin/x:y"); an unanswered command fails. It records every command that
// got to it.
type fakeGit struct {
	mu      sync.Mutex
	answers map[string]string // "args" -> output; the code is 0
	failing map[string]bool   // "args" -> code 1
	calls   []string
}

func (f *fakeGit) run(_ string, args ...string) (int, string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := strings.Join(args, " ")
	f.calls = append(f.calls, key)
	if out, ok := f.answers[key]; ok && !f.failing[key] {
		return 0, out
	}
	return 1, "fatal: " + key
}

// store is the fake as the bucket's cistore: "get ci-logs/x" answers like "show" does.
func (f *fakeGit) store(args ...string) (int, string) { return f.run("", args...) }

func alive(pids ...int) func(int) bool {
	return func(pid int) bool {
		for _, p := range pids {
			if p == pid {
				return true
			}
		}
		return false
	}
}

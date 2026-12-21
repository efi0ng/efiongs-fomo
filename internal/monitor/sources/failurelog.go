package sources

import (
	"strings"
	"sync"
)

// FailureLog writes why a source could not tell, in full (the window only says "can't tell"): when a failure starts, when it
// changes, and when it ends, never once a poll, so the file stays readable. Line is the monitor's own rotating log.
type FailureLog struct {
	line    func(string)
	mu      sync.Mutex
	failing map[string]string // source name -> the key of the failure last written
}

// NewFailureLog writes through line.
func NewFailureLog(line func(string)) *FailureLog {
	return &FailureLog{line: line, failing: map[string]string{}}
}

// failureKey is what tells one failure from another: the failure's own last line, else its reason.
func failureKey(r Result) string {
	lines := strings.Split(strings.TrimSpace(firstNonEmpty(r.Detail, r.Why)), "\n")
	if last := strings.TrimSpace(lines[len(lines)-1]); last != "" {
		return last
	}
	return "no reason given"
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// Note writes a source's reading to the log if it started failing, failed differently or recovered.
func (f *FailureLog) Note(r Result) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case r.OK():
		if _, was := f.failing[r.Name]; was {
			delete(f.failing, r.Name)
			f.line(r.Label + ": can tell again")
		}
	case r.CantTell:
		if key := failureKey(r); f.failing[r.Name] != key {
			f.failing[r.Name] = key
			f.line(r.Label + ": can't tell\n" + strings.TrimSpace(firstNonEmpty(r.Detail, r.Why)))
		}
	}
}

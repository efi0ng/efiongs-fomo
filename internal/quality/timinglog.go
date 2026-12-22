package quality

import (
	"encoding/json"
	"fmt"
	"strings"
)

// The outcomes of a test line of the timing log, the neutral file a project's runner writes (see the quality card).
const (
	TestPassed  = "passed"
	TestFailed  = "failed"
	TestError   = "error"
	TestSkipped = "skipped"
)

// RunLine is the timing log's one `run` line. A field the runner leaves out, or writes as another kind, is empty.
type RunLine struct {
	Failures  *int   // the runner's own count of failed and errored tests, including any it could not record as a test line
	Host      string // empty: local
	Scope     string // empty: full
	Selection string // the project's words for a run that chose its tests by mark
	Full      *bool  // `full` (else `full_suite`): false marks a run that was not the whole suite; nil when the log does not say
}

// TestRecord is one `test` line.
type TestRecord struct {
	ID                    string
	Outcome               string
	Setup, Call, Teardown float64
	Markers               []string
}

// TimingLog is a parsed timing log: its run line (nil when it has none) and every test line, skipped ones included.
type TimingLog struct {
	Run   *RunLine
	Tests []TestRecord
}

// ParseTiming reads a timing log's text. A bad line, a line without a type, or a test line that was not skipped and
// lacks its outcome, id or times is an error. A log with no run line or no markers parses as well.
func ParseTiming(text string) (*TimingLog, error) {
	log := &TimingLog{}
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var rec map[string]json.RawMessage
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			return nil, err
		}
		var kind string
		if err := json.Unmarshal(rec["type"], &kind); err != nil {
			return nil, fmt.Errorf("a record without a type")
		}
		switch kind {
		case "run":
			if log.Run == nil {
				log.Run = runLine(rec)
			}
		case "test":
			t, err := testRecord(rec)
			if err != nil {
				return nil, err
			}
			log.Tests = append(log.Tests, t)
		}
	}
	return log, nil
}

// field decodes rec[key] into into; false when it is absent or of another kind.
func field(rec map[string]json.RawMessage, key string, into any) bool {
	raw, ok := rec[key]
	return ok && json.Unmarshal(raw, into) == nil
}

func runLine(rec map[string]json.RawMessage) *RunLine {
	run := &RunLine{}
	var n int
	if field(rec, "failures", &n) {
		run.Failures = &n
	}
	field(rec, "host", &run.Host)
	field(rec, "scope", &run.Scope)
	var full bool
	if field(rec, "full", &full) || field(rec, "full_suite", &full) {
		run.Full = &full
	}
	// A log from before `selection` named the run's mark expression as mark_expr.
	if !field(rec, "selection", &run.Selection) {
		field(rec, "mark_expr", &run.Selection)
	}
	return run
}

func testRecord(rec map[string]json.RawMessage) (TestRecord, error) {
	var t TestRecord
	if err := json.Unmarshal(rec["outcome"], &t.Outcome); err != nil {
		return t, fmt.Errorf("a test record without an outcome")
	}
	switch t.Outcome {
	case TestPassed, TestFailed, TestError, TestSkipped:
	default:
		return t, fmt.Errorf("a test record with the outcome %q, which is none of %s, %s, %s, %s", t.Outcome, TestPassed, TestFailed, TestError, TestSkipped)
	}
	field(rec, "markers", &t.Markers)
	if t.Outcome == TestSkipped {
		field(rec, "id", &t.ID)
		return t, nil
	}
	for key, into := range map[string]any{"id": &t.ID, "setup": &t.Setup, "call": &t.Call, "teardown": &t.Teardown} {
		if err := json.Unmarshal(rec[key], into); err != nil || string(rec[key]) == "null" { // null decodes as 0: a time nobody measured
			return t, fmt.Errorf("a test record without %s", key)
		}
	}
	return t, nil
}

// RunHost is the machine the run came from: the run line's host, else the one a result.json beside the log names, else local.
func RunHost(run *RunLine, resultHost string) string {
	switch {
	case run != nil && run.Host != "":
		return run.Host
	case resultHost != "":
		return resultHost
	}
	return "local"
}

// RunScope is the landing scope the run was made under; a log without one is full.
func RunScope(run *RunLine) string {
	if run != nil && run.Scope != "" {
		return run.Scope
	}
	return "full"
}

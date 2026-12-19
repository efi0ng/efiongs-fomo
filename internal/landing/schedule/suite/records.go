package suite

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/landing"
)

const (
	scheduledFolder = "scheduled"
	attemptsFolder  = "attempts"
	// only are the files of scheduled/ the task reads: not each run's whole record.
	only = "job.json,filing.json," + attemptsFolder + "/*.json"
	// scan is how many of the scheduler's newest runs are read when looking for the latest verdict.
	scan = 30
	// recheck is how often a day still without an attempt looks again at whether the target moved.
	recheck = 10 * time.Minute
)

var runIDRe = regexp.MustCompile(`^\d{8}-\d{6}-`)

// verdicts are the outcomes of a run that finished: the others did not run to a verdict.
var verdicts = append([]string{"verified"}, landing.RedOutcomes...)

const red = "suite_red"

// filing is scheduled/<run id>/filing.json: the issue a red run was filed as, or the note of why it was not.
type filing struct {
	Issue *string `json:"issue"`
	Note  string  `json:"note,omitempty"`
}

func (f *filing) same(o *filing) bool {
	if f == nil || o == nil {
		return f == o
	}
	return f.Note == o.Note && (f.Issue == nil) == (o.Issue == nil) && (f.Issue == nil || *f.Issue == *o.Issue)
}

// verdict is a scheduled run that reached one.
type verdict struct {
	runID, head, outcome string
	tests                []string // the tests that failed twice and are not accepted known flaky; none for a run that could not judge
	filing               *filing
	target, cause        string
	commit               string // the commit the run tested: the known-flaky list is read as it has it
	judged               string // the UTC day the run was judged: known-flaky entries expire by it, not by the day of the filing
	record               *landing.Document
	recorded             bool // the record is on the log store (false for a run made here, until the filing step has written it)
	split                *split
}

// split is the failed tests told apart once the known-flaky list was read: not judged again.
type split struct{ escaped, flaky []string }

func (v *verdict) red() bool   { return v.outcome == red }
func (v *verdict) filed() bool { return v.filing != nil && v.filing.Issue != nil }

// verdictOf is the verdict in a job record, nil when the run did not reach one: a finished outcome with a readable
// result (result_read: a red exit with no result is a failed attempt, not a verdict).
func verdictOf(d landing.Document, f *filing, target string) *verdict {
	if !slices.Contains(verdicts, d.Outcome) || d.RunID == nil || *d.RunID == "" || d.ResultRead == nil || !*d.ResultRead {
		return nil
	}
	var named []string
	// a test failed twice only when the rerun ran and said so (the suite's "tests failed" status); after a timeout, a
	// collection error or no rerun the judge has nothing to name, whatever a rerun list holds
	if d.RerunRC != nil && *d.RerunRC == 1 {
		for _, t := range d.RerunFailed {
			if !slices.Contains(d.FlakyAccepted, t) {
				named = append(named, t)
			}
		}
	}
	if d.Target != "" {
		target = d.Target
	}
	v := &verdict{runID: *d.RunID, outcome: d.Outcome, tests: named, filing: f, target: target, recorded: true,
		cause: strings.Join(nonEmpty(causeText(d.Cause), d.Message), "; ")}
	v.head = deref(d.BranchHead)
	if v.commit = deref(d.Commit); v.commit == "" {
		v.commit = v.head
	}
	v.judged = d.StartedUTC[:min(10, len(d.StartedUTC))]
	record := d
	v.record = &record
	return v
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func nonEmpty(parts ...string) []string {
	var out []string
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// copyOf reads the synced copy of scheduled/.
type copyOf string

func (c copyOf) show(parts ...string) ([]byte, bool) {
	data, err := os.ReadFile(filepath.Join(append([]string{string(c), scheduledFolder}, parts...)...))
	return data, err == nil
}

// runIDs are the ids of every run under scheduled/ (the scheduler's and hand-run trials), newest first.
func (c copyOf) runIDs() []string {
	entries, _ := os.ReadDir(filepath.Join(string(c), scheduledFolder))
	var ids []string
	for _, e := range entries {
		if e.IsDir() && runIDRe.MatchString(e.Name()) {
			ids = append(ids, e.Name())
		}
	}
	slices.Sort(ids)
	slices.Reverse(ids)
	return ids
}

// own is the job record of a run the scheduler made, nil for a hand-run verify-only record.
func (c copyOf) own(runID string) *landing.Document {
	data, ok := c.show(runID, "job.json")
	var d landing.Document
	if !ok || json.Unmarshal(data, &d) != nil || !d.Scheduled {
		return nil
	}
	return &d
}

func (c copyOf) filingOf(runID string) *filing {
	data, ok := c.show(runID, "filing.json")
	var f filing
	if !ok || json.Unmarshal(data, &f) != nil {
		return nil
	}
	return &f
}

// verdicts are the scheduler's own runs that reached a verdict among the newest scan, newest first. Hand-run trials are
// left out before the count, so they cannot push a scheduled run out of view.
func (c copyOf) verdicts(target string) []*verdict {
	found, _ := c.scanned(target)
	return found
}

// scanned is the verdicts of the newest scan runs, and the reds further back whose filing record says no issue was made:
// those still wait for a filing, however many runs came since.
func (c copyOf) scanned(target string) (found, waiting []*verdict) {
	seen := 0
	for _, id := range c.runIDs() {
		d := c.own(id)
		if d == nil {
			continue
		}
		seen++
		f := c.filingOf(id)
		v := verdictOf(*d, f, target)
		switch {
		case v == nil:
		case seen <= scan:
			found = append(found, v)
		case v.red() && f != nil && !v.filed():
			waiting = append(waiting, v)
		}
	}
	return found, waiting
}

func (c copyOf) attempted(day string) bool {
	_, ok := c.show(attemptsFolder, day+".json")
	return ok
}

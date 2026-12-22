package quality

import (
	"fmt"
	"sort"
	"strings"
)

// The status of a new test's timing record.
const (
	NewOK     = "ok"
	NewOver   = "OVER"
	NewFailed = "failed"
	NewNotRun = "not run"
)

// NewTestResult is the judgement of the timing records of the new tests: a line per recorded test and what stops a
// final submit.
type NewTestResult struct {
	Lines    []string
	Problems []string
}

// newRecord is the record that stands for a new test, and how a failed one came to stand.
type newRecord struct {
	rec TestRecord
	why string
}

func failedTest(t TestRecord) bool { return t.Outcome == TestFailed || t.Outcome == TestError }

// recordsOf are the records of the test function id: itself and its parametrized cases.
func recordsOf(id string, tests []TestRecord) []TestRecord {
	var found []TestRecord
	for _, t := range tests {
		if t.ID == id || strings.HasPrefix(t.ID, id+"[") {
			found = append(found, t)
		}
	}
	return found
}

// JudgeNewTests judges the new tests ids by the timing log of the run that ran them. A failed test stands as passed when
// the rerun's timing log (nil when none was made) records it passing; otherwise the failure stands and says how. A test
// over its limit (approved time, else budget; setup is not counted), failed, or without a record stops a final submit; a
// skipped one does not. The advice names the approved-slow file of the settings.
func (s *Settings) JudgeNewTests(limits *Limits, ids []string, log, rerun *TimingLog) NewTestResult {
	var res NewTestResult
	failedCount := 0
	for _, t := range log.Tests {
		if failedTest(t) {
			failedCount++
		}
	}
	var records []newRecord
	for _, id := range ids {
		found := recordsOf(id, log.Tests)
		if len(found) == 0 {
			res.Problems = append(res.Problems, id+" was not collected: no timing record (is it deselected or in a file the runner does not collect?)")
		}
		for _, rec := range found {
			if failedTest(rec) {
				records = append(records, afterRerun(rec, rerun, failedCount))
			} else {
				records = append(records, newRecord{rec: rec})
			}
		}
	}
	sort.SliceStable(records, func(i, j int) bool { return records[i].rec.ID < records[j].rec.ID })
	for _, n := range records {
		status, limit := NewOK, limits.For(n.rec.ID, n.rec.Markers)
		switch {
		case failedTest(n.rec):
			status = NewFailed
		case n.rec.Outcome == TestSkipped:
			status = NewNotRun
		case n.rec.Call > limit:
			status = NewOver
		}
		res.Lines = append(res.Lines, fmt.Sprintf("new test %-7s %6.2f s of %g s  %s", status, n.rec.Call, limit, n.rec.ID))
		switch status {
		case NewOver:
			res.Problems = append(res.Problems, fmt.Sprintf("%s ran %.2f s, over its %g s cap: make it faster, or ask the owner to approve an exception in %s",
				n.rec.ID, n.rec.Call, limit, s.SlowApproved))
		case NewFailed:
			res.Problems = append(res.Problems, fmt.Sprintf("%s %s: fix it", n.rec.ID, n.why))
		}
	}
	return res
}

// afterRerun is the record that stands for a failed test after its rerun: the rerun's, when it shows the test passed.
func afterRerun(first TestRecord, rerun *TimingLog, failedCount int) newRecord {
	if rerun == nil {
		if failedCount > RerunCap {
			return newRecord{first, fmt.Sprintf("failed (more than %d failed, so none was rerun)", RerunCap)}
		}
		return newRecord{first, "failed"}
	}
	var again *TestRecord
	for i := range rerun.Tests {
		if rerun.Tests[i].ID == first.ID {
			again = &rerun.Tests[i]
		}
	}
	switch {
	case again != nil && again.Outcome == TestPassed:
		return newRecord{rec: *again}
	case again != nil && failedTest(*again):
		return newRecord{*again, "failed on the rerun too"}
	}
	return newRecord{first, "failed, and the rerun did not show it passing"}
}

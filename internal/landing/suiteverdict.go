package landing

import (
	"slices"

	"github.com/efi0ng/efiongs-fomo/internal/quality"
)

// THE SUITE VERDICT. A pod that does not judge its own suite leaves the suite's timing log (SuiteLogName), the rerun's
// (RerunLogName, when it reran) and the exit statuses in result.json (suite_rc, rerun_rc, rerun_s), and marks the
// result with judged_by = "landing". The landing judges them here, after the pod, with the merged commit's known-flaky
// list: the pod never runs the package, and the branch gives it no power, since the merged tree writes only the logs.
//
// A suite is green when its status is 0, or when it ended by failing tests (the project's tests-failed status) with
// every failure recorded and each one excused: it passed on the rerun, or the rerun left it on the known-flaky list
// with the accept label and an entry that has not expired. Every other end is red: a missing or unreadable status, a
// time limit, a crash, a failure the runner counted and the log does not name. This mirrors what the pods judged
// before, never loosening it.
const (
	SuiteLogName = quality.SuiteLogFile
	RerunLogName = quality.RerunLogFile
	// judgedBy is the member a pod writes when it leaves the verdict to the landing; judgedByLanding is its value.
	judgedBy        = "judged_by"
	judgedByLanding = "landing"
	// suiteExcused is the landing's own verdict in the result it judges; a pod's own value is dropped.
	suiteExcused = "suite_excused"
)

// suiteFacts is everything the verdict rests on. A nil log is a file that is missing or unreadable.
type suiteFacts struct {
	SuiteRC, RerunRC *int // nil: no status, or not a number: never read as 0
	Suite, Rerun     *quality.TimingLog
	RerunLogPresent  bool
	TestsFailed      int             // the project's tests-failed status; 0 when its settings could not be read, so no status is one
	Flaky            []quality.Flaky // nil when the list is empty or could not be read: nothing is excused
	Accept           bool
	Today            string // the landing's UTC date, YYYY-MM-DD
}

// expiredEntry is a known-flaky entry that ran out on a failure, with its last day.
type expiredEntry struct {
	Test    string `json:"test"`
	Expired string `json:"expired"`
}

// suiteVerdict is the verdict and the members of the result it gives.
type suiteVerdict struct {
	Green                                      bool
	Failed, Accepted, RerunPassed, RerunFailed []string
	Expired                                    []expiredEntry
	Reran                                      bool // the rerun's members are written
}

// judgeSuite is the rule above.
func judgeSuite(f suiteFacts) suiteVerdict {
	v := suiteVerdict{}
	if f.SuiteRC == nil {
		return v
	}
	if *f.SuiteRC == 0 {
		v.Green = true
		return v
	}
	var ids []string
	complete := false
	if f.Suite != nil {
		ids, _, complete = f.Suite.Failures()
	}
	v.Failed = ids
	if *f.SuiteRC != f.TestsFailed || !complete {
		_, v.Expired = f.split(ids)
		return v
	}
	rerun := quality.RerunIDs(f.Suite, *f.SuiteRC, f.TestsFailed, quality.RerunCap)
	if len(rerun) == 0 || (f.RerunRC == nil && !f.RerunLogPresent) { // no rerun counts: the suite alone, as it was judged without one
		blocking, expired := f.split(ids)
		v.Expired = expired
		if f.Accept && len(blocking) == 0 {
			v.Green, v.Accepted = true, ids
		}
		return v
	}
	v.Reran = true
	if f.RerunRC == nil { // a rerun with no status is a rerun that did not finish judging
		return v
	}
	rrc := *f.RerunRC
	// The failures the rerun's log records are read whatever its status: a status of 0 does not clear a failed record.
	var named []string
	namedKnown := false // every failure the status counts is recorded: the one case a failed rerun can be excused
	if f.Rerun != nil {
		var complete bool
		named, _, complete = f.Rerun.Failures()
		namedKnown = rrc == f.TestsFailed && complete
	}
	var passed, twice []string
	if (rrc == 0 && f.Rerun != nil) || namedKnown {
		shown := passedIDs(f.Rerun)
		for _, id := range rerun {
			if shown[id] && !slices.Contains(named, id) {
				passed = append(passed, id)
			} else {
				twice = append(twice, id)
			}
		}
	}
	unknown := slices.DeleteFunc(slices.Clone(named), func(t string) bool { return slices.Contains(rerun, t) }) // a failure only the rerun has is nobody's to excuse
	v.RerunPassed = passed
	green := rrc == 0 && len(passed) == len(rerun) && len(unknown) == 0
	if !green {
		blocking, expired := f.split(twice)
		v.Expired = expired
		twice = append(twice, unknown...)
		if f.Accept && namedKnown && len(twice) > 0 && len(blocking) == 0 && len(unknown) == 0 {
			green, v.Accepted = true, twice
		}
	}
	v.Green, v.RerunFailed = green, twice
	return v
}

func passedIDs(log *quality.TimingLog) map[string]bool {
	passed := map[string]bool{}
	if log != nil {
		for _, t := range log.Tests {
			if t.Outcome == quality.TestPassed {
				passed[t.ID] = true
			}
		}
	}
	return passed
}

// split is the failures the list does not excuse, and those among them whose entry ran out: an entry excuses through its
// date plus 28 days, by the landing's UTC date. A test with several entries is excused by any that has not expired.
func (f suiteFacts) split(failed []string) (blocking []string, expired []expiredEntry) {
	known, ranOut := map[string]bool{}, map[string]string{}
	for _, e := range f.Flaky {
		last, err := e.LastDay()
		switch {
		case err != nil:
		case f.Today <= last:
			known[e.Test] = true
		default:
			ranOut[e.Test] = last
		}
	}
	for _, t := range failed {
		if !known[t] {
			blocking = append(blocking, t)
			if last, ok := ranOut[t]; ok {
				expired = append(expired, expiredEntry{Test: t, Expired: last})
			}
		}
	}
	return blocking, expired
}

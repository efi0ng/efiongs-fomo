package quality

// RerunCap is the most failed tests a run may have for the project to rerun them: more is a broken run, not a flaky test.
const RerunCap = 15

// Failures are the distinct ids (recorded counts the lines, a test may have two) of the failed and errored tests of a timing log, in order. Complete is true only when
// the run line's own count of failures equals the number of failed and error lines and is not zero: a log with no run
// line or no count, or one that recorded fewer (or more) than the runner counted, cannot show that every failure is named.
func (l *TimingLog) Failures() (ids []string, recorded int, complete bool) {
	seen := map[string]bool{}
	for _, t := range l.Tests {
		if t.Outcome == TestFailed || t.Outcome == TestError {
			recorded++
			if !seen[t.ID] {
				seen[t.ID] = true
				ids = append(ids, t.ID)
			}
		}
	}
	return ids, recorded, l.Run != nil && l.Run.Failures != nil && *l.Run.Failures == recorded && recorded > 0
}

// RerunIDs are the ids of the failed and errored tests of a timing log that a project may rerun after its suite ended
// with status. There are none unless the status is the tests-failed status, every failure is recorded (Failures) and
// there are at most limit of them. The verdict and `quality rerun-ids` both ask this, so they cannot differ.
func RerunIDs(log *TimingLog, status, testsFailedStatus, limit int) []string {
	if status != testsFailedStatus {
		return nil
	}
	ids, recorded, complete := log.Failures()
	if !complete || recorded > limit {
		return nil
	}
	return ids
}

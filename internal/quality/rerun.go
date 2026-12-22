package quality

// RerunCap is the most failed tests a run may have for the project to rerun them: more is a broken run, not a flaky test.
const RerunCap = 15

// RerunIDs are the ids of the failed and errored tests of a timing log that a project may rerun after its suite ended
// with status. There are none unless the status is the tests-failed status, every failure is recorded (the failed and
// error lines number the run line's failures; a log with no run line or no count cannot show that, so it gives none) and there are at most
// limit of them and at least one. The verdict and `quality rerun-ids` both ask this, so they cannot differ.
func RerunIDs(log *TimingLog, status, testsFailedStatus, limit int) []string {
	if status != testsFailedStatus {
		return nil
	}
	var ids []string
	seen := map[string]bool{}
	recorded := 0
	for _, t := range log.Tests {
		if t.Outcome == TestFailed || t.Outcome == TestError {
			recorded++
			if !seen[t.ID] {
				seen[t.ID] = true
				ids = append(ids, t.ID)
			}
		}
	}
	if log.Run == nil || log.Run.Failures == nil || *log.Run.Failures != recorded {
		return nil
	}
	if recorded > limit {
		return nil
	}
	return ids
}

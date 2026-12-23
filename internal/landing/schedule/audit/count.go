package audit

import (
	"slices"

	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule"
)

const (
	resultFailed   = "failed"
	resultConflict = "conflict" // its pull request was closed because it conflicts with the target: nobody's failure
	resultOK       = "ok"
	resultStopped  = "stopped" // the record the task writes when it files the stop
)

// States of a job that say nothing about the audit: the box was stopped or the service restarted.
var idleStates = []string{"stopped", "unknown"}

// skipped says whether the count of failed runs passes over the record: a run that was lost, refused (a full pool, a
// refused login, a cap) or still going on, or whose job the box stopped, proves nothing about the audit.
func skipped(r schedule.Record) bool {
	switch r.Str("result") {
	case schedule.ResultLost, schedule.ResultRefused, schedule.ResultRunning:
		return true
	}
	return slices.Contains(idleStates, r.Str("job_state"))
}

// tally reads the records, newest first: the failed runs in a row at their head (a skipped run is passed over,
// anything else ends the count), or, when the newest record that is not skipped is the one that filed the stop, that
// record and no failures (the count starts again after the stop).
func tally(records []schedule.Record) (failed []schedule.Record, stop schedule.Record) {
	replaced := map[int]bool{} // pull requests a later failed record closed: their ok record was not the end of a good run
	for _, r := range records {
		switch {
		case skipped(r):
		case r.Str("result") == resultOK && replaced[whole(r["pr"])] && whole(r["pr"]) != 0:
		case r.Str("result") == resultConflict: // not a failure, and it makes its ok record no good run: the count stays as it was
			replaced[whole(r["pr"])] = true
		case r.Str("result") == resultFailed:
			failed = append(failed, r)
			replaced[whole(r["pr"])] = true
		case r.Str("result") == resultStopped && len(failed) == 0:
			return nil, r
		default:
			return failed, nil
		}
	}
	return failed, nil
}

// Package suite is the scheduled full suite of a project, as a Task of the scheduler: the whole suite of the target
// branch, run as a job once a day from a set UTC hour and only when the target moved since the last verdict, and the
// one issue a red run files.
//
// The records on the log store are the only memory that outlives the process: the job's own record
// (scheduled/<run id>/job.json, written by `landing suite`), the day's attempt (scheduled/attempts/<day>.json, written
// only when absent: "exists" means another host took the day) and the filing (scheduled/<run id>/filing.json).
//
//   - At most one attempt a day, whatever its outcome. A run that ended with no readable result is no verdict for its
//     commit: the day is used up and the next day tries again, even if the target has not moved.
//   - Only the scheduler's own runs count (their record says "scheduled": true); a suite run by hand is under
//     scheduled/ too, but is neither a verdict nor an attempt.
//   - Only suite_red is filed. A red static check or time gate is recorded and not filed.
//   - A filing that fails is tried again from the record, never by a new run, and a lasting failure of the tracker
//     holds nothing else up. An issue the tracker gave is kept as a receipt until it is on the log store, and only that
//     write is tried again.
//   - The known-flaky list is read as the tested commit has it, as of the day the run was judged, never the day of the
//     filing.
//   - Every call to git, the log store and the tracker has the daemon's 30-second limit.
package suite

// Package check is a project's own scheduled check, as a Task of the scheduler: a command of the project's factory.toml
// ([[daemon.check]]) that runs as a job, prints what it found, and an issue for each new set of findings.
//
// The job is `landing scheduled-check NAME` on the project's product box: it runs the command in the installed release and
// leaves its answer in the check's folder NAME/job.json (cleared at each run). The command prints one JSON object, {"summary": "...", "finding": {"key",
// "title", "text"}} with the finding left out or null when nothing was found; any other output or exit status is a
// failed check. The daemon's Task reads the answer once the job has ended:
//
//   - Nothing found: the record is ok, and the set filed last is forgotten.
//   - A finding: the record is gone. A set not yet filed files one issue, its text ending with the lines
//     "Check: `<name>`" and "Set: `<key>`", which find it again (an older issue with no check line counts when its title is the set's);
//     nothing is filed while the same set is open or was filed last.
//   - A failed check files nothing and changes nothing: the set filed last stays.
//   - A filing that fails keeps the set it was given (key, title, text) and is tried again on every pass with that set,
//     never by a new check. The record says failed. While a set waits, no new check starts.
//
// The set filed last and the one waiting are D/NAME-filed.json, beside the job's folder, which the job clears. Every call
// to the tracker has the daemon's 30-second limit.
package check

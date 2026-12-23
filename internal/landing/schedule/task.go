package schedule

import (
	"context"
	"fmt"
	"path"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
)

// Task is what a schedule does beyond starting a job once in its period: a rule for when it is due, its own claim, and
// what its ended job made of the run. A schedule with no Task is due when its period has passed and its run is ok on
// exit status 0. One Task serves one schedule, so it may keep what it read between passes.
type Task interface {
	// Look is called every pass, before anything else and whatever else is going on: it reads what it needs and
	// retries what failed. A line, or "".
	Look(ctx context.Context, now time.Time) string
	// Due says whether the run starts now, beyond the period having passed. It is asked before the day is claimed.
	Due(ctx context.Context, now time.Time) bool
	// Claim is the day's claim: its key below the project's place in the log store, and its text. It is written only when
	// absent. An empty key leaves the scheduler's plain claim (sweep-days/<name>/<day>.json).
	Claim(now time.Time) (key, text string)
	// Begun is called once the day's claim is ours, before the run's record is written: the day is used up.
	Begun(now time.Time)
	// Finish is what the ended job made of the run. It may fail: the record then says failed.
	Finish(ctx context.Context, job daemon.Job, now time.Time) (Outcome, error)
}

// Starter is a Task that starts its job with arguments (the kind's own settings say which pass). Asked once the day is
// claimed, so a task may keep what it chose for the run.
type Starter interface {
	Arguments(now time.Time) []string
}

// Blocker is a Task that knows a reason the run it finds due cannot start now (nothing to rent, a limit reached). The
// reason is recorded once as a refused run, which leaves the period free, and asked again every pass; "" lets the run go on.
type Blocker interface {
	Blocked(ctx context.Context, now time.Time) string
}

// Outcome is how a run ended: the record's result word, the figures it keeps and the line the daemon says.
type Outcome struct {
	Result string
	Cost   any    // a JSON value for cost_usd, or nil
	Ref    string // the run's id in the project's own records
	Line   string
	Fields map[string]any // named fields added to the run's record; the record's own keys cannot be replaced
}

// finish asks the task for the ended job's outcome; a crash is a failed run, not a daemon that asks again each pass.
func (s *Scheduler) finish(ctx context.Context, t Task, sw daemon.Schedule, job daemon.Job) (end Record, line string) {
	failed := func(why any) (Record, string) {
		return Record{"result": resultFailed, "ref": job.ID}, fmt.Sprintf("%s: could not finish: %v", sw.Name, why)
	}
	defer func() {
		if crash := recover(); crash != nil {
			end, line = failed(crash)
		}
	}()
	out, err := t.Finish(ctx, job, s.Now().UTC())
	if err != nil {
		return failed(err)
	}
	end = Record{}
	for k, v := range out.Fields {
		end[k] = v
	}
	end["result"], end["cost_usd"], end["ref"] = out.Result, out.Cost, nil
	if out.Ref != "" {
		end["ref"] = out.Ref
	}
	if out.Line == "" {
		return end, fmt.Sprintf("%s: %s", sw.Name, out.Result)
	}
	return end, out.Line
}

// Again marks the record of a rerun that started in a day the schedule had already used: the task counts them.
const Again = "again"

// Rerun is a start the task wants beyond the schedule's period and day. Fields are added to its record and its claim. An
// extra start (the day already used) is claimed by Key (below the project's place in the log store) and its job id ends
// with Job.
type Rerun struct {
	Key, Job string
	Fields   map[string]any
}

// Rerunner is a Task that can start again at once. Rerun is asked every pass before Due; extra is true when an attempt
// already began in the UTC day, so the start would be one beyond the schedule's own (with none, the rerun is the day's run,
// the period or not). abandoned says a claim of an earlier rerun was found with no record for long enough to be passed
// over. Its holds are the task's.
type Rerunner interface {
	Rerun(ctx context.Context, now time.Time, extra bool, abandoned func(key string) bool) (Rerun, bool)
}

// ClaimKey is the key below the project's place in the log store of a claim file of the schedule.
func ClaimKey(name, file string) string { return path.Join(claimsFolder, name, file) }

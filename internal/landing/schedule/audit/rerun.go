package audit

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule"
)

// RerunsADay is the most reruns the scheduler starts in a UTC day beyond the day's scheduled run (owner, 2026-12-23): at
// most RerunsADay+1 paid passes a day.
const RerunsADay = 3

// dropped is the pull request a conflict closed and the card it audited.
type dropped struct {
	pr   int
	card string
	run  string // the conflict record's run id
}

// conflict is the newest conflict record with no run after it. A lost or refused record, or the stop's, is no run: the
// conflict stays due, and the day's cap bounds how often. A conflict whose ok run was never recorded has no card: it
// makes no rerun, so the plain pick runs.
func (t *Task) conflict() (dropped, bool) {
	for _, r := range t.history { // newest first
		switch r.Str("result") {
		case resultConflict:
			d := dropped{pr: whole(r["pr"]), card: r.Str("card"), run: r.Str("run_id")}
			return d, d.pr != 0 && d.card != ""
		case schedule.ResultLost, schedule.ResultRefused, resultStopped:
		default:
			return dropped{}, false
		}
	}
	return dropped{}, false
}

// rerunsOn counts the reruns the scheduler started in the UTC day beyond its scheduled run, whatever they ended as: a lost
// one may have leased a pod and a refused one would restart at every pass. Read from the records, so a restart keeps it.
func (t *Task) rerunsOn(now time.Time) int {
	today := now.UTC().Truncate(24 * time.Hour)
	return len(slices.DeleteFunc(slices.Clone(t.history), func(r schedule.Record) bool {
		started, ok := schedule.StartedDay(r)
		again, _ := r[schedule.Again].(bool)
		return !again || !ok || !started.Equal(today)
	}))
}

// Rerun is due for the newest conflict with no run after it, whenever the UTC day's cap allows and nothing holds an audit:
// no stop issue, no audit pull request, no open issue on its card. extra says an attempt already began in the day. A claim
// the scheduler found with no record and passes over (abandoned) does not count as a rerun: the next attempt is claimed.
func (t *Task) Rerun(ctx context.Context, now time.Time, extra bool, abandoned func(key string) bool) (schedule.Rerun, bool) {
	t.rerun = nil
	if t.dirty { // a run began or ended: Look acts on its record first, next pass
		return schedule.Rerun{}, false
	}
	if !t.clear(ctx, now) {
		return schedule.Rerun{}, false
	}
	d, found := t.conflict()
	if !found || slices.Contains(t.skip(), d.card) {
		return schedule.Rerun{}, false
	}
	if !t.after(now) { // a run id is a second: the rerun's record must sort after the newest, or it replaces it
		return schedule.Rerun{}, false
	}
	used := t.rerunsOn(now)
	if extra && used >= RerunsADay {
		return schedule.Rerun{}, false
	}
	t.rerun = &d
	attempt := used + 1
	key := func() string {
		return schedule.ClaimKey(t.Name, fmt.Sprintf("%s-rerun-%s-%d.json", now.UTC().Format("2006-01-02"), d.run, attempt))
	}
	for abandoned(key()) {
		attempt++
	}
	return schedule.Rerun{
		Key:    key(),
		Job:    fmt.Sprintf("-rerun-%d", attempt),
		Fields: map[string]any{"rerun": d.pr},
	}, true
}

// after says a run starting at now has a run id later than every record's: one that is not would replace a record.
func (t *Task) after(now time.Time) bool {
	id := schedule.RunID(now)
	return !slices.ContainsFunc(t.history, func(r schedule.Record) bool { return r.Str("run_id") >= id })
}

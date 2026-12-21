package schedule

import (
	"context"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
)

// pickyTask is a task that is blocked for a reason, starts its job with arguments and adds fields to the record.
type pickyTask struct {
	blocked string
	args    []string
}

func (pickyTask) Look(context.Context, time.Time) string       { return "" }
func (pickyTask) Due(context.Context, time.Time) bool          { return true }
func (pickyTask) Claim(time.Time) (string, string)             { return "", "" }
func (pickyTask) Begun(time.Time)                              {}
func (t *pickyTask) Blocked(context.Context, time.Time) string { return t.blocked }
func (t *pickyTask) Arguments(time.Time) []string              { return t.args }
func (pickyTask) Finish(context.Context, daemon.Job, time.Time) (Outcome, error) {
	return Outcome{Result: "ok", Fields: map[string]any{"cards": 2, "pr": "#7", "result": "not this"}}, nil
}

// Claim: a due run the task cannot start is recorded once as refused with its reason and leaves the period free; once
// it can, the job starts with the task's arguments, and the task's fields reach the ended record without replacing
// the record's own keys.
func TestABlockedDueRunIsRefusedOnceThenStartsWithArgumentsAndFields(t *testing.T) {
	r := newRig(t, sw("audit", 1))
	task := &pickyTask{blocked: "no pod", args: []string{"run-1", "card-a"}}
	r.s.Tasks = map[string]Task{"audit": task}
	r.tick()
	r.tick()
	equal(t, "records", r.store.results(".", "audit"), []string{"refused"})
	if len(r.jobs.started) != 0 {
		t.Fatalf("a blocked run started %v", r.jobs.started)
	}
	task.blocked = ""
	r.now = r.now.Add(time.Minute) // a new run id: the refused record is kept
	r.tick()
	if !reflect.DeepEqual(r.jobs.startedArgs, [][]string{{"run-1", "card-a"}}) {
		t.Fatalf("arguments %v", r.jobs.startedArgs)
	}
	zero := 0
	j := r.jobs.jobs["audit-run-20261219"]
	j.State, j.ExitCode = "ended", &zero
	r.jobs.jobs[j.ID] = j
	r.tick()
	recs := r.store.records(".", "audit")
	if len(recs) != 2 || !slices.ContainsFunc(recs, func(m map[string]any) bool {
		return m["result"] == "ok" && m["cards"] == float64(2) && m["pr"] == "#7"
	}) {
		t.Errorf("records %v", recs)
	}
}

package check

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/boxjob"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/landing/queue"
)

// boxCheck is a product box's job service: a job runs the check in the box's own folder at once and keeps the answer in
// the job's folder of the log store, as the box's job command does. lost says the job leaves nothing.
type boxCheck struct {
	*jobs
	dir  string
	lost bool
}

func (b *boxCheck) Start(ctx context.Context, id, kind string, args ...string) (daemon.Job, error) {
	if req, err := boxjob.ParseScheduled(args); err != nil || req.Job != id {
		return daemon.Job{}, daemon.Refused{Reason: "not a request of this job"}
	}
	if !b.lost {
		c := queue.Check{Name: checkName, Command: []string{os.Args[0]}}
		if err := Do(ctx, landing.ExecRunner, c, b.w.release, b.dir, os.Environ(), func() time.Time { return b.w.now }); err != nil {
			return daemon.Job{}, err
		}
		answer, err := os.ReadFile(b.dir + "/" + checkName + "/" + AnswerName)
		if err != nil {
			return daemon.Job{}, err
		}
		b.w.store.objects[boxjob.AnswerKey(id)] = string(answer)
	}
	zero := 0
	job := daemon.Job{ID: id, Kind: kind, State: "ended", ExitCode: &zero, Started: b.w.now}
	b.jobs.jobs[id] = job
	return job, nil
}

func (*boxCheck) Heard(string) (*boxjob.Stage, *boxjob.End) { return nil, nil }

// A check on a product box answers its task as one beside the daemon does: its finding is filed. A later job that left no
// answer is a failed run, never the earlier answer again.
func TestACheckOnAProductBoxAnswersItsTask(t *testing.T) {
	w := newWorld(t)
	box := &boxCheck{jobs: w.jobs, dir: t.TempDir()}
	w.sched.On = map[string]daemon.JobService{checkName: daemon.ScheduledJobs{Box: box, Records: w.store, Release: func() string { return "" },
		Dir: w.dir, Folders: map[string]string{"watch-run": checkName}}}
	w.day(1, setOut("1 gone", "a"), 0)
	if r := w.last(); r["result"] != "gone" || r["ref"] != "ACME-10" || len(w.tracker.created) != 1 ||
		!strings.HasSuffix(w.tracker.created[0].Text, "Details of a\n\nCheck: `watch`\nSet: `a`") {
		t.Fatalf("%v, filed %+v; %v", r, w.tracker.created, w.said)
	}
	box.lost = true
	line := w.day(2, setOut("1 gone", "b"), 0)
	if r := w.last(); r["result"] != "failed" || len(w.tracker.created) != 1 || !strings.Contains(line, "without an answer of its own") {
		t.Errorf("%v %q %v", r, line, w.tracker.created)
	}
}

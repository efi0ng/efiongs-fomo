package suite

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/boxjob"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
)

// boxFake is the fake job service as a product box's, with the end each job said.
type boxFake struct {
	*fakeJobs
	ends map[string]*boxjob.End
}

func (b boxFake) Heard(id string) (*boxjob.Stage, *boxjob.End) { return nil, b.ends[id] }

// lostOnce is a log store whose first write of the history's record is refused.
type lostOnce struct {
	daemon.Records
	refused *bool
}

func (l lostOnce) Put(ctx context.Context, key, text string) error {
	if !*l.refused {
		*l.refused = true
		return errors.New("the log store is away")
	}
	return l.Records.Put(ctx, key, text)
}

// suiteRecords holds the suite records given to Passes.
type suiteRecords []string

func (s *suiteRecords) Suite(_ context.Context, data []byte) error {
	*s = append(*s, string(data))
	return nil
}

func (*suiteRecords) Test(context.Context, landing.Request, []byte) error { return nil }

// A suite on a product box answers its task as one beside the daemon does, from the job's folder of the log store or from
// the end when the box could not keep it: a red is filed, and the run's record is kept where the task reads it, though
// the box wrote none there: a copy the log store refuses is tried again before the run is settled. An answer naming a
// run id that cannot name a record is none.
func TestASuiteOnAProductBoxAnswersItsTask(t *testing.T) {
	for name, c := range map[string]struct {
		runID, outcome, word string
		withTheEnd           bool
		filed                int
	}{
		"red, kept":            {run1, "suite_red", "red", false, 1},
		"green, with the end":  {run1, "verified", "green", true, 0},
		"a run id with a path": {"../../elsewhere", "suite_red", "unknown", false, 0},
	} {
		r := newRig(t)
		box := boxFake{r.jobs, map[string]*boxjob.End{}}
		refused := name != "red, kept" // the other two write no refusal
		var passed suiteRecords
		r.sched.On = map[string]daemon.JobService{"suite": daemon.ScheduledJobs{Box: box, Records: lostOnce{r.store, &refused}, LogPrefix: ".", Passes: &passed,
			Release: func() string { return "v1" }, Dir: r.dir, Folders: map[string]string{"suite-run": filepath.Base(r.task.Answer)},
			Say: func(line string) { r.said = append(r.said, line) }}}
		r.tick()
		id := r.jobs.started[0]
		d := doc(c.runID, c.outcome)
		answer, _ := json.Marshal(map[string]any{"started": r.now.Add(time.Second).Format(time.RFC3339Nano), "head": head1, "code": 0, "result": d})
		if c.withTheEnd {
			box.ends[id] = &boxjob.End{Result: answer}
		} else {
			r.store.objects[boxjob.AnswerKey(id)] = string(answer)
		}
		r.jobs.end(id, 0)
		line := r.tick()
		if name == "red, kept" { // the copy was refused: the run is not settled until it is in the history
			if got := r.sweepResults(); len(got) != 1 || got[0] != "running" {
				t.Errorf("%s: settled without its record: %v", name, got)
			}
			line = r.tick()
		}
		if got := r.sweepResults(); len(got) != 1 || got[0] != c.word || len(r.tracker.created) != c.filed {
			t.Errorf("%s: records %v, filed %v; said %q %v", name, got, r.tracker.created, line, r.said)
		}
		record := r.store.objects[landing.RecordKey(".", c.runID, true)]
		if (c.word != "unknown") != (len(passed) > 0 && strings.Contains(passed[0], c.runID)) {
			t.Errorf("%s: given to Passes %q", name, passed)
		}
		if (c.word != "unknown") != strings.Contains(record, `"scheduled": true`) {
			t.Errorf("%s: the run's record %q", name, record)
		}
	}
}

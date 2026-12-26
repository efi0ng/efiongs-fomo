package schedule

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/landing/boxjob"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
)

// boxService is a product box's job service: the fake one, silent when it says so.
type boxService struct {
	*fakeJobs
	silent error
}

func (b *boxService) Running(context.Context) ([]daemon.Job, error) { return nil, b.silent }

func (b *boxService) Heard(string) (*boxjob.Stage, *boxjob.End) { return nil, nil }

// A schedule that runs on a product box starts there, and the others on the daemon's own service. A box that does not
// answer keeps the day unused. A job that ran nothing is refused, no filing or failure, and tried again the next day
// under that day's id, not the same day.
func TestABoxThatCannotRunAScheduleLeavesItForLater(t *testing.T) {
	box := &boxService{fakeJobs: newJobs(), silent: errors.New("no answer")}
	r := newRig(t, sw("full-suite", 1), sw("caretaker", 1))
	r.s.On = map[string]daemon.JobService{"full-suite": daemon.ScheduledJobs{Box: box, Release: func() string { return "" }}}

	r.tick()
	if len(box.started) != 0 || !slices.Equal(r.jobs.started, []string{"caretaker-run-20261219"}) || r.store.claimsMade != 1 {
		t.Fatalf("a silent box: started %v there and %v here, %d claims; %v", box.started, r.jobs.started, r.store.claimsMade, r.said)
	}
	r.jobs.end("caretaker-run-20261219", 0)
	box.silent, r.now = nil, r.now.Add(time.Minute)
	r.tick()
	r.tick()
	if !slices.Equal(box.started, []string{"full-suite-run-20261219"}) || len(r.jobs.started) != 1 {
		t.Fatalf("started %v there and %v here", box.started, r.jobs.started)
	}
	box.end("full-suite-run-20261219", boxjob.ExitWait)
	for range 3 {
		r.tick()
	}
	if got := r.store.results(".", "full-suite"); !slices.Equal(got, []string{"refused", "refused"}) || len(box.started) != 1 {
		t.Errorf("records %v, started %v", got, box.started)
	}
	r.day(2)
	r.tick()
	if !slices.Contains(box.started, "full-suite-run-20261220") {
		t.Errorf("the next day did not try again: %v %v", box.started, r.said)
	}
}

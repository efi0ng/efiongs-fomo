package schedule

import (
	"errors"
	"slices"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
)

// A schedule that is off starts nothing, so its unreadable records must not keep a working schedule from starting.
func TestAnUnreadableScheduleThatIsOffDoesNotBlockAWorkingOne(t *testing.T) {
	r := newRig(t, sw("off", 0), sw("on", 1))
	r.store.syncOnly = map[string]error{"/off": errors.New("not readable")}
	r.tick()
	if !slices.Equal(r.jobs.started, []string{"on-run-20261219"}) {
		t.Fatalf("started %v; said %q", r.jobs.started, r.said)
	}
}

// A refusal whose record cannot be written leaves the record saying running: the write is tried again, not left for a restart.
func TestARefusedStartWhoseRecordCannotBeWrittenIsWrittenAgain(t *testing.T) {
	r := newRig(t, sw("daily", 1))
	r.jobs.startErr = daemon.Refused{Reason: "temporary refusal"}
	fail := true
	r.store.putErr = func(string) error {
		if fail && len(r.store.results("", "daily")) == 1 { // the running record is there: this is the refusal's write
			return errNoStore
		}
		return nil
	}
	r.tick()
	fail = false
	r.tick()
	if got := r.store.results("", "daily"); !slices.Equal(got, []string{"refused"}) {
		t.Fatalf("results %v", got)
	}
}

// An unreadable schedule that is on stops only itself: the other still starts, and the unreadable one starts once its records can be read.
func TestAnUnreadableScheduleThatIsOnStopsOnlyItself(t *testing.T) {
	r := newRig(t, sw("broken", 1), sw("healthy", 1))
	r.store.syncOnly = map[string]error{"/broken": errors.New("not readable")}
	r.tick()
	if !slices.Equal(r.jobs.started, []string{"healthy-run-20261219"}) {
		t.Fatalf("started %v; said %q", r.jobs.started, r.said)
	}
}

// A day the job service could not be used is not used up: the same day's start is made once it can be.
func TestADayIsNotUsedUpWhileTheJobServiceIsUnavailable(t *testing.T) {
	r := newRig(t, sw("daily", 1))
	r.s.Jobs = withReason{r.jobs}
	r.jobs.unavailable = "no job service on this box"
	r.tick()
	r.tick()
	equal(t, "records", r.store.results(".", "daily"), []string{"refused"})
	r.jobs.unavailable = ""
	r.tick()
	equal(t, "started the same day", r.jobs.started, []string{"daily-run-20261219"})
}

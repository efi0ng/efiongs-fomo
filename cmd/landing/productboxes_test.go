package main

import (
	"maps"
	"reflect"
	"slices"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/landing/queue"
)

// A project of a product box takes its suite and checks from its own facts, on its box's kinds and job service, with the
// periods the daemon's file holds, and one it holds none for is off: nothing is spent unchosen. The map caretaker stays on the daemon's own. A project with no box has its file's
// schedules alone.
func TestAProductBoxsProjectRunsItsSuiteAndChecksThereAndTheCaretakerHere(t *testing.T) {
	caretaker := daemon.Schedule{Name: "map-caretaker", Kind: "map-caretaker-example", Days: 2, Task: daemon.TaskAudit}
	e := daemon.Entry{Box: "example", Schedule: []daemon.Schedule{caretaker}, Periods: map[string]int{"SWEEP_SUITE_DAYS": 3, "SWEEP_SLOW_TESTS_DAYS": 0}}
	facts := queue.Facts{Suite: &queue.Suite{}, Checks: []queue.Check{{Name: "downloads"}, {Name: "slow-tests"}}}
	got := boxSchedules(e, facts)
	want := []daemon.Schedule{caretaker,
		{Name: "full-suite", Kind: "full-suite-example", Days: 3, Task: daemon.TaskSuite},
		{Name: "downloads", Kind: "check-downloads-example", Days: 0, Task: "check:downloads"},
		{Name: "slow-tests", Kind: "check-slow-tests-example", Days: 0, Task: "check:slow-tests"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("schedules %+v", got)
	}
	e.Schedule = got
	on := onBox(e, &daemon.ProductBox{}, func(string) {})
	if names := slices.Sorted(maps.Keys(on)); !slices.Equal(names, []string{"downloads", "full-suite", "slow-tests"}) {
		t.Errorf("on the box: %v", names)
	} else if folders := on["downloads"].(daemon.ScheduledJobs).Folders; folders["full-suite-example"] != "full-suite" || folders["check-downloads-example"] != "downloads" {
		t.Errorf("the answers' folders: %v", folders)
	}
	file := daemon.Entry{Schedule: []daemon.Schedule{caretaker}}
	if got := boxSchedules(file, facts); !reflect.DeepEqual(got, file.Schedule) || len(onBox(file, nil, func(string) {})) != 0 {
		t.Errorf("with no box: %+v", got)
	}
}

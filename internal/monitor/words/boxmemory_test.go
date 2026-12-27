package words

import (
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

func memoryAt(ago time.Duration, free, swapUsed, load float64) sources.MemoryReading {
	return sources.MemoryReading{T: now.Add(-ago).Unix(), MemTotalMB: 2000, MemAvailableMB: free, SwapTotalMB: 2048, SwapFreeMB: 2048 - swapUsed, Load1: load, CPUs: 2,
		Top: []sources.TopProcess{{Name: "pytest", User: "agent", MB: 921}, {Name: "nats", User: "ci", MB: 50}, {Name: "job", User: "ci", MB: 10}, {Name: "fourth", User: "ci", MB: 5}}}
}

// memoryReadings are the central Droplet's readings as the broker gives them, with the pods' reports.
func memoryReadings(r ...sources.MemoryReading) sources.Result {
	boxes := answered(nil)
	boxes.Central = r
	return boxReport(boxes)
}

// decideBox is what a computer whose box file is the Droplet's shows.
func decideBox(changes ...sources.Result) View { return decideBoxes(withBoxFile(), changes...) }

// boxUp is the box up with its merge and tooling answered, and these memory readings.
func boxUp(memory sources.Result) []sources.Result {
	return []sources.Result{
		ok("droplet", "Droplet sample-ci", sources.Droplet{Up: true, UpSeconds: 5400, Place: "s-1vcpu-1gb · lon1"}),
		ok("droplet_merge", "Droplet merge run", sources.DropletMerge{Up: true}), ok("droplet_tools", "Droplet tooling", sources.DropletTools{Up: true}), memory}
}

// nowMemoryOf is the memory under the Now tab's Droplet row (the Merges tab has no place for it).
func nowMemoryOf(v View) *MemoryView {
	for _, r := range v.Now.Merging.Rows {
		if r.Memory != nil {
			return r.Memory
		}
	}
	return nil
}

func TestTheNowTabHasTheMemoryLineOrCantTellAndNoneWhileTheBoxIsStopped(t *testing.T) {
	fresh := memoryAt(30*time.Second, 412, 115, 0.42)
	m := nowMemoryOf(decideBox(boxUp(memoryReadings(fresh))...))
	if m == nil || m.Words != "Memory 412 MB free · swap 115 MB · load 0.42" || m.Hover != "pytest · agent · 921 MB\nnats · ci · 50 MB\njob · ci · 10 MB" {
		t.Errorf("fresh: %+v", m)
	}
	for name, readings := range map[string]sources.Result{"old": memoryReadings(memoryAt(4*time.Minute, 412, 115, 0.42)), "none": memoryReadings(),
		"failed": failed("reports", "Pod reports", "")} {
		if m := nowMemoryOf(decideBox(boxUp(readings)...)); m == nil || m.Words != "Memory: can't tell" || m.Hover != "" {
			t.Errorf("%s: %+v", name, m)
		}
	}
	if m := nowMemoryOf(decideBox(boxUp(pending("reports", "Pod reports"))...)); m != nil {
		t.Errorf("not asked yet: %+v", m)
	}
	stopped := decideBox(ok("droplet", "Droplet sample-ci", sources.Droplet{}), memoryReadings(fresh))
	if nowMemoryOf(stopped) != nil || len(stopped.Warnings) != 0 {
		t.Errorf("a stopped box: %+v %+v", nowMemoryOf(stopped), stopped.Warnings)
	}
	noSwap := fresh
	noSwap.SwapTotalMB, noSwap.SwapFreeMB = 0, 0
	if m := nowMemoryOf(decideBox(boxUp(memoryReadings(noSwap))...)); m == nil || !strings.Contains(m.Words, "swap none") || m.Graph.Swap != "" {
		t.Errorf("no swap: %+v", m)
	}
}

func TestTheBoxIsShortOfMemoryAtTenPercentPressureOrOverAGigOfSwapAndClearsOnTheFirstReadingUnderBoth(t *testing.T) {
	warned := func(r sources.MemoryReading) bool {
		for _, w := range decideBox(boxUp(memoryReadings(r))...).Warnings {
			if w.Title == "sample-ci is short of memory." && w.Level == Amber {
				return true
			}
		}
		return false
	}
	pressure := func(p float64, r sources.MemoryReading) sources.MemoryReading { r.PSIAvg60 = &p; return r }
	calm := memoryAt(10*time.Second, 400, 100, 0.2)
	if warned(calm) || warned(pressure(9.9, calm)) {
		t.Error("a warning with no cause")
	}
	if !warned(pressure(10, calm)) || !warned(memoryAt(10*time.Second, 400, 1100, 0.2)) {
		t.Error("no warning at the limit")
	}
	if warned(pressure(10, memoryAt(4*time.Minute, 400, 100, 0.2))) {
		t.Error("an old reading warned")
	}
	r := decideBox(boxUp(memoryReadings(pressure(30, memoryAt(70*time.Second, 400, 100, 0.2)), calm))...)
	if len(r.Warnings) != 0 {
		t.Errorf("the first reading under both must clear it: %+v", r.Warnings)
	}
}

func TestTheGraphJoinsOnlyReadingsAMinuteApartAndCapsLoadWithAMark(t *testing.T) {
	g := memoryGraph([]sources.MemoryReading{memoryAt(10*time.Minute, 1000, 0, 1), memoryAt(9*time.Minute, 500, 1024, 3), memoryAt(5*time.Minute, 1500, 0, 0)}, now)
	if g.Memory != "M50.0,50.0L51.0,25.0M55.0,75.0h0.01" || g.Swap != "M50.0,100.0L51.0,50.0M55.0,100.0h0.01" {
		t.Errorf("memory %q swap %q", g.Memory, g.Swap)
	}
	if g.Load != "M50.0,50.0L51.0,0.0M55.0,100.0h0.01" || g.Over != "M51.0,0v5" {
		t.Errorf("load %q over %q", g.Load, g.Over)
	}
}

func TestAMemoryReadThatCannotTellLeavesTheMergeAndToolsWordsAsTheyWere(t *testing.T) {
	without := decideBox(boxUp(memoryReadings(memoryAt(time.Second, 400, 100, 0.2)))...)
	broken := decideBox(boxUp(failed("reports", "Pod reports", "the Droplet didn't answer"))...)
	rows := func(v View) []Row {
		out := append(append([]Row{}, v.Merges.Runner.Rows...), v.Now.Merging.Rows...)
		for i := range out {
			out[i].Memory = nil
		}
		return out
	}
	a, b := rows(without), rows(broken)
	if len(a) == 0 || len(a) != len(b) {
		t.Fatalf("rows %d %d", len(a), len(b))
	}
	for i := range a {
		if a[i] != b[i] {
			t.Errorf("row %d changed: %+v then %+v", i, a[i], b[i])
		}
	}
	if without.Merges.Runner.Status != broken.Merges.Runner.Status || len(broken.Warnings) != 0 {
		t.Errorf("status %q then %q, warnings %+v", without.Merges.Runner.Status, broken.Merges.Runner.Status, broken.Warnings)
	}
}

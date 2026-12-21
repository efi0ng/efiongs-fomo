package words

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

// The CI box's memory: a line under the Now tab's Droplet row, a graph of the last hour under it and an amber warning.
const (
	memoryStale   = 3 * time.Minute  // the newest reading older than this is "can't tell" (the same minute-report rule as a pod's)
	memoryGap     = 90 * time.Second // readings further apart than this are not joined: a minute without one is a gap
	pressureWarn  = 10.0             // some avg60, in percent
	swapWarnMB    = 1024.0
	memoryTopRows = 3
)

// MemoryView is the box's memory line with the top processes on hover, and the graph of the hour.
type MemoryView struct {
	Words string       `json:"words"`
	Hover string       `json:"hover,omitempty"`
	Graph *MemoryGraph `json:"graph,omitempty"`
}

// MemoryGraph is what the page draws, as SVG path data in a box 60 wide (minutes, oldest at 0) and 100 high (percent, 100 at the
// top). A gap in the readings is a break in a path, never a line across. Over marks where the load went past all the CPUs.
type MemoryGraph struct {
	Memory string `json:"memory"`
	Swap   string `json:"swap"` // empty on a box without swap
	Load   string `json:"load"`
	Over   string `json:"over"`
}

// freshMemory is the newest reading when it is not older than three minutes.
func freshMemory(in Inputs) (sources.MemoryReading, bool) {
	r := in.BoxMemory
	if !r.OK() || len(r.V.Readings) == 0 || !in.Droplet.OK() || !in.Droplet.V.Up {
		return sources.MemoryReading{}, false
	}
	newest := r.V.Readings[len(r.V.Readings)-1]
	if in.Now.Sub(newest.At()) > memoryStale {
		return sources.MemoryReading{}, false
	}
	return newest, true
}

func swapUsedMB(r sources.MemoryReading) float64 { return r.SwapTotalMB - r.SwapFreeMB }

// memoryOf is nil while the box is not up or the first reading has not been asked for.
func memoryOf(in Inputs) *MemoryView {
	if in.BoxMemory.Pending || in.BoxMemory.Absent || !in.Droplet.OK() || !in.Droplet.V.Up {
		return nil
	}
	view := &MemoryView{Words: "Memory: " + CantTell("")}
	if in.BoxMemory.OK() {
		view.Graph = memoryGraph(in.BoxMemory.V.Readings, in.Now)
	}
	r, ok := freshMemory(in)
	if !ok {
		return view
	}
	swap := "none"
	if r.SwapTotalMB > 0 {
		swap = fmt.Sprintf("%.0f MB", swapUsedMB(r))
	}
	view.Words = fmt.Sprintf("Memory %.0f MB free · swap %s · load %.2f", r.MemAvailableMB, swap, r.Load1)
	var top []string
	for _, p := range r.Top[:min(memoryTopRows, len(r.Top))] {
		top = append(top, fmt.Sprintf("%s · %s · %.0f MB", p.Name, p.User, p.MB))
	}
	view.Hover = strings.Join(top, "\n")
	return view
}

// boxMemoryWarning is amber while the newest reading shows pressure of 10% or more or over 1 GB of swap in use, and goes with the
// first reading under both. An old reading says nothing: the line says it can't tell.
func boxMemoryWarning(in Inputs) []Warning {
	r, ok := freshMemory(in)
	if !ok {
		return nil
	}
	var why []string
	if r.PSIAvg60 != nil && *r.PSIAvg60 >= pressureWarn {
		why = append(why, fmt.Sprintf("memory pressure %.0f%% over the last minute", *r.PSIAvg60))
	}
	if swapUsedMB(r) > swapWarnMB {
		why = append(why, fmt.Sprintf("%.1f GB of swap in use", swapUsedMB(r)/1024))
	}
	if len(why) == 0 {
		return nil
	}
	return []Warning{{Level: Amber, Title: "The CI box is short of memory.", Detail: strings.Join(why, " and ") + ". A landing may stall; the box's memory is on the Now tab."}}
}

func memoryGraph(readings []sources.MemoryReading, now time.Time) *MemoryGraph {
	if len(readings) == 0 {
		return nil
	}
	start := now.Add(-sources.MemoryWindow)
	over := &strings.Builder{}
	series := func(percent func(sources.MemoryReading) (float64, bool)) string {
		var segments [][][2]float64
		var previous time.Time
		for _, r := range readings {
			p, ok := percent(r)
			if !ok || r.At().Before(start) || r.At().After(now) {
				previous = time.Time{}
				continue
			}
			if previous.IsZero() || r.At().Sub(previous) > memoryGap {
				segments = append(segments, nil)
			}
			last := len(segments) - 1
			segments[last] = append(segments[last], [2]float64{r.At().Sub(start).Minutes(), 100 - math.Min(100, math.Max(0, p))})
			previous = r.At()
		}
		path := &strings.Builder{}
		for _, points := range segments {
			for i, pt := range points {
				fmt.Fprintf(path, "%s%.1f,%.1f", "ML"[min(i, 1):][:1], pt[0], pt[1])
			}
			if len(points) == 1 {
				path.WriteString("h0.01") // a lone reading is a dot
			}
		}
		return path.String()
	}
	g := &MemoryGraph{
		Memory: series(func(r sources.MemoryReading) (float64, bool) { return (1 - r.MemAvailableMB/r.MemTotalMB) * 100, true }),
		Load:   series(func(r sources.MemoryReading) (float64, bool) { return r.Load1 / float64(r.CPUs) * 100, true }),
	}
	g.Swap = series(func(r sources.MemoryReading) (float64, bool) {
		return swapUsedMB(r) / r.SwapTotalMB * 100, r.SwapTotalMB > 0
	})
	for _, r := range readings {
		if r.Load1/float64(r.CPUs) > 1 && !r.At().Before(start) && !r.At().After(now) {
			fmt.Fprintf(over, "M%.1f,0v5", r.At().Sub(start).Minutes())
		}
	}
	g.Over = over.String()
	return g
}

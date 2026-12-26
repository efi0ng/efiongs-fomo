package words

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

// A box's memory: a line under its row on the Now tab, a graph of the last hour under it and an amber warning.
const (
	memoryStale   = 3 * time.Minute  // the newest reading older than this is "can't tell" (the same minute-report rule as a pod's)
	memoryGap     = 90 * time.Second // readings further apart than this are not joined: a minute without one is a gap
	pressureWarn  = 10.0             // some avg60, in percent
	swapWarnMB    = 1024.0
	memoryTopRows = 3
	topNameChars  = 32 // of a process's or a user's name in the hover
)

// MemoryView is a box's memory line with the top processes on hover, and the graph of the hour.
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
	Label  string `json:"label"` // what the graph is, naming its box
}

// newestFresh is the newest reading when it is not older than three minutes.
func newestFresh(readings []sources.MemoryReading, now time.Time) (sources.MemoryReading, bool) {
	if len(readings) == 0 || now.Sub(readings[len(readings)-1].At()) > memoryStale {
		return sources.MemoryReading{}, false
	}
	return readings[len(readings)-1], true
}

// freshMemory is the Droplet's newest reading where it is up and the reading is not older than three minutes; with a box
// file only while the boxes' readings can be told from.
func freshMemory(in Inputs) (sources.MemoryReading, bool) {
	if !in.BoxMemory.OK() || !in.Droplet.OK() || !in.Droplet.V.Up || in.CentralBox != "" && !in.boxesTold() {
		return sources.MemoryReading{}, false
	}
	return newestFresh(in.BoxMemory.V.Readings, in.Now)
}

func swapUsedMB(r sources.MemoryReading) float64 { return r.SwapTotalMB - r.SwapFreeMB }

// boxOwner is whose memory the Droplet's graph is: the CI box's, or with a box file the central Droplet's by name.
func boxOwner(in Inputs) string {
	if in.CentralBox != "" {
		return in.CentralBox + "'s"
	}
	return "The CI box's"
}

// memoryOf is nil while the box is not up or the first reading has not been asked for.
func memoryOf(in Inputs) *MemoryView {
	if in.BoxMemory.Pending || in.BoxMemory.Absent || !in.Droplet.OK() || !in.Droplet.V.Up {
		return nil
	}
	var readings []sources.MemoryReading
	if in.BoxMemory.OK() {
		readings = in.BoxMemory.V.Readings
	}
	newest, ok := freshMemory(in)
	return memoryView(readings, newest, ok, boxOwner(in), in.Now)
}

// memoryView is one box's memory line and graph: the newest reading's figures where it is fresh, else "can't tell".
func memoryView(readings []sources.MemoryReading, r sources.MemoryReading, fresh bool, owner string, now time.Time) *MemoryView {
	view := &MemoryView{Words: "Memory: " + CantTell(""), Graph: memoryGraph(readings, now)}
	if view.Graph != nil {
		view.Graph.Label = owner + " memory, swap and load over the last hour"
	}
	if !fresh {
		return view
	}
	swap := "none"
	if r.SwapTotalMB > 0 {
		swap = fmt.Sprintf("%.0f MB", swapUsedMB(r))
	}
	view.Words = fmt.Sprintf("Memory %.0f MB free · swap %s · load %.2f", r.MemAvailableMB, swap, r.Load1)
	var top []string
	for _, p := range r.Top[:min(memoryTopRows, len(r.Top))] {
		// A process names itself, on a product box in any way it likes: one line each, cut.
		top = append(top, fmt.Sprintf("%s · %s · %.0f MB", oneLine(p.Name, topNameChars), oneLine(p.User, topNameChars), p.MB))
	}
	view.Hover = strings.Join(top, "\n")
	return view
}

// boxMemoryWarning is the Droplet's; with a box file it names it.
func boxMemoryWarning(in Inputs) []Warning {
	r, ok := freshMemory(in)
	if !ok {
		return nil
	}
	name := "The CI box"
	if in.CentralBox != "" {
		name = in.CentralBox
	}
	return shortOfMemory(name, r)
}

// shortOfMemory is amber while a box's newest reading shows pressure of 10% or more or over 1 GB of swap in use, and goes with
// the first reading under both. An old reading says nothing: the line says it can't tell.
func shortOfMemory(name string, r sources.MemoryReading) []Warning {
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
	return []Warning{{Level: Amber, Title: name + " is short of memory.", Detail: strings.Join(why, " and ") + ". A landing may stall; the box's memory is on the Now tab."}}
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

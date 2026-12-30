package words

import (
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

// A box file's product boxes: a row for each after the Droplet's and amber warnings naming the box. They are no merge
// runner: nothing here changes the runner's status.

// newBoxHour is how long after its creation a product box that has sent no reading is not silent: the longest a build may take.
const newBoxHour = time.Hour

// productBox is one product box of the box file as DigitalOcean has it.
type productBox struct {
	Name    string
	Droplet Reading[sources.Droplet]
}

// source is what a product box's warnings are about, whose row takes their colour.
func (p productBox) source() string { return ProductBoxPrefix + p.Name }

// takeBoxes reads the box file's product boxes.
func (in *Inputs) takeBoxes(known map[string]sources.Result) {
	for _, name := range in.ProductBoxes {
		in.Products = append(in.Products, productBox{name, read[sources.Droplet](known, sources.SourceName(sources.ProductDropletKind, name))})
	}
}

func (in Inputs) boxReadings() sources.BoxReadings {
	if in.Reports.OK() {
		return in.Reports.V.Boxes
	}
	return in.ReportsKept.Boxes
}

// boxesTold is whether a figure can be told from the boxes' readings: the newest ask was answered, with them, by a cistore
// that has listened long enough. Otherwise the ones held only draw the graph.
func (in Inputs) boxesTold() bool {
	boxes := in.boxReadings()
	return in.Reports.OK() && boxes.Told && boxes.Listening >= memoryStale
}

// starting is whether a Start of the central Droplet runs, its product boxes' part too: a box may then be being built, or
// still waiting for its logins, so none is warned of as down or silent.
func (in Inputs) starting() bool { return contains(in.running(), startDropletID) }

// justStarted is whether a Start that reached the product boxes ended so lately that a box it gave its logins last may
// have had no minute to send a reading.
func (in Inputs) justStarted() bool {
	a := in.Activity
	if !a.OK() {
		return false
	}
	for _, e := range a.V.Ended { // not only the newest: another box's Start may have been pressed since
		if e.Action == startDropletID && e.OnProducts && e.Age < memoryStale {
			return true
		}
	}
	return false
}

// centralReady is whether a product box can report at all: not while the central Droplet is stopped, starting or unreadable.
func centralReady(in Inputs) bool {
	if !in.Droplet.OK() || !in.Droplet.V.Up {
		return false
	}
	phase := phases(in, in.running()).by["droplet"]
	return phase != phaseStarting && phase != phaseBooting
}

// sentBy are the box's readings since this Droplet of its name was created; an earlier one's say nothing of it.
func sentBy(in Inputs, p productBox) []sources.MemoryReading {
	var sent []sources.MemoryReading
	for _, r := range in.boxReadings().Products[p.Name] {
		if !r.At().Before(p.Droplet.V.CreatedAt.Add(-sources.MemoryClockSkew)) {
			sent = append(sent, r)
		}
	}
	return sent
}

// freshProduct is the product box's newest reading where it can be told and is not older than three minutes.
func freshProduct(in Inputs, p productBox) (sources.MemoryReading, bool) {
	if !p.Droplet.OK() || !p.Droplet.V.Running() || !centralReady(in) || !in.boxesTold() {
		return sources.MemoryReading{}, false
	}
	return newestFresh(sentBy(in, p), in.Now)
}

// silent is a box that is up and has sent nothing for over three minutes, as of the last answer of a cistore that has
// listened that long: a box with no reading in that answer is silent however long ago its last one was.
func silent(in Inputs, p productBox) bool {
	boxes := in.boxReadings()
	if !p.Droplet.OK() || !p.Droplet.V.Running() || !centralReady(in) || in.starting() || in.justStarted() || !in.boxesTold() {
		return false
	}
	sent := sentBy(in, p)
	if len(sent) == 0 {
		return boxes.At.Sub(p.Droplet.V.CreatedAt) >= newBoxHour
	}
	return boxes.At.Sub(sent[len(sent)-1].At()) > memoryStale
}

func productWarnings(in Inputs) []Warning {
	var found []Warning
	for _, p := range in.Products {
		add := func(title, detail string) {
			found = append(found, Warning{Level: Amber, Title: title, Detail: detail, Source: p.source()})
		}
		state := stateOfBox(in, p)
		if state == stateStarting || state == stateStopping {
			continue
		}
		if state == statePoweredOff && centralReady(in) && !in.starting() { // a start refuses a Droplet that is off
			add(p.Name+" is down.", "Its landings wait. Its Droplet is powered off: power it on in DigitalOcean, then run: ci-box start --product "+p.Name)
		}
		if silent(in, p) {
			add("No health reading from "+p.Name+".", "None came for over 3 minutes. Check it with: ci-box status --product "+p.Name)
		}
		if r, ok := freshProduct(in, p); ok {
			for _, w := range shortOfMemory(p.Name, r) {
				w.Source = p.source()
				found = append(found, w)
			}
		}
	}
	return found
}

// productRows are a row for each product box. The Now tab's (withPR) has the box's memory while it is up or has a Droplet
// that is starting or stopping, or while none can report; the Merges tab's has the box's button.
func productRows(in Inputs, levels map[string]string, withPR bool) []Row {
	var rows []Row
	for _, p := range in.Products {
		d := p.Droplet
		state := stateOfBox(in, p)
		row := Row{Dot: "unknown", Name: "Droplet " + p.Name, Sub: unreadWords(d.Pending, d.Why)}
		memory := false
		switch state {
		case stateOff:
			row.Dot, row.Sub = "down", "off"
		case stateStarting, stateStopping:
			memory = d.OK() && d.V.Up
			row.Dot, row.Sub = "busy", "starting…"
			if state == stateStopping {
				row.Sub = "stopping…"
			}
		case statePoweredOff:
			row.Dot, row.Sub = "down", "down · powered off"
			memory = !centralReady(in)
		case stateUp:
			row.Dot, row.Sub = "up", d.V.Place+" · up "+DurationWords(d.V.UpSeconds)
			if levels[p.source()] != "" {
				row.Dot = "busy"
			}
			memory = true
		}
		if d.OK() && d.V.Up {
			row.Figure = costSoFar(d.V)
		}
		switch {
		case !withPR:
			row.Action = boxButton(in, p, state)
			if d.V.Up && d.V.PriceUnknown {
				row.Figure = "can't tell" // the Merges tab's cost column is narrow
			}
		case memory:
			row.Memory = productMemory(in, p)
		}
		rows = append(rows, row)
	}
	return rows
}

// costSoFar is a product box's row figure.
func costSoFar(d sources.Droplet) string {
	switch {
	case d.PriceUnknown:
		return "cost: can't tell"
	case d.CostSoFar != nil:
		return Money(*d.CostSoFar)
	}
	return ""
}

// productMemory is nil until the reports have been asked for, unless no product box can report now.
func productMemory(in Inputs, p productBox) *MemoryView {
	if in.Reports.Pending && centralReady(in) {
		return nil
	}
	newest, ok := freshProduct(in, p)
	return memoryView(in.boxReadings().Products[p.Name], newest, ok, p.Name+"'s", in.Now)
}

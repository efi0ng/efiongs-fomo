package words

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

// withBoxFile is a computer whose box file is the Droplet's, with these product boxes.
func withBoxFile(products ...string) Setup {
	setup := listed
	setup.CentralBox, setup.ProductBoxes = "sample-ci", products
	return setup
}

func boxUpSince(age time.Duration) sources.Droplet {
	return sources.Droplet{Up: true, UpSeconds: age.Seconds(), Place: "s-4vcpu-8gb · fra1", CostPerHour: 0.05, CostSoFar: fp(0.21), CreatedAt: now.Add(-age)}
}

func productDroplet(name string, d sources.Droplet) sources.Result {
	return ok(sources.SourceName(sources.ProductDropletKind, name), "Droplet "+name, d)
}

// answered is the reports answer of a serve that has listened an hour, with these readings of the product boxes.
func answered(products map[string][]sources.MemoryReading) sources.BoxReadings {
	return sources.BoxReadings{Told: true, Listening: time.Hour, At: now, Products: products}
}

func boxReport(boxes sources.BoxReadings) sources.Result {
	return ok("reports", "Pod reports", sources.Reports{Boxes: boxes})
}

// centralUp is the central Droplet up, ready and merging nothing.
func centralUp() []sources.Result {
	return []sources.Result{dropletUp, dropletIdle()}
}

func decideBoxes(setup Setup, changes ...sources.Result) View {
	return Decide(with(changes...), now, 0, setup)
}

func boxRow(t *testing.T, v View, name string) Row {
	t.Helper()
	for _, r := range v.Now.Merging.Rows {
		if r.Name == "Droplet "+name {
			return r
		}
	}
	t.Fatalf("no row for %s: %+v", name, v.Now.Merging.Rows)
	return Row{}
}

func titles(v View) []string {
	var out []string
	for _, w := range v.Warnings {
		out = append(out, w.Title)
	}
	return out
}

func TestAProductBoxsRowAndWarningsInEachState(t *testing.T) {
	const box = "sample-acme"
	const silentTitle, downTitle = "No health reading from sample-acme.", "sample-acme is down."
	const cantTell, figures = "Memory: can't tell", "Memory 412 MB free · swap 115 MB · load 0.42"
	reading := func(ago time.Duration) map[string][]sources.MemoryReading {
		return map[string][]sources.MemoryReading{box: {memoryAt(ago, 412, 115, 0.42)}}
	}
	swapping := map[string][]sources.MemoryReading{box: {memoryAt(time.Minute, 412, 1100, 0.42)}}
	listening := func(d time.Duration) sources.BoxReadings { b := answered(nil); b.Listening = d; return b }
	noField := sources.BoxReadings{At: now}
	// Readings held from earlier answers, when the newest ask cannot be told from: they draw the graph and no figure.
	heldNoField := sources.BoxReadings{At: now, Products: swapping}
	heldNewServe := answered(swapping)
	heldNewServe.Listening = 3*time.Minute - time.Second
	unanswered := sources.Result{Name: "reports", Label: "Pod reports", CantTell: true, Kept: sources.Reports{Boxes: answered(swapping)}}
	up := boxUpSince(5 * time.Hour)
	young := boxUpSince(59 * time.Minute)
	off := up
	off.Off = true
	starting := ok("activity", "Last command", sources.Activity{Running: true, Action: startDropletID})
	for _, c := range []struct {
		name    string
		box     sources.Result
		reports sources.Result
		central []sources.Result
		dot     string
		memory  string // "" is no memory line
		titles  []string
	}{
		{"a fresh reading", productDroplet(box, up), boxReport(answered(reading(time.Minute))), centralUp(), "up", figures, nil},
		{"short of memory", productDroplet(box, up), boxReport(answered(swapping)), centralUp(), "busy", "Memory 412 MB free · swap 1100 MB · load 0.42",
			[]string{"sample-acme is short of memory."}},
		{"silent for over 3 minutes", productDroplet(box, up), boxReport(answered(reading(4 * time.Minute))), centralUp(), "busy", cantTell, []string{silentTitle}},
		{"silent after its last reading left the hour", productDroplet(box, up), boxReport(answered(nil)), centralUp(), "busy", cantTell, []string{silentTitle}},
		{"never sent, created under an hour ago", productDroplet(box, young), boxReport(answered(nil)), centralUp(), "up", cantTell, nil},
		{"never sent, created an hour ago", productDroplet(box, boxUpSince(time.Hour)), boxReport(answered(nil)), centralUp(), "busy", cantTell, []string{silentTitle}},
		{"only the earlier Droplet of the name sent", productDroplet(box, boxUpSince(2*time.Minute)), boxReport(answered(reading(10 * time.Minute))), centralUp(),
			"up", cantTell, nil},
		{"serve listening under 3 minutes", productDroplet(box, up), boxReport(listening(3*time.Minute - time.Second)), centralUp(), "up", cantTell, nil},
		{"serve listening 3 minutes", productDroplet(box, up), boxReport(listening(3 * time.Minute)), centralUp(), "busy", cantTell, []string{silentTitle}},
		{"an answer without the box field", productDroplet(box, up), boxReport(noField), centralUp(), "up", cantTell, nil},
		{"no broker login", productDroplet(box, up), failed("reports", "Pod reports", "no broker login on this PC"), centralUp(), "up", cantTell, nil},
		{"a held reading, the ask failed", productDroplet(box, up), unanswered, centralUp(), "up", cantTell, nil},
		{"a held reading, an answer without the box field", productDroplet(box, up), boxReport(heldNoField), centralUp(), "up", cantTell, nil},
		{"a held reading, serve listening under 3 minutes", productDroplet(box, up), boxReport(heldNewServe), centralUp(), "up", cantTell, nil},
		{"powered off", productDroplet(box, off), boxReport(answered(reading(time.Minute))), centralUp(), "down", "", []string{downTitle}},
		{"being created", productDroplet(box, young), boxReport(answered(nil)), centralUp(), "up", cantTell, nil},
		{"down", productDroplet(box, sources.Droplet{}), boxReport(answered(nil)), centralUp(), "down", "", []string{downTitle}},
		{"DigitalOcean unreadable", failed(sources.SourceName(sources.ProductDropletKind, box), "Droplet "+box, "no key"), boxReport(answered(nil)), centralUp(),
			"unknown", "", nil},
		{"down, the central Droplet stopped", productDroplet(box, sources.Droplet{}), boxReport(noField), nil, "down", cantTell, nil},
		{"silent, the central Droplet stopped", productDroplet(box, up), boxReport(answered(reading(time.Minute))), nil, "up", cantTell, nil},
		{"silent, the central Droplet starting", productDroplet(box, up), boxReport(answered(nil)), append(centralUp(), starting), "up", cantTell, nil},
		{"down, the central Droplet starting", productDroplet(box, sources.Droplet{}), boxReport(answered(nil)), append(centralUp(), starting), "down", cantTell, nil},
		{"silent, the central Droplet unreadable", productDroplet(box, up), boxReport(answered(nil)),
			[]sources.Result{failed("droplet", "Droplet sample-ci", "no key")}, "up", cantTell, nil},
	} {
		v := decideBoxes(withBoxFile(box), append(append([]sources.Result{}, c.central...), c.box, c.reports)...)
		row := boxRow(t, v, box)
		memory := ""
		if row.Memory != nil {
			memory = row.Memory.Words
		}
		if row.Dot != c.dot || memory != c.memory || !reflect.DeepEqual(titles(v), c.titles) {
			t.Errorf("%s: dot %q memory %q warnings %q; want %q %q %q", c.name, row.Dot, memory, titles(v), c.dot, c.memory, c.titles)
		}
	}
	centralHeld(t)
	v := decideBoxes(withBoxFile(box), append(centralUp(), productDroplet(box, off), boxReport(answered(nil)))...)
	if row := boxRow(t, v, box); row.Sub != "down · powered off" || row.Figure != "$0.210" ||
		v.Warnings[0].Detail != "Its landings wait. Its Droplet is powered off: power it on in DigitalOcean, then run: ci-box start --product sample-acme" {
		t.Errorf("powered off: %+v %+v", row, v.Warnings)
	}
	// The words of a row and of each warning, whole.
	v = decideBoxes(withBoxFile(box), append(centralUp(), productDroplet(box, up), boxReport(answered(nil)))...)
	row := boxRow(t, v, box)
	if row.Sub != "s-4vcpu-8gb · fra1 · up 5 h 00 min" || row.Figure != "$0.210" || v.Warnings[0].Level != Amber ||
		v.Warnings[0].Detail != "None came for over 3 minutes. Check it with: ci-box status --product sample-acme" || len(v.Warnings[0].Actions) != 0 {
		t.Errorf("silent: %+v %+v", row, v.Warnings)
	}
	v = decideBoxes(withBoxFile(box), append(centralUp(), productDroplet(box, sources.Droplet{}), boxReport(answered(nil)))...)
	if row = boxRow(t, v, box); row.Sub != "down" || v.Warnings[0].Level != Amber ||
		v.Warnings[0].Detail != "Its landings wait. Start it with: ci-box start --product sample-acme" {
		t.Errorf("down: %+v %+v", row, v.Warnings)
	}
}

// The central Droplet of a box file reads as its product boxes do: no figure and no warning from a reading held when the
// newest ask cannot be told from.
func centralHeld(t *testing.T) {
	held := answered(nil)
	held.Central = []sources.MemoryReading{memoryAt(time.Minute, 333, 1200, 0.3)}
	newServe := held
	newServe.Listening = 3*time.Minute - time.Second
	noField := held
	noField.Told = false
	for name, reports := range map[string]sources.Result{
		"the ask failed":                  {Name: "reports", Label: "Pod reports", CantTell: true, Kept: sources.Reports{Boxes: held}},
		"an answer without the box field": boxReport(noField),
		"serve listening under 3 minutes": boxReport(newServe),
	} {
		v := decideBoxes(withBoxFile(), append(centralUp(), reports)...)
		if m := boxRow(t, v, "sample-ci").Memory; m == nil || m.Words != "Memory: can't tell" || m.Graph == nil || len(v.Warnings) != 0 {
			t.Errorf("the central Droplet, %s: %+v %q", name, m, titles(v))
		}
	}
}

func TestOneBoxsReadingGraphAndWarningNeverShowUnderAnother(t *testing.T) {
	boxes := answered(map[string][]sources.MemoryReading{
		"sample-acme": {memoryAt(time.Minute, 111, 1100, 0.1)},
		"sample-beta": {memoryAt(2*time.Minute, 222, 100, 0.2)},
	})
	boxes.Central = []sources.MemoryReading{memoryAt(time.Minute, 333, 1200, 0.3)}
	v := decideBoxes(withBoxFile("sample-acme", "sample-beta", "sample-gamma"), append(centralUp(), boxReport(boxes), productDroplet("sample-acme", boxUpSince(5*time.Hour)),
		productDroplet("sample-beta", boxUpSince(5*time.Hour)), productDroplet("sample-gamma", boxUpSince(10*time.Minute)))...)
	for name, free := range map[string]string{"sample-ci": "Memory 333 MB", "sample-acme": "Memory 111 MB", "sample-beta": "Memory 222 MB"} {
		m := boxRow(t, v, name).Memory
		if m == nil || !strings.HasPrefix(m.Words, free) || m.Graph == nil || m.Graph.Label != name+"'s memory, swap and load over the last hour" {
			t.Errorf("%s: %+v", name, m)
		}
	}
	if m := boxRow(t, v, "sample-gamma").Memory; m == nil || m.Words != "Memory: can't tell" || m.Graph != nil || m.Hover != "" {
		t.Errorf("a box with no reading has another's: %+v", m)
	}
	if got, want := titles(v), []string{"sample-ci is short of memory.", "sample-acme is short of memory."}; !reflect.DeepEqual(got, want) {
		t.Errorf("warnings %q, want %q", got, want)
	}
}

func TestAProductBoxChangesNeitherTheRunnerNorItsButtonsNorTheIdleWarningAndAddsItsCost(t *testing.T) {
	merged := history(before(30 * time.Hour))
	central := []sources.Result{dropletAged(30), dropletIdle(), merged}
	without := decideBoxes(withBoxFile(), append(central, boxReport(answered(nil)))...)
	for name, box := range map[string]sources.Result{
		"down": productDroplet("sample-acme", sources.Droplet{}), "silent": productDroplet("sample-acme", boxUpSince(5*time.Hour)),
		"unreadable": failed(sources.SourceName(sources.ProductDropletKind, "sample-acme"), "Droplet sample-acme", "no key"),
	} {
		v := decideBoxes(withBoxFile("sample-acme"), append(append([]sources.Result{}, central...), box, boxReport(answered(nil)))...)
		if v.Now.Merging.Status != without.Now.Merging.Status || v.Merges.Runner.Status != without.Merges.Runner.Status ||
			!reflect.DeepEqual(v.Merges.Runner.Rows, without.Merges.Runner.Rows) || !reflect.DeepEqual(v.Merges.Runner.Actions, without.Merges.Runner.Actions) ||
			len(v.Now.Merging.Actions) != 0 || len(v.Now.Merging.Rows) != len(without.Now.Merging.Rows)+1 {
			t.Errorf("%s changed the runner: %+v %+v", name, v.Now.Merging, v.Merges.Runner)
		}
		var idle int
		for _, title := range titles(v) {
			if strings.HasPrefix(title, "The Droplet has been idle") {
				idle++
			}
			if strings.Contains(title, "sample-acme") && strings.Contains(title, "idle") {
				t.Errorf("%s: an idle warning on a product box: %q", name, title)
			}
		}
		if idle != 1 {
			t.Errorf("%s: warnings %q", name, titles(v))
		}
	}
	// The Droplet down: its "down" line stays the only runner line, and the product box's row is after it.
	v := decideBoxes(withBoxFile("sample-acme"), productDroplet("sample-acme", boxUpSince(time.Hour)))
	if rows := v.Now.Merging.Rows; len(rows) != 2 || rows[0].Name != "Merge runner" || rows[1].Name != "Droplet sample-acme" || v.Now.Merging.Status != "down" {
		t.Errorf("the Droplet down: %+v", v.Now.Merging)
	}
	// The header: the up boxes' prices are added; one that cannot be read says so, as the Droplet's does.
	v = decideBoxes(withBoxFile("sample-acme", "sample-beta"), dropletUp, productDroplet("sample-acme", boxUpSince(time.Hour)),
		productDroplet("sample-beta", sources.Droplet{CostPerHour: 0.5}))
	if v.Header.Rate != Money(0.00893+0.05) {
		t.Errorf("rate %s", v.Header.Rate)
	}
	v = decideBoxes(withBoxFile("sample-acme"), failed(sources.SourceName(sources.ProductDropletKind, "sample-acme"), "Droplet sample-acme", "no key"))
	if v.Header.Colour != Grey || v.Header.Label != "Can't tell what is running" {
		t.Errorf("an unreadable box: %+v", v.Header)
	}
}

func TestAProcessNameOfAnyKindMakesOneHoverLine(t *testing.T) {
	r := memoryAt(time.Minute, 400, 100, 0.2)
	r.Top = []sources.TopProcess{{Name: "two\nlines\r\u2028here", User: "a\nb", MB: 5}, {Name: "<b>&\"", User: strings.Repeat("u", 90), MB: 4}}
	want := "two lines here · a b · 5 MB\n<b>&\" · " + strings.Repeat("u", 31) + "… · 4 MB"
	central := nowMemoryOf(decideBox(boxUp(memoryReadings(r))...))
	boxFile := decideBoxes(withBoxFile("sample-acme"), append(centralUp(), productDroplet("sample-acme", boxUpSince(time.Hour)),
		boxReport(answered(map[string][]sources.MemoryReading{"sample-acme": {r}})))...)
	for name, m := range map[string]*MemoryView{"the central Droplet": central, "a product box": boxRow(t, boxFile, "sample-acme").Memory} {
		if m == nil || m.Hover != want {
			t.Errorf("%s: %+v", name, m)
		}
	}
}

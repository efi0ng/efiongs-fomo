package model

import (
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/words"
)

// Each variant is the sample's readings changed in the one place a browser test needs, made by the code and kept equal to its file, so
// the page is never drawn from a model Go would not send. None has the "not Factory" figure: the sample has it.

// change passes the named reading's value through f. A reading that is not there fails the test: a variant of nothing shows nothing.
func change[T any](t *testing.T, readings []sources.Result, name string, f func(*T)) {
	t.Helper()
	for i := range readings {
		if readings[i].Name == name {
			v, ok := readings[i].Value.(T)
			if !ok {
				t.Fatalf("reading %s holds %T", name, readings[i].Value)
			}
			f(&v)
			readings[i].Value = v
			return
		}
	}
	t.Fatalf("no reading %s", name)
}

// quiet is the sample's readings with no machine the Factory does not own.
func quiet(t *testing.T, markup string) []sources.Result {
	t.Helper()
	readings := sampleReadings(sampleAt.Add(-90*time.Minute), markup)
	change(t, readings, "machines_runpod", func(m *sources.Machines) { m.Rest = sources.Rest{} })
	return readings
}

// modelDay is a day of model spend in two pods' reports: Anthropic's and OpenAI's, each billed in one pod and a subscription's use in the other.
func modelDay(t *testing.T, modelCap float64) []sources.Result {
	t.Helper()
	readings := quiet(t, "")
	billed, plan := false, true
	day := func(a, o sources.ModelSpend) map[string]map[string]sources.ModelSpend {
		return map[string]map[string]sources.ModelSpend{sampleAt.Format("2006-01-02"): {"anthropic": a, "openai": o}}
	}
	change(t, readings, "reports", func(r *sources.Reports) {
		r.Pods[0].Body.Days = day(sources.ModelSpend{USD: 2.5, Plan: &billed}, sources.ModelSpend{USD: 3.1, Plan: &plan})
		r.Pods[1].Body.Days = day(sources.ModelSpend{USD: 4, Plan: &plan}, sources.ModelSpend{USD: 6.1, Plan: &billed})
	})
	change(t, readings, sources.SourceName("spend", "app"), func(s *sources.SpendToday) { s.ModelCap = modelCap })
	return readings
}

// The box is named as the graph's label in the file reads it.
func boxMemory(t *testing.T) (words.Setup, []sources.Result) {
	t.Helper()
	setup := sampleSetup()
	setup.CentralBox = "The CI box"
	readings := quiet(t, "")
	var memory []sources.MemoryReading
	for i := 20; i >= 0; i-- {
		memory = append(memory, sources.MemoryReading{T: sampleAt.Add(-time.Duration(i)*time.Minute - 20*time.Second).Unix(), MemTotalMB: 2000, MemAvailableMB: float64(900 + 20*i),
			SwapTotalMB: 2048, SwapFreeMB: 2048 - float64(10*(20-i)), Load1: 0.3 + float64(i%4)/10, CPUs: 2,
			Top: []sources.TopProcess{{Name: "pytest", User: "agent", MB: 921}, {Name: "nats", User: "ci", MB: 50}}})
	}
	change(t, readings, "reports", func(r *sources.Reports) {
		r.Boxes = sources.BoxReadings{Told: true, Listening: time.Hour, At: sampleAt, Central: memory}
	})
	return setup, readings
}

// productBoxes is a box file's computer: the central Droplet and two product boxes, the first short of memory with process
// names a product's code could choose, the second silent for ten minutes.
func productBoxes(t *testing.T) (words.Setup, []sources.Result) {
	t.Helper()
	setup := sampleSetup()
	setup.CentralBox, setup.ProductBoxes = "sample-ci", []string{"sample-acme", "sample-beta"}
	readings := quiet(t, "")
	hour := func(newest time.Duration, total, free, swap float64, top ...sources.TopProcess) []sources.MemoryReading {
		var all []sources.MemoryReading
		for i := 20; i >= 0; i-- {
			all = append(all, sources.MemoryReading{T: sampleAt.Add(-newest - time.Duration(i)*time.Minute).Unix(), MemTotalMB: total,
				MemAvailableMB: free + float64(15*i), SwapTotalMB: 2048, SwapFreeMB: 2048 - swap + float64(10*i), Load1: 0.3 + float64(i%4)/10, CPUs: 2, Top: top})
		}
		return all
	}
	change(t, readings, "reports", func(r *sources.Reports) {
		r.Boxes = sources.BoxReadings{Told: true, Listening: time.Hour, At: sampleAt,
			Central: hour(20*time.Second, 2000, 900, 100, sources.TopProcess{Name: "nats-server", User: "nats", MB: 50}),
			Products: map[string][]sources.MemoryReading{
				"sample-acme": hour(30*time.Second, 8000, 300, 1600, sources.TopProcess{Name: `<img src=x onerror=alert(1)>`, User: `a"b&<b>`, MB: 5200},
					sources.TopProcess{Name: "two\nlines", User: "factory", MB: 900}, sources.TopProcess{Name: strings.Repeat("w", 90), User: "factory", MB: 100}),
				"sample-beta": hour(10*time.Minute, 4000, 1200, 200, sources.TopProcess{Name: "go", User: "factory", MB: 700})}}
	})
	for _, box := range []struct {
		name, place string
		cost        float64
	}{{"sample-acme", "s-4vcpu-8gb · fra1", 0.21}, {"sample-beta", "s-2vcpu-4gb · fra1", 0.11}} {
		readings = append(readings, sources.Result{Name: sources.SourceName(sources.ProductDropletKind, box.name), Label: "Droplet " + box.name,
			Value: sources.Droplet{Up: true, UpSeconds: 5400, Place: box.place, CostPerHour: 0.03571, CostSoFar: &box.cost, CreatedAt: sampleAt.Add(-90 * time.Minute)}})
	}
	return setup, readings
}

// productButtons is productBoxes with each box as the change says: what each row's button and the central Droplet's are
// drawn from. The repository's tests run on the second box.
func productButtons(t *testing.T, central sources.Droplet, merge sources.DropletMerge, running string, off ...string) (words.Setup, []sources.Result) {
	t.Helper()
	setup, readings := productBoxes(t)
	setup.BoxOf = map[string]string{"example-org/sample-app": "sample-beta"}
	change(t, readings, sources.SourceName("pulls", "app"), func(p *sources.PullRequests) {
		p.Repository = "example-org/sample-app"
		for i := range p.Pulls { // as GitHub sends them: the queue takes neither a fork nor, once approved, one with auto-merge off
			p.Pulls[i].Head.Repo.FullName, p.Pulls[i].AutoMerge = p.Repository, &struct{}{}
		}
	})
	change(t, readings, "droplet", func(d *sources.Droplet) {
		if !central.Up {
			*d = central
		}
	})
	change(t, readings, "droplet_merge", func(m *sources.DropletMerge) { *m = merge })
	if running != "" {
		change(t, readings, "activity", func(a *sources.Activity) {
			*a = sources.Activity{Log: "box.log", Action: running, Title: "Stop", Running: true, Found: true, RunningActions: []string{running}}
		})
	}
	for _, name := range off {
		change(t, readings, sources.SourceName(sources.ProductDropletKind, name), func(d *sources.Droplet) { *d = sources.Droplet{} })
	}
	return setup, readings
}

// refusedDrop is the sample's markup readings and the newest command: the plain drop of the second pod, which dev-pod refused.
func refusedDrop(t *testing.T) []sources.Result {
	t.Helper()
	readings := quiet(t, hostileMarkup)
	code := 1
	change(t, readings, "activity", func(a *sources.Activity) {
		*a = sources.Activity{Log: "drop.log", Action: "drop:sample-dev-2", Title: "Drop sample-dev-2", ExitCode: &code, Found: true,
			LastJSON: `{"name":"sample-dev-2","refused":"unpushed"}`}
	})
	return readings
}

func TestTheVariantsTheBrowserTestsDrawAreTheOnesGoProduces(t *testing.T) {
	updates := sampleSetup()
	updates.Factory.Install, updates.Factory.Back = "v0.2.0", "v0.0.9"
	boxesSetup, boxes := productBoxes(t)
	memorySetup, memory := boxMemory(t)
	up, idle, number := sources.Droplet{Up: true}, sources.DropletMerge{Up: true}, 5
	offSetup, off := productButtons(t, up, idle, "", "sample-beta")
	forcedSetup, forced := productButtons(t, sources.Droplet{CostPerHour: 0.00893}, sources.DropletMerge{}, "")
	startingSetup, starting := productButtons(t, up, sources.DropletMerge{Up: true, Merging: true, PullRequest: &number}, "start:box:sample-acme", "sample-beta")
	stoppingSetup, stopping := productButtons(t, up, idle, "stop:box:sample-acme", "sample-beta")
	for _, v := range []struct {
		file, want string
		setup      words.Setup
		readings   []sources.Result
	}{
		{"testdata/model_spend_mixed_model.json", `"striped": true`, sampleSetup(), modelDay(t, 40)},
		{"testdata/model_spend_near_model.json", `"near": true`, sampleSetup(), modelDay(t, 10)},
		{"testdata/box_memory_model.json", `"memory": {`, memorySetup, memory},
		{"testdata/product_boxes_model.json", `"title": "No health reading from sample-beta."`, boxesSetup, boxes},
		{"testdata/product_off_model.json", `"id": "start:box:sample-beta"`, offSetup, off},
		{"testdata/product_forced_model.json", `"id": "stop_now:box:sample-beta"`, forcedSetup, forced},
		{"testdata/product_starting_model.json", `"sub": "starting…"`, startingSetup, starting},
		{"testdata/product_stopping_model.json", `"note": "No Stop while sample-acme is stopping"`, stoppingSetup, stopping},
		{"testdata/factory_actions_model.json", `"id": "update:back"`, updates, quiet(t, "")},
		{"testdata/refused_drop_model.json", `"askNow": true`, sampleSetup(), refusedDrop(t)},
	} {
		got := modelOf(t, v.setup, v.readings)
		keepEqual(t, v.file, got)
		if !strings.Contains(string(got), v.want) {
			t.Errorf("%s holds no %s, so it shows nothing of what it is for", v.file, v.want)
		}
	}
}

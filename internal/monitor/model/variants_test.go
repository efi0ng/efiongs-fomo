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

func boxMemory(t *testing.T) []sources.Result {
	t.Helper()
	readings := quiet(t, "")
	var memory []sources.MemoryReading
	for i := 20; i >= 0; i-- {
		memory = append(memory, sources.MemoryReading{T: sampleAt.Add(-time.Duration(i)*time.Minute - 20*time.Second).Unix(), MemTotalMB: 2000, MemAvailableMB: float64(900 + 20*i),
			SwapTotalMB: 2048, SwapFreeMB: 2048 - float64(10*(20-i)), Load1: 0.3 + float64(i%4)/10, CPUs: 2,
			Top: []sources.TopProcess{{Name: "pytest", User: "agent", MB: 921}, {Name: "nats", User: "ci", MB: 50}}})
	}
	return append(readings, sources.Result{Name: "box_memory", Label: "CI box memory", Value: sources.BoxMemory{Readings: memory}})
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
	for _, v := range []struct {
		file, want string
		setup      words.Setup
		readings   []sources.Result
	}{
		{"testdata/model_spend_mixed_model.json", `"striped": true`, sampleSetup(), modelDay(t, 40)},
		{"testdata/model_spend_near_model.json", `"near": true`, sampleSetup(), modelDay(t, 10)},
		{"testdata/box_memory_model.json", `"memory": {`, sampleSetup(), boxMemory(t)},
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

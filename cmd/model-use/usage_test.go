package main

import (
	"github.com/efi0ng/efiongs-fomo/internal/prices"

	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func builtin(t *testing.T) prices.List {
	t.Helper()
	list, err := prices.Parse(prices.Builtin)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func at(v float64) *float64 { return &v }

const (
	day10 = 1796860800.0 // 2026-12-10T00:00:00Z
	day11 = 1796947200.0
)

// Claims 1 and 2: each model's dollars, by hand, add up to the usd of the same messages (a recorded cost, a long
// prompt, both cache-write kinds); a message with no time counts in models only.
func TestModelUseAddsUpAndATimelessMessageCountsInModelsOnly(t *testing.T) {
	list := builtin(t)
	usages := []prices.Message{
		{Model: "claude-opus-5-5", At: at(day10 + 43200), Tokens: [prices.Kinds]int64{prices.KindInput: 1e6, prices.KindOutput: 1e6, prices.KindCacheRead: 1e6, prices.KindCacheWrite5m: 1e6, prices.KindCacheWrite1h: 1e6}}, // 4+20+0.2+5+8
		{Model: "claude-opus-5-5", At: at(day11 + 100), Recorded: 0.5, Tokens: [prices.Kinds]int64{prices.KindOutput: 1000}},
		{Model: "claude-opus-5-5", Tokens: [prices.Kinds]int64{prices.KindOutput: 1e6}},                         // 20, no time
		{Model: "claude-haiku-5-5", At: at(day11 + 200), Tokens: [prices.Kinds]int64{prices.KindInput: 200000}}, // long prompt: 0.5 per million
	}
	totals := modelUse(usages, list)
	opus := totals.Models["claude-opus-5-5"]
	if opus.Input != 1e6 || opus.Output != 2001000 || opus.CacheRead != 1e6 || opus.CacheWritten != 2e6 || math.Abs(float64(*opus.Usd)-57.7) > 1e-9 {
		t.Errorf("opus %+v", opus)
	}
	if got := totals.Models["claude-haiku-5-5"]; got.Input != 200000 || math.Abs(float64(*got.Usd)-0.1) > 1e-9 {
		t.Errorf("haiku %+v", got)
	}
	var sum float64
	for _, m := range totals.Models {
		sum += float64(*m.Usd)
	}
	if want := modelCost(usages, list, testNow(t), false, true).Usd; math.Abs(sum-want) > 1e-3 {
		t.Errorf("models add up to %v, status prices %v", sum, want)
	}
	if len(totals.Days) != 2 || totals.Days["2026-12-10"]["claude-opus-5-5"].Output != 1e6 || totals.Days["2026-12-11"]["claude-opus-5-5"].Output != 1000 {
		t.Errorf("days %+v", totals.Days)
	}
	if totals.Days["2026-12-11"]["claude-haiku-5-5"] == nil {
		t.Errorf("both models are named on day 11: %+v", totals.Days["2026-12-11"])
	}
}

// Claim 3: a model's usd is null exactly when the model is in unpriced, never a false 0; its counts stay.
func TestAModelWithAnUnpricedMessageHasNullUsdAndItsCounts(t *testing.T) {
	list, err := prices.Parse([]byte(`{"per_million_usd": {"model-x": {"input": 2, "output": 10}, "claude-opus-5-5": {"output": 20}}}`))
	if err != nil {
		t.Fatal(err)
	}
	usages := []prices.Message{
		{Model: "model-x", At: at(day10 + 1), Tokens: [prices.Kinds]int64{prices.KindInput: 1e6}},
		{Model: "model-x", At: at(day10 + 2), Tokens: [prices.Kinds]int64{prices.KindCacheWrite5m: 7}}, // a kind with no price
		{Model: "claude-new-9", At: at(day10 + 3), Tokens: [prices.Kinds]int64{prices.KindOutput: 5}},
		{Model: "claude-opus-5-5", At: at(day10 + 4), Tokens: [prices.Kinds]int64{prices.KindOutput: 1e6}},
	}
	totals := modelUse(usages, list)
	for model, wantIn := range map[string]int64{"model-x": 1e6, "claude-new-9": 0} {
		if got := totals.Models[model]; got.Usd != nil || got.Input != wantIn {
			t.Errorf("%s: %+v", model, got)
		}
		if totals.Days["2026-12-10"][model].Usd != nil {
			t.Errorf("%s: a day's usd is null too", model)
		}
	}
	if totals.Models["model-x"].CacheWritten != 7 || totals.Models["claude-new-9"].Output != 5 {
		t.Errorf("counts kept: %+v", totals.Models)
	}
	if opus := totals.Models["claude-opus-5-5"]; opus.Usd == nil || *opus.Usd != 20 {
		t.Errorf("a priced model keeps its dollars: %+v", opus)
	}
	listed := modelCost(usages, list, testNow(t), false, true).Unpriced
	if len(listed) != 2 || listed[0] != "claude-new-9" || listed[1] != "model-x" {
		t.Errorf("unpriced %v", listed)
	}
}

func testNow(t *testing.T) (now time.Time) {
	t.Helper()
	_, now = loadCases(t)
	return now
}

// Claim 4: tokens in sessions follow the claimed-message ownership of the dollars: nothing counted twice.
func TestSessionTokensFollowClaimedMessageOwnership(t *testing.T) {
	_, now := loadCases(t)
	out, _, code := runCase(t, []string{"sessions", "--since", "0", "--home", buildHome(t, "resumed")}, now)
	if code != 0 {
		t.Fatal(out)
	}
	var output, usd float64
	for _, s := range decode(t, out).(map[string]any)["sessions"].([]any) {
		entry := s.(map[string]any)
		output += entry["models"].(map[string]any)["claude-opus-5-5"].(map[string]any)["output"].(float64)
		usd += entry["usd"].(float64)
	}
	if output != 6.5e6 || usd != 130 { // $20 per million output tokens
		t.Errorf("output tokens %v for $%v", output, usd)
	}
}

// Claim 5 and the command: one line; a harness that ran and cannot be read is named and the others are still given.
func TestUsageNamesAnUnreadableHarnessAndStillGivesTheRest(t *testing.T) {
	_, now := loadCases(t)
	home := buildHome(t, "claude")
	run := func() (string, map[string]any) {
		out, errs, code := runCase(t, []string{"usage", "--home", home}, now)
		if code != 0 || errs != "" {
			t.Fatalf("exit %d, stderr %q", code, errs)
		}
		return out, decode(t, out).(map[string]any)
	}
	out, parsed := run()
	if strings.Count(out, "\n") != 1 || len(parsed["unreadable"].([]any)) != 0 || parsed["v"] != 1.0 || parsed["kind"] != "usage" {
		t.Errorf("%s", out)
	}
	if err := os.MkdirAll(filepath.Dir(opencodePath(home)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(opencodePath(home), []byte("not a database"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, parsed = run()
	unreadable := parsed["unreadable"].([]any)
	if len(unreadable) != 1 || unreadable[0] != "opencode" || len(parsed["models"].(map[string]any)) == 0 {
		t.Errorf("unreadable %v, models %v", unreadable, parsed["models"])
	}
}

// A usage line stays within 8000 bytes, which the guard enforces by dropping a longer line whole: the days go first and
// say so, then the models too; a line that fits is untouched.
func TestUsageLineIsCutToFitAndSaysWhatWasDropped(t *testing.T) {
	big := func(models, days int) usageLine {
		line := usageLine{V: 1, Kind: "usage", Models: modelsByName{}, Days: map[string]modelsByName{}, Unreadable: []string{}}
		for m := 0; m < models; m++ {
			line.Models[fmt.Sprintf("model-%04d", m)] = &modelFigures{}
		}
		for d := 0; d < days; d++ {
			line.Days[fmt.Sprintf("2026-01-%03d", d)] = line.Models
		}
		return line
	}
	for name, c := range map[string]struct {
		line                  usageLine
		models, days, dropped string
	}{
		"fits":            {big(2, 2), "2", "2", ""},
		"too many days":   {big(5, 100), "5", "0", `"days_dropped":true`},
		"too many models": {big(400, 1), "0", "0", `"models_dropped":true`},
	} {
		t.Run(name, func(t *testing.T) {
			text, err := fitUsage(c.line)
			var got struct {
				Models, Days map[string]any
			}
			if err != nil || len(text) > maxUsageLine || json.Unmarshal([]byte(text), &got) != nil ||
				fmt.Sprint(len(got.Models)) != c.models || fmt.Sprint(len(got.Days)) != c.days || strings.Contains(text, "dropped") != (c.dropped != "") || !strings.Contains(text, c.dropped) {
				t.Errorf("%d bytes, err %v: %.200s", len(text), err, text)
			}
		})
	}
}

package main

import (
	"sort"

	"github.com/efi0ng/efiongs-fomo/internal/prices"
)

// modelFigures is one model's tokens and dollars. Usd is null when any message of the model had no price: a false
// $0 never stands for an unknown cost.
type modelFigures struct {
	Input        int64    `json:"input"`
	Output       int64    `json:"output"`
	CacheRead    int64    `json:"cache_read"`
	CacheWritten int64    `json:"cache_written"` // the 5-minute and 1-hour writes added together
	Usd          *pyFloat `json:"usd"`
}

type modelsByName = map[string]*modelFigures

// modelTotals are the tokens and dollars by model, and by UTC day (a message with no time counts only in models).
type modelTotals struct {
	Models modelsByName
	Days   map[string]modelsByName
}

// modelUse prices each message as modelCost does, so each model's dollars add up to the usd of the same messages.
func modelUse(usages []prices.Message, list prices.List) modelTotals {
	type sum struct {
		figures modelFigures
		usd     float64
	}
	models := map[string]*sum{}
	days := map[string]map[string]*sum{}
	unpriced := map[string]bool{}
	add := func(into map[string]*sum, m prices.Message, usd float64) {
		s := into[m.Model]
		if s == nil {
			s = &sum{}
			into[m.Model] = s
		}
		s.figures.Input += m.Tokens[prices.KindInput]
		s.figures.Output += m.Tokens[prices.KindOutput]
		s.figures.CacheRead += m.Tokens[prices.KindCacheRead]
		s.figures.CacheWritten += m.Tokens[prices.KindCacheWrite5m] + m.Tokens[prices.KindCacheWrite1h]
		s.usd += usd
	}
	for _, m := range usages {
		usd, priced := list.CostOf(m)
		if !priced {
			unpriced[m.Model] = true
		}
		add(models, m, usd)
		if m.At != nil {
			day := dayOf(*m.At)
			if days[day] == nil {
				days[day] = map[string]*sum{}
			}
			add(days[day], m, usd)
		}
	}
	finish := func(from map[string]*sum) modelsByName {
		out := modelsByName{}
		for model, s := range from {
			figures := s.figures
			if !unpriced[model] {
				usd := pyFloat(round4(s.usd))
				figures.Usd = &usd
			}
			out[model] = &figures
		}
		return out
	}
	totals := modelTotals{Models: finish(models), Days: map[string]modelsByName{}}
	for day, by := range days {
		totals.Days[day] = finish(by)
	}
	return totals
}

type usageLine struct {
	V          int                     `json:"v"`
	Kind       string                  `json:"kind"`
	Models     modelsByName            `json:"models"`
	Days       map[string]modelsByName `json:"days"`
	Unreadable []string                `json:"unreadable"`
	// DaysDropped and ModelsDropped say that the line was cut to fit maxUsageLine; the figures are then empty, not zero.
	DaysDropped   bool `json:"days_dropped,omitempty"`
	ModelsDropped bool `json:"models_dropped,omitempty"`
}

// maxUsageLine is below the guard's limit of 8192 bytes on a usage line, which it drops whole.
const maxUsageLine = 8000

// fitUsage is the line as one JSON text within maxUsageLine: past it the days go first (marked days_dropped), then the
// models too (marked models_dropped), so the guard never drops the line without a word.
func fitUsage(line usageLine) (string, error) {
	text, err := encodeLine(line)
	if err != nil || len(text) <= maxUsageLine {
		return text, err
	}
	line.Days, line.DaysDropped = map[string]modelsByName{}, true
	if text, err = encodeLine(line); err != nil || len(text) <= maxUsageLine {
		return text, err
	}
	line.Models, line.ModelsDropped = modelsByName{}, true
	return encodeLine(line)
}

// usageOf is the model use of every harness that can be read, as status reads them; a harness that ran and cannot
// be read is named, and the rest are still given.
func usageOf(o options) usageLine {
	var usages []prices.Message
	unreadable := []string{}
	for _, result := range readHarnesses(o.home) {
		if !result.readable {
			unreadable = append(unreadable, result.harness)
			continue
		}
		usages = append(usages, result.usages...)
	}
	sort.Strings(unreadable)
	totals := modelUse(usages, o.prices)
	return usageLine{V: 1, Kind: "usage", Models: totals.Models, Days: totals.Days, Unreadable: unreadable}
}

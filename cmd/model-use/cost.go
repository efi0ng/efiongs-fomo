package main

import (
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/prices"
)

// providerOf is by the model's name: no run says its provider.
func providerOf(model string) string {
	switch {
	case strings.HasPrefix(model, "claude-"):
		return "anthropic"
	case strings.HasPrefix(model, "gpt-"), len(model) >= 2 && model[0] == 'o' && model[1] >= '0' && model[1] <= '9':
		return "openai"
	}
	return "other"
}

// planUse is the one place a route is decided: Anthropic is the subscription, OpenAI the subscription unless the paid
// key is the route, anything else money.
func planUse(provider string, paid bool) bool {
	return provider == "anthropic" || (provider == "openai" && !paid)
}

// figures are one provider's use: its dollars, whether a message of it had no price, whether the route is a plan.
type figures struct {
	Usd      pyFloat `json:"usd"`
	Unpriced bool    `json:"unpriced"`
	Plan     bool    `json:"plan"`
}

type byProvider = orderedMap[*figures]

type cost struct {
	Usd       float64
	Unpriced  []string
	Providers *byProvider
	Days      *orderedMap[*byProvider]
}

func round4(x float64) float64 {
	rounded, _ := strconv.ParseFloat(strconv.FormatFloat(x, 'f', 4, 64), 64)
	return rounded
}

// dayOf is the UTC day of a time in epoch seconds.
func dayOf(at float64) string {
	return time.UnixMicro(int64(math.Round(at * 1e6))).UTC().Format("2006-01-02")
}

// modelCost is the usd and the unpriced model names over the usages, the same by provider, and by UTC day: today and
// yesterday, or with everyDay each day with use. A message with no readable time counts in providers and marks today
// unpriced; an unpriced model marks only its own provider.
func modelCost(usages []prices.Message, list prices.List, now time.Time, paid, everyDay bool) cost {
	today := now.UTC().Format("2006-01-02")
	days := &orderedMap[*byProvider]{}
	if !everyDay {
		days.set(now.UTC().AddDate(0, 0, -1).Format("2006-01-02"), &byProvider{})
		days.set(today, &byProvider{})
	}
	providers := &byProvider{}
	var total float64
	unpriced := map[string]bool{}
	add := func(into *byProvider, provider string, usd float64, priced bool) {
		entry, ok := into.get(provider)
		if !ok {
			entry = &figures{Plan: planUse(provider, paid)}
			into.set(provider, entry)
		}
		entry.Usd += pyFloat(usd)
		entry.Unpriced = entry.Unpriced || !priced
	}
	for _, m := range usages {
		usd, priced := list.CostOf(m)
		total += usd
		if !priced {
			unpriced[m.Model] = true
		}
		provider := providerOf(m.Model)
		add(providers, provider, usd, priced)
		day := today
		if m.At != nil {
			day = dayOf(*m.At)
		}
		if _, listed := days.get(day); everyDay || listed {
			figs, ok := days.get(day)
			if !ok {
				figs = &byProvider{}
				days.set(day, figs)
			}
			add(figs, provider, usd, priced && m.At != nil)
		}
	}
	names := make([]string, 0, len(unpriced))
	for model := range unpriced {
		names = append(names, model)
	}
	sort.Strings(names)
	round := func(by *byProvider) {
		for _, entry := range by.vals {
			entry.Usd = pyFloat(round4(float64(entry.Usd)))
		}
	}
	round(providers)
	for _, by := range days.vals {
		round(by)
	}
	return cost{Usd: round4(total), Unpriced: names, Providers: providers, Days: days}
}

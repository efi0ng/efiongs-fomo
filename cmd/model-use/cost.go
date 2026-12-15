package main

import (
	_ "embed"
	"encoding/json"
	"math"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Token kinds, in the order a price is summed.
const (
	kindInput = iota
	kindOutput
	kindCacheRead
	kindCacheWrite5m
	kindCacheWrite1h
	kinds
)

var kindNames = [kinds]string{"input", "output", "cache_read", "cache_write_5m", "cache_write_1h"}

// message is one priced model message, whichever harness kept it: the one place a harness's reading meets the price list.
type message struct {
	Model    string
	Recorded float64 // the cost the harness wrote; 0 when it wrote none
	At       *float64
	Tokens   [kinds]int64
}

//go:embed prices.json
var builtinPrices []byte

// priceEntry is the USD per million tokens of a model: a rate for each kind that has a price, and the rates that
// replace them when a prompt is longer than longOver tokens.
type priceEntry struct {
	rates    map[string]float64
	long     map[string]float64
	longOver float64
}

type priceList map[string]priceEntry

// parsePrices reads `{"per_million_usd": {model: {kind: usd, "long_prompt": {"over_tokens": n, kind: usd}}}}`.
func parsePrices(data []byte) (priceList, error) {
	var file struct {
		PerMillion map[string]map[string]any `json:"per_million_usd"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, err
	}
	list := priceList{}
	for model, raw := range file.PerMillion {
		entry := priceEntry{rates: map[string]float64{}}
		for key, value := range raw {
			switch v := value.(type) {
			case float64:
				entry.rates[key] = v
			case map[string]any:
				if over, ok := v["over_tokens"].(float64); ok && key == "long_prompt" {
					entry.longOver, entry.long = over, map[string]float64{}
					for kind, rate := range v {
						if r, ok := rate.(float64); ok {
							entry.long[kind] = r
						}
					}
				}
			}
		}
		list[model] = entry
	}
	return list, nil
}

// loadPrices is the built-in list, or the file's when path is given; a file that cannot be read gives an empty list
// (every model unpriced, never a false $0) and its reason.
func loadPrices(path string) (priceList, error) {
	data := builtinPrices
	if path != "" {
		var err error
		if data, err = os.ReadFile(path); err != nil {
			return priceList{}, err
		}
	}
	list, err := parsePrices(data)
	if err != nil {
		return priceList{}, err
	}
	return list, nil
}

var modelSuffix = regexp.MustCompile(`(\[.*\]|-\d{8})$`)

func (p priceList) forModel(model string) (priceEntry, bool) {
	entry, ok := p[modelSuffix.ReplaceAllString(model, "")]
	return entry, ok
}

// costOf is the recorded cost when there is one, else tokens times the list price; priced is false when a count has no price.
func (p priceList) costOf(m message) (usd float64, priced bool) {
	if m.Recorded != 0 {
		return m.Recorded, true
	}
	var nonzero bool
	for _, n := range m.Tokens {
		nonzero = nonzero || n != 0
	}
	if !nonzero {
		return 0, true
	}
	entry, ok := p.forModel(m.Model)
	if !ok {
		return 0, false
	}
	rates := entry.rates
	if entry.long != nil && float64(m.Tokens[kindInput]+m.Tokens[kindCacheRead]+m.Tokens[kindCacheWrite5m]+m.Tokens[kindCacheWrite1h]) > entry.longOver {
		rates = map[string]float64{}
		for kind, rate := range entry.rates {
			rates[kind] = rate
		}
		for kind, rate := range entry.long {
			rates[kind] = rate
		}
	}
	var sum float64
	for kind, n := range m.Tokens {
		rate, has := rates[kindNames[kind]]
		if n != 0 && !has {
			return 0, false
		}
		sum += float64(n) * rate
	}
	return sum / 1e6, true
}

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
func modelCost(usages []message, prices priceList, now time.Time, paid, everyDay bool) cost {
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
		usd, priced := prices.costOf(m)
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

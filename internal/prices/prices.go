// Package prices is the Factory's model price list and the arithmetic over it: `model-use` prices what a harness kept,
// and `review` prices a step the harness gave no cost for.
package prices

import (
	_ "embed"
	"encoding/json"
	"os"
	"regexp"
)

// Token kinds, in the order a price is summed.
const (
	KindInput = iota
	KindOutput
	KindCacheRead
	KindCacheWrite5m
	KindCacheWrite1h
	Kinds
)

var kindNames = [Kinds]string{"input", "output", "cache_read", "cache_write_5m", "cache_write_1h"}

// Message is one priced model message, whichever harness kept it: the one place a harness's reading meets the price list.
type Message struct {
	Model    string
	Recorded float64 // the cost the harness wrote; 0 when it wrote none
	At       *float64
	Tokens   [Kinds]int64
	Summed   bool // the sum of several requests: never priced at a long prompt's rates
}

//go:embed prices.json
var Builtin []byte

// entry is the USD per million tokens of a model: a rate for each kind that has a price, and the rates that replace
// them when a prompt is longer than longOver tokens.
type entry struct {
	rates    map[string]float64
	long     map[string]float64
	longOver float64
}

// List is the price of each model, by name.
type List map[string]entry

// Parse reads `{"per_million_usd": {model: {kind: usd, "long_prompt": {"over_tokens": n, kind: usd}}}}`.
func Parse(data []byte) (List, error) {
	var file struct {
		PerMillion map[string]map[string]any `json:"per_million_usd"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, err
	}
	list := List{}
	for model, raw := range file.PerMillion {
		e := entry{rates: map[string]float64{}}
		for key, value := range raw {
			switch v := value.(type) {
			case float64:
				e.rates[key] = v
			case map[string]any:
				if over, ok := v["over_tokens"].(float64); ok && key == "long_prompt" {
					e.longOver, e.long = over, map[string]float64{}
					for kind, rate := range v {
						if r, ok := rate.(float64); ok {
							e.long[kind] = r
						}
					}
				}
			}
		}
		list[model] = e
	}
	return list, nil
}

// Load is the built-in list, or the file's when path is given; a file that cannot be read gives an empty list (every
// model unpriced, never a false $0) and its reason.
func Load(path string) (List, error) {
	data := Builtin
	if path != "" {
		var err error
		if data, err = os.ReadFile(path); err != nil {
			return List{}, err
		}
	}
	list, err := Parse(data)
	if err != nil {
		return List{}, err
	}
	return list, nil
}

var modelSuffix = regexp.MustCompile(`(\[.*\]|-\d{8})$`)

func (p List) forModel(model string) (entry, bool) {
	e, ok := p[modelSuffix.ReplaceAllString(model, "")]
	return e, ok
}

// WritesAtInput is m with its cache-write tokens counted as fresh input when the model's list has no rate for that
// kind of write (the built-in list prices both kinds for every model; a price file may not): a read of a harness that
// must never leave a step unpriced uses it; `model-use` does not, and leaves such a message unpriced.
func (p List) WritesAtInput(m Message) Message {
	e, ok := p.forModel(m.Model)
	if !ok {
		return m
	}
	for _, kind := range []int{KindCacheWrite5m, KindCacheWrite1h} {
		if _, has := e.rates[kindNames[kind]]; !has {
			m.Tokens[KindInput] += m.Tokens[kind]
			m.Tokens[kind] = 0
		}
	}
	return m
}

// CostOf is the recorded cost when there is one, else tokens times the list price; priced is false when a count has no price.
// A message of more prompt tokens than the model's long-prompt threshold has the long rates, unless it is Summed.
func (p List) CostOf(m Message) (usd float64, priced bool) {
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
	e, ok := p.forModel(m.Model)
	if !ok {
		return 0, false
	}
	rates := e.rates
	if e.long != nil && !m.Summed && float64(m.Tokens[KindInput]+m.Tokens[KindCacheRead]+m.Tokens[KindCacheWrite5m]+m.Tokens[KindCacheWrite1h]) > e.longOver {
		rates = map[string]float64{}
		for kind, rate := range e.rates {
			rates[kind] = rate
		}
		for kind, rate := range e.long {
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

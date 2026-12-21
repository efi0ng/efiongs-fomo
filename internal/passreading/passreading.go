// Package passreading is the line `model-use pass` prints and `review` reads: what one pass spent, whole. The same
// line comes while the pass runs and once after it; each holds the whole spend, so a lost line is made good by the next.
package passreading

import (
	"encoding/json"
	"math"
	"sort"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/prices"
)

// Kind marks the line among a pass's own output.
const Kind = "pass"

// Reading is the spend of one pass. Usd is nil, never 0, when a model of the pass has no price: its dollars are then
// not known. A reading that could not be made at all is no line.
type Reading struct {
	V            int      `json:"v"`
	Kind         string   `json:"kind"`
	Usd          *float64 `json:"usd"`
	Input        int64    `json:"input"`
	Output       int64    `json:"output"`
	CacheRead    int64    `json:"cache_read"`
	CacheWritten int64    `json:"cache_written"`
	Unpriced     []string `json:"unpriced"`
}

// Of is the whole spend of the usages. A cache write with no price counts at the input price, as `review` counts it.
func Of(usages []prices.Message, list prices.List) Reading {
	r := Reading{V: 1, Kind: Kind, Unpriced: []string{}}
	var usd float64
	unpriced := map[string]bool{}
	for _, m := range usages {
		m = list.WritesAtInput(m)
		cost, priced := list.CostOf(m)
		if !priced {
			unpriced[m.Model] = true
		}
		usd += cost
		r.Input += m.Tokens[prices.KindInput]
		r.Output += m.Tokens[prices.KindOutput]
		r.CacheRead += m.Tokens[prices.KindCacheRead]
		r.CacheWritten += m.Tokens[prices.KindCacheWrite5m] + m.Tokens[prices.KindCacheWrite1h]
	}
	for model := range unpriced {
		r.Unpriced = append(r.Unpriced, model)
	}
	sort.Strings(r.Unpriced)
	if len(unpriced) == 0 {
		rounded := math.Round(usd*1e6) / 1e6
		r.Usd = &rounded
	}
	return r
}

// Line is the reading as one line of JSON, with no line break.
func (r Reading) Line() string {
	text, _ := json.Marshal(r)
	return string(text)
}

// Parse reads a line of a pass's output: false for anything that is not a reading, such as a harness's own line.
func Parse(line string) (Reading, bool) {
	line = strings.TrimSpace(line)
	if !strings.HasPrefix(line, "{") {
		return Reading{}, false
	}
	var r Reading
	if json.Unmarshal([]byte(line), &r) != nil || r.Kind != Kind || r.V != 1 {
		return Reading{}, false
	}
	return r, true
}

// Last is the last reading in a command's output, and false when it holds none.
func Last(out string) (Reading, bool) {
	lines := strings.Split(out, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if r, ok := Parse(lines[i]); ok {
			return r, true
		}
	}
	return Reading{}, false
}

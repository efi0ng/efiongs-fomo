package prices_test

import (
	"math"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/prices"
)

func tokens(kinds map[int]int64) (t [prices.Kinds]int64) {
	for kind, n := range kinds {
		t[kind] = n
	}
	return t
}

func TestCostOf(t *testing.T) {
	list, err := prices.Parse(prices.Builtin)
	if err != nil {
		t.Fatal(err)
	}
	// a price file may leave a kind out: such a count is unpriced, never $0
	partial, err := prices.Parse([]byte(`{"per_million_usd": {"model-x": {"input": 1, "output": 2}}}`))
	if err != nil {
		t.Fatal(err)
	}
	every := tokens(map[int]int64{prices.KindInput: 1e6, prices.KindOutput: 1e6, prices.KindCacheRead: 1e6, prices.KindCacheWrite5m: 1e6, prices.KindCacheWrite1h: 1e6})
	cases := []struct {
		name    string
		list    prices.List
		message prices.Message
		usd     float64
		priced  bool
	}{
		{"recorded wins", list, prices.Message{Model: "claude-opus-5-5", Recorded: 0.5, Tokens: tokens(map[int]int64{prices.KindInput: 1e6})}, 0.5, true},
		{"no tokens", list, prices.Message{Model: "unknown"}, 0, true},
		{"unknown model", list, prices.Message{Model: "unknown", Tokens: tokens(map[int]int64{prices.KindInput: 1})}, 0, false},
		{"date suffix", list, prices.Message{Model: "claude-sonnet-5-5-20261201", Tokens: tokens(map[int]int64{prices.KindInput: 1e6})}, 2, true},
		{"context suffix", list, prices.Message{Model: "claude-sonnet-5-5[1m]", Tokens: tokens(map[int]int64{prices.KindInput: 1e6})}, 2, true},
		{"long prompt rates", list, prices.Message{Model: "claude-haiku-5-5", Tokens: tokens(map[int]int64{prices.KindInput: 100001})}, 100001 * 0.5 / 1e6, true},
		{"short prompt rates", list, prices.Message{Model: "claude-haiku-5-5", Tokens: tokens(map[int]int64{prices.KindInput: 100000})}, 100000 * 0.1 / 1e6, true},
		{"a kind with no price", partial, prices.Message{Model: "model-x", Tokens: tokens(map[int]int64{prices.KindCacheWrite5m: 1})}, 0, false},
		// each kind at 1M: input + output + cache read + 5m (OpenAI: 30 min) + 1h (OpenAI: 12 h) writes
		{"opus 5.6", list, prices.Message{Model: "claude-opus-5-6", Tokens: every}, 4 + 20 + 0.2 + 5 + 8, true},
		{"sonnet 5.6", list, prices.Message{Model: "claude-sonnet-5-6", Tokens: every}, 2 + 10 + 0.1 + 2.5 + 4, true},
		{"astra 6.3, over the threshold", list, prices.Message{Model: "gpt-6.3-astra", Tokens: every}, 16 + 60 + 0.8 + 20 + 40, true},
		{"an OpenAI cache write", list, prices.Message{Model: "gpt-6.2-sol", Tokens: tokens(map[int]int64{prices.KindCacheWrite5m: 1000, prices.KindCacheWrite1h: 1000})}, 1000*2.5/1e6 + 1000*5.0/1e6, true},
		{"astra 6 cache writes", list, prices.Message{Model: "gpt-6-astra", Tokens: tokens(map[int]int64{prices.KindCacheWrite5m: 1000, prices.KindCacheWrite1h: 1000})}, 1000*12.5/1e6 + 1000*25.0/1e6, true},
		{"luna cache writes", list, prices.Message{Model: "gpt-6-luna", Tokens: tokens(map[int]int64{prices.KindCacheWrite5m: 1000, prices.KindCacheWrite1h: 1000})}, 1000*0.125/1e6 + 1000*0.25/1e6, true},
		// the threshold counts input, cache reads and cache writes together
		{"272,000 prompt tokens: short", list, prices.Message{Model: "gpt-6.2-sol", Tokens: tokens(map[int]int64{prices.KindInput: 100000, prices.KindCacheRead: 100000, prices.KindCacheWrite5m: 72000, prices.KindOutput: 1000})}, (100000*2 + 100000*0.1 + 72000*2.5 + 1000*10) / 1e6, true},
		{"272,001 prompt tokens: long", list, prices.Message{Model: "gpt-6.2-sol", Tokens: tokens(map[int]int64{prices.KindInput: 100000, prices.KindCacheRead: 100000, prices.KindCacheWrite5m: 72001, prices.KindOutput: 1000})}, (100000*4 + 100000*0.2 + 72001*5 + 1000*15) / 1e6, true},
		{"luna, long", list, prices.Message{Model: "gpt-6-luna", Tokens: tokens(map[int]int64{prices.KindInput: 272001, prices.KindOutput: 1000})}, (272001*0.2 + 1000*0.75) / 1e6, true},
		{"astra 6, long", list, prices.Message{Model: "gpt-6-astra", Tokens: tokens(map[int]int64{prices.KindInput: 272001, prices.KindCacheRead: 1000, prices.KindCacheWrite1h: 1000})}, (272001*20 + 1000*2 + 1000*50) / 1e6, true},
		{"a summed usage over the threshold: short", list, prices.Message{Model: "gpt-6.2-sol", Summed: true, Tokens: tokens(map[int]int64{prices.KindInput: 300000})}, 300000 * 2 / 1e6, true},
		{"a summed Haiku usage over the threshold: short", list, prices.Message{Model: "claude-haiku-5-5", Summed: true, Tokens: tokens(map[int]int64{prices.KindInput: 200000})}, 200000 * 0.1 / 1e6, true},
	}
	for _, c := range cases {
		if usd, priced := c.list.CostOf(c.message); math.Abs(usd-c.usd) > 1e-12 || priced != c.priced {
			t.Errorf("%s: got %v, %v, want %v, %v", c.name, usd, priced, c.usd, c.priced)
		}
	}
}

// WritesAtInput counts a cache write at the input price only where the list has no rate for it.
func TestWritesAtInput(t *testing.T) {
	list, err := prices.Parse([]byte(`{"per_million_usd": {"model-x": {"input": 1, "output": 2}, "model-y": {"input": 1, "cache_write_5m": 2, "cache_write_1h": 3}}}`))
	if err != nil {
		t.Fatal(err)
	}
	writes := tokens(map[int]int64{prices.KindInput: 1, prices.KindCacheWrite5m: 10, prices.KindCacheWrite1h: 100})
	if got := list.WritesAtInput(prices.Message{Model: "model-x", Tokens: writes}).Tokens; got != tokens(map[int]int64{prices.KindInput: 111}) {
		t.Errorf("no write rates: %v", got)
	}
	if got := list.WritesAtInput(prices.Message{Model: "model-y", Tokens: writes}).Tokens; got != writes {
		t.Errorf("write rates kept: %v", got)
	}
}

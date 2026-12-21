package prices_test

import (
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/prices"
)

func TestCostOf(t *testing.T) {
	list, err := prices.Parse(prices.Builtin)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name    string
		message prices.Message
		usd     float64
		priced  bool
	}{
		{"recorded wins", prices.Message{Model: "claude-opus-5-5", Recorded: 0.5, Tokens: [prices.Kinds]int64{prices.KindInput: 1e6}}, 0.5, true},
		{"no tokens", prices.Message{Model: "unknown"}, 0, true},
		{"unknown model", prices.Message{Model: "unknown", Tokens: [prices.Kinds]int64{prices.KindInput: 1}}, 0, false},
		{"date suffix", prices.Message{Model: "claude-sonnet-5-5-20261201", Tokens: [prices.Kinds]int64{prices.KindInput: 1e6}}, 2, true},
		{"context suffix", prices.Message{Model: "claude-sonnet-5-5[1m]", Tokens: [prices.Kinds]int64{prices.KindInput: 1e6}}, 2, true},
		{"long prompt rates", prices.Message{Model: "claude-haiku-5-5", Tokens: [prices.Kinds]int64{prices.KindInput: 100001}}, 100001 * 0.5 / 1e6, true},
		{"short prompt rates", prices.Message{Model: "claude-haiku-5-5", Tokens: [prices.Kinds]int64{prices.KindInput: 100000}}, 100000 * 0.1 / 1e6, true},
		{"a kind with no price", prices.Message{Model: "gpt-6.2-sol", Tokens: [prices.Kinds]int64{prices.KindCacheWrite5m: 1}}, 0, false},
	}
	for _, c := range cases {
		if usd, priced := list.CostOf(c.message); usd != c.usd || priced != c.priced {
			t.Errorf("%s: got %v, %v, want %v, %v", c.name, usd, priced, c.usd, c.priced)
		}
	}
}

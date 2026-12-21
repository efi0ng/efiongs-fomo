package passreading_test

import (
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/passreading"
	"github.com/efi0ng/efiongs-fomo/internal/prices"
)

// Claim 1: a cache write the list has no price for is priced at the input rate (gpt-6.2-sol: $2 a million) but still
// reported as a cache write, and a model
// with no price makes the dollars unknown (null), never the sum of the rest.
func TestAWriteWithNoPriceCountsAtInputAndAnUnpricedModelMakesTheSpendUnknown(t *testing.T) {
	list, err := prices.Parse(prices.Builtin)
	if err != nil {
		t.Fatal(err)
	}
	write := func(model string) prices.Message {
		m := prices.Message{Model: model}
		m.Tokens[prices.KindInput], m.Tokens[prices.KindCacheWrite5m] = 1_000_000, 1_000_000
		return m
	}
	r := passreading.Of([]prices.Message{write("gpt-6.2-sol")}, list)
	if r.Usd == nil || *r.Usd != 4 || r.Input != 1_000_000 || r.CacheWritten != 1_000_000 {
		t.Errorf("priced: %+v", r)
	}
	r = passreading.Of([]prices.Message{write("gpt-6.2-sol"), write("no-such-model")}, list)
	if r.Usd != nil || len(r.Unpriced) != 1 || r.Unpriced[0] != "no-such-model" {
		t.Errorf("unpriced: %+v", r)
	}
	if back, ok := passreading.Last("\nnoise\n" + r.Line() + "\n"); !ok || back.Usd != nil || back.Input != r.Input {
		t.Errorf("round trip: %+v %v", back, ok)
	}
}

package browsertest

import (
	"fmt"
	"strings"
	"testing"
)

const (
	mixedFile = "../internal/monitor/model/testdata/model_spend_mixed_model.json"
	nearFile  = "../internal/monitor/model/testdata/model_spend_near_model.json"
	bar       = `.group:has(h4 span:text-is("Today")) .spend:last-of-type`
)

func TestTheModelSpendBarDrawsBilledMoneyFirstSubscriptionUseStripedAndRedNearTheCap(t *testing.T) {
	for _, engine := range engines {
		for _, file := range []string{mixedFile, nearFile} {
			t.Run(engine+"/"+file[strings.LastIndex(file, "/")+1:], func(t *testing.T) {
				d := open(t, engine, file)
				spend := d.view.Now.Today.Model
				striped, billed := 0, 0
				for _, p := range spend.Parts {
					if p.Striped {
						striped++
					} else {
						billed++
					}
				}
				if billed == 0 || striped == 0 || (file == nearFile) != spend.Near {
					t.Fatalf("the model has %d billed and %d striped part(s), near %v: it does not show what it is for", billed, striped, spend.Near)
				}
				if got := d.text(t, bar+" .barline span:first-child"); got != spend.Label {
					t.Errorf("the label is %q, want %q", got, spend.Label)
				}
				if got := d.text(t, bar+" .barline span:last-child"); got != spend.Figure {
					t.Errorf("the figure is %q, want %q", got, spend.Figure)
				}
				if got, err := d.page.Locator(bar).GetAttribute("title"); err != nil || got != spend.Hover {
					t.Errorf("the hover is %q (%v), want %q", got, err, spend.Hover)
				}
				if got := d.count(t, bar+".near") == 1; got != spend.Near {
					t.Errorf("the bar is near the cap: %v, the model says %v", got, spend.Near)
				}
				drawn, err := d.page.Locator(bar + " .bar i").EvaluateAll(`is => is.map(i => { const s = getComputedStyle(i); return { classes: [...i.classList], width: parseFloat(i.style.width), image: s.backgroundImage, colour: s.backgroundColor, left: i.getBoundingClientRect().left } })`)
				if err != nil {
					t.Fatal(err)
				}
				parts := drawn.([]any)
				if len(parts) != len(spend.Parts) {
					t.Fatalf("%d part(s) drawn, the model has %d", len(parts), len(spend.Parts))
				}
				// The parts are drawn in the model's order, left to right (not only listed so in the page's markup).
				for i := 1; i < len(parts); i++ {
					if prev, next := toFloat(parts[i-1].(map[string]any)["left"]), toFloat(parts[i].(map[string]any)["left"]); next <= prev {
						t.Errorf("part %d starts at %v, not right of part %d at %v", i, next, i-1, prev)
					}
				}
				red := colourOf(t, d.page, "--w-red")
				for i, want := range spend.Parts {
					got := parts[i].(map[string]any)
					classes := fmt.Sprint(got["classes"])
					if !strings.Contains(classes, want.Kind) || strings.Contains(classes, "stripe") != want.Striped {
						t.Errorf("part %d is drawn as %s, the model's is %+v", i, classes, want)
					}
					if width := fmt.Sprint(got["width"]); width != fmt.Sprint(want.Percent) {
						t.Errorf("part %d is %v wide, the model's is %v", i, got["width"], want.Percent)
					}
					if striped := strings.Contains(fmt.Sprint(got["image"]), "repeating-linear-gradient"); striped != want.Striped {
						t.Errorf("part %d has the stripe drawn: %v, the model's striped: %v (%v)", i, striped, want.Striped, got["image"])
					}
					if isRed := rgb(t, fmt.Sprint(got["colour"])) == red; isRed != spend.Near {
						t.Errorf("part %d is red: %v, the bar is near the cap: %v", i, isRed, spend.Near)
					}
				}
				key, err := d.page.Locator(bar + " .key span").AllTextContents()
				if err != nil {
					t.Fatal(err)
				}
				var want []string
				for _, k := range spend.Key {
					want = append(want, k.Label+" "+k.Figure)
				}
				if fmt.Sprint(key) != fmt.Sprint(want) {
					t.Errorf("the key is %q, want the figures as Go gave them: %q", key, want)
				}
			})
		}
	}
}

// toFloat is a script's number as the driver hands it over: an int when whole, else a float.
func toFloat(v any) float64 {
	if n, ok := v.(int); ok {
		return float64(n)
	}
	return v.(float64)
}

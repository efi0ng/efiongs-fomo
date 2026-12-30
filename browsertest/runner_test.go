package browsertest

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
)

const runnerRows = `.group:has(h4 span:text-is("Runner")) .rows > div`

// edges are the top, bottom, left and right of the selector's first element.
func (d drawn) edges(t *testing.T, selector string) (top, bottom, left, right float64) {
	t.Helper()
	box, err := d.page.Locator(selector).First().BoundingBox()
	if err != nil || box == nil {
		t.Fatalf("%s is not drawn: %v", selector, err)
	}
	return box.Y, box.Y + box.Height, box.X, box.X + box.Width
}

// The Merges tab's Runner: each row's one button sits on the name's line left of a cost column that stays put, adds no
// height, and its question opens under its own row. Two choices get a line under their row, the note stays with the
// Droplet's row, and the Now tab has no button.
func TestEachRunnerRowHasItsButtonInLineItsCostInAColumnAndItsQuestionUnderIt(t *testing.T) {
	const models = "../internal/monitor/model/testdata/product_"
	for _, engine := range engines {
		t.Run(engine, func(t *testing.T) {
			heights, costs := map[string]float64{}, map[string]bool{}
			for _, state := range []string{"boxes", "off", "forced", "starting", "stopping"} {
				d := open(t, engine, models+state+"_model.json")
				if n := d.count(t, `.group:has(h4 span:text-is("Merging")) button`); n != 0 {
					t.Errorf("%s: %d button(s) on the Now tab", state, n)
				}
				d.press(t, "#tabs", "Merges")
				runner := d.view.Merges.Runner
				buttons := map[string]bool{}
				for i, r := range runner.Rows {
					row := fmt.Sprintf(`%s >> nth=%d`, runnerRows, i)
					line := row + " >> .row"
					wantButtons := []action{}
					if i == 0 && len(runner.Actions) == 1 {
						wantButtons = runner.Actions
					} else if r.Action != nil {
						wantButtons = []action{*r.Action}
					}
					if n := d.count(t, line+" >> button"); n != len(wantButtons) {
						t.Fatalf("%s: row %q has %d button(s) on its line, want %d", state, r.Name, n, len(wantButtons))
					}
					top, bottom, _, right := d.edges(t, line)
					_, nameBottom, _, _ := d.edges(t, line+" >> .what b")
					_, _, costLeft, costRight := d.edges(t, line+" >> .num")
					subTop, _, _, subRight := d.edges(t, line+" >> .sub")
					costs[fmt.Sprintf("%.0f-%.0f", costLeft, costRight)] = true
					if costRight < right-1 || subRight < right-1 || subTop < nameBottom-1 {
						t.Errorf("%s: row %q: the cost ends at %v and the second line at %v of %v, the second line starts at %v under a name ending %v",
							state, r.Name, costRight, subRight, right, subTop, nameBottom)
					}
					want := r.Figure
					if len(wantButtons) == 1 {
						if got := d.text(t, line+" >> button"); got != wantButtons[0].Label {
							t.Errorf("%s: row %q's button reads %q, want %q", state, r.Name, got, wantButtons[0].Label)
						}
						buttonTop, _, _, buttonRight := d.edges(t, line+" >> button")
						if buttonTop >= subTop || buttonRight > costLeft {
							t.Errorf("%s: row %q's button is not on the name's line left of the cost", state, r.Name)
						}
						buttons[fmt.Sprintf("%.0f", buttonRight)] = true
						if want == "" {
							want = wantButtons[0].Hint
						}
					}
					if got := d.text(t, line+" >> .num"); got != want {
						t.Errorf("%s: row %q's cost column reads %q, want %q", state, r.Name, got, want)
					}
					if i > 0 {
						heights[r.Sub+" "+strconv.FormatBool(len(wantButtons) == 1)] = bottom - top
					}
				}
				if len(buttons) > 1 {
					t.Errorf("%s: the buttons end at %v", state, buttons)
				}
				group := d.text(t, `.group:has(h4 span:text-is("Runner"))`)
				if runner.Note != "" && (strings.Count(group, runner.Note) != 1 || !strings.Contains(d.text(t, runnerRows+" >> nth=0"), runner.Note)) {
					t.Errorf("%s: the note %q is not drawn once with the Droplet's row: %q", state, runner.Note, group)
				}
				if len(runner.Actions) == 2 {
					_, lineBottom, _, _ := d.edges(t, runnerRows+" >> nth=0 >> .row")
					under, _, _, _ := d.edges(t, runnerRows+" >> nth=0 >> .acts")
					next, _, _, _ := d.edges(t, runnerRows+" >> nth=1")
					if d.count(t, runnerRows+" >> nth=0 >> .acts button") != 2 || under < lineBottom || under > next {
						t.Errorf("%s: the two choices are not on a line under the Droplet's row", state)
					}
				}
				if wide := number(t, d.page, `document.getElementById("main").scrollWidth - document.getElementById("main").clientWidth`); wide > 0 {
					t.Errorf("%s: the pane scrolls sideways by %v px", state, wide)
				}
				if state != "forced" {
					continue
				}
				// Each box's question opens under its own row, across it, and only its yes runs its command.
				for i, r := range runner.Rows[1:] {
					row, next := fmt.Sprintf(`%s >> nth=%d`, runnerRows, i+1), fmt.Sprintf(`%s >> nth=%d`, runnerRows, i+2)
					d.press(t, row+" >>", r.Action.Label)
					if d.count(t, ".confirm") != 1 || d.count(t, row+" >> .confirm") != 1 || len(d.ran(t)) != i {
						t.Fatalf("%q: %d question(s), %d under it, ran %q", r.Name, d.count(t, ".confirm"), d.count(t, row+" >> .confirm"), d.ran(t))
					}
					_, lineBottom, lineLeft, lineRight := d.edges(t, row+" >> .row")
					top, bottom, left, right := d.edges(t, row+" >> .confirm")
					if top < lineBottom || left > lineLeft+1 || right < lineRight-1 {
						t.Errorf("%q: the question is not under its row and across it", r.Name)
					}
					if i+2 < len(runner.Rows) {
						if after, _, _, _ := d.edges(t, next); after < bottom {
							t.Errorf("%q: the question covers the next row", r.Name)
						}
					}
					if got := strings.TrimSpace(d.text(t, row+" >> .confirm b")); got != r.Action.Ask.Question {
						t.Errorf("%q: the question reads %q", r.Name, got)
					}
					d.press(t, row+" >> .confirm", r.Action.Ask.Keep)
					d.press(t, row+" >>", r.Action.Label)
					d.press(t, row+" >> .confirm", r.Action.Ask.Confirm)
					if ran := d.ran(t); len(ran) != i+1 || ran[i] != r.Action.ID {
						t.Fatalf("%q: ran %q, want %q", r.Name, ran, r.Action.ID)
					}
					// The press is held until the model drops the button; a new model without it lets the next one be pressed.
					eval(t, d.page, `(() => { const m = structuredClone(window.model); delete m.merges.runner.rows[`+strconv.Itoa(i+1)+`].action; window.model = m; window.update(m) })()`)
				}
			}
			const sub = "off"
			with, without := heights[sub+" true"], heights[sub+" false"]
			if with == 0 || without == 0 || with > without+0.5 {
				t.Errorf("a row %q is %v high with its button and %v without", sub, with, without)
			}
			if len(costs) != 1 {
				t.Errorf("the cost columns stand at %v", costs)
			}
		})
	}
}

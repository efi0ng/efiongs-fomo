package browsertest

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

const (
	refusedFile = "../internal/monitor/model/testdata/refused_drop_model.json"
	rowSelector = ".ptab .prow:not(.head)"
	detail      = ".pdet"
)

func (d drawn) row(t *testing.T, i int) {
	t.Helper()
	if err := d.page.Locator(rowSelector).Nth(i).Click(); err != nil {
		t.Fatal(err)
	}
}

// openedRows are the names of the rows whose detail is open.
func (d drawn) openedRows(t *testing.T) []string {
	t.Helper()
	names, err := d.page.Locator(rowSelector + `[aria-expanded="true"] .what b`).AllTextContents()
	if err != nil {
		t.Fatal(err)
	}
	return names
}

func TestAClickOnAPodsRowOpensItsDetailOneRowAtATime(t *testing.T) {
	for _, engine := range engines {
		t.Run(engine, func(t *testing.T) {
			d := open(t, engine, sampleFile)
			for _, i := range []int{0, 1, 3} {
				d.row(t, i)
				if got := d.openedRows(t); !reflect.DeepEqual(got, d.rows[i:i+1]) || d.count(t, detail) != 1 {
					t.Fatalf("after a click on row %d: open %q with %d detail(s), want only %q", i, got, d.count(t, detail), d.rows[i])
				}
				shown, err := d.page.Locator(detail).InnerText()
				if err != nil {
					t.Fatal(err)
				}
				for _, line := range d.view.Now.Pods.Rows[i].Detail {
					if !strings.Contains(shown, strings.TrimSpace(line)) {
						t.Errorf("row %d's detail %q lacks the model's line %q", i, shown, line)
					}
				}
			}
			d.row(t, 3)
			if got := d.openedRows(t); len(got) != 0 || d.count(t, detail) != 0 {
				t.Errorf("a second click on the open row left %q open", got)
			}
		})
	}
}

func TestDropAsksOnceWhenThePodsWorkIsPushedAndTwiceWhenItIsNotAndOnlyTheLastYesRuns(t *testing.T) {
	for _, engine := range engines {
		for i, row := range sampleView(t).Now.Pods.Rows {
			name := row.Name
			t.Run(fmt.Sprintf("%s/%s", engine, name), func(t *testing.T) {
				d := open(t, engine, sampleFile)
				drop := d.view.Now.Pods.Rows[i].Drop
				d.row(t, i)
				// "Keep it" at the first question runs nothing and closes it.
				d.press(t, detail, drop.Label)
				if got := d.text(t, detail+" .confirm b"); strings.TrimSpace(got) != drop.Ask.Question {
					t.Fatalf("the first question is %q, want %q", got, drop.Ask.Question)
				}
				d.press(t, detail+" .confirm", drop.Ask.Keep)
				if d.count(t, detail+" .confirm") != 0 || len(d.ran(t)) != 0 {
					t.Fatalf("after Keep it: %d question(s) open, ran %q", d.count(t, detail+" .confirm"), d.ran(t))
				}
				d.press(t, detail, drop.Label)
				d.press(t, detail+" .confirm", drop.Ask.Confirm)
				if drop.Then != nil {
					if got := d.ran(t); len(got) != 0 {
						t.Fatalf("the first yes ran %q, though the model asks a second question", got)
					}
					if got := d.text(t, detail+" .confirm b"); strings.TrimSpace(got) != drop.Then.Question {
						t.Fatalf("the second question is %q, want %q", got, drop.Then.Question)
					}
					d.press(t, detail+" .confirm", drop.Then.Keep)
					if d.count(t, detail+" .confirm") != 0 || len(d.ran(t)) != 0 {
						t.Fatalf("after Keep it at the second question: %d open, ran %q", d.count(t, detail+" .confirm"), d.ran(t))
					}
					d.press(t, detail, drop.Label)
					d.press(t, detail+" .confirm", drop.Ask.Confirm)
					d.press(t, detail+" .confirm", drop.Then.Confirm)
				}
				if got := d.ran(t); !reflect.DeepEqual(got, []string{drop.ID}) {
					t.Errorf("ran %q, want only the model's %q", got, drop.ID)
				}
			})
		}
	}
}

func TestTheBannersDropAsksInTheBannerAndTheRowsInTheRow(t *testing.T) {
	for _, engine := range engines {
		t.Run(engine, func(t *testing.T) {
			d := open(t, engine, sampleFile)
			var drop *action
			for _, w := range d.view.Warnings {
				for _, a := range w.Actions {
					if a.Ask != nil {
						drop = &a
					}
				}
			}
			if drop == nil {
				t.Fatal("no banner offers a Drop with a question")
			}
			at := -1
			for i, r := range d.view.Now.Pods.Rows {
				if r.Drop != nil && r.Drop.ID == drop.ID {
					at = i
				}
			}
			if at < 0 {
				t.Fatalf("no row offers the banner's %s, so the two places are not both there", drop.ID)
			}
			d.row(t, at) // the same button is now in the banner and in the row
			d.press(t, ".banner", drop.Label)
			if d.count(t, ".banner .confirm") != 1 || d.count(t, detail+" .confirm") != 0 {
				t.Fatalf("pressed in the banner: %d question(s) there, %d in the row", d.count(t, ".banner .confirm"), d.count(t, detail+" .confirm"))
			}
			d.press(t, ".banner .confirm", drop.Ask.Keep)
			d.press(t, detail, drop.Label)
			if d.count(t, ".banner .confirm") != 0 || d.count(t, detail+" .confirm") != 1 {
				t.Fatalf("pressed in the row: %d question(s) in the banner, %d there", d.count(t, ".banner .confirm"), d.count(t, detail+" .confirm"))
			}
		})
	}
}

func TestARefusedDropOpensItsQuestionByItselfOnceAndARefusalIsRedText(t *testing.T) {
	for _, engine := range engines {
		t.Run(engine, func(t *testing.T) {
			d := open(t, engine, refusedFile)
			var at int
			var drop *action
			for i, r := range d.view.Now.Pods.Rows {
				if r.Drop != nil && r.Drop.AskNow {
					at, drop = i, r.Drop
				}
			}
			if drop == nil {
				t.Fatal("the model has no refused drop, so this shows nothing")
			}
			markup := d.view.Now.Pods.Rows[at].Detail[1]
			if !strings.Contains(markup, "<img") {
				t.Fatalf("the model's detail line %q holds no markup", markup)
			}
			// No click: the question is already there, in the row that was refused.
			if got := d.openedRows(t); !reflect.DeepEqual(got, d.rows[at:at+1]) || d.count(t, detail+" .confirm") != 1 {
				t.Fatalf("open rows %q with %d question(s), want only %q with one", got, d.count(t, detail+" .confirm"), d.rows[at])
			}
			if got := d.text(t, detail+" .confirm b"); strings.TrimSpace(got) != drop.Ask.Question {
				t.Errorf("the question is %q, want %q", got, drop.Ask.Question)
			}
			if shown := d.text(t, detail); !strings.Contains(shown, markup) || d.count(t, "img") != 0 {
				t.Errorf("the detail %q lacks the markup as text, or %d img element(s) were made", shown, d.count(t, "img"))
			}
			// The same model pushed again neither doubles the question nor reopens one that was answered.
			eval(t, d.page, `window.update(window.model)`)
			if d.count(t, detail+" .confirm") != 1 {
				t.Fatalf("after a push of the same model: %d question(s)", d.count(t, detail+" .confirm"))
			}
			d.press(t, detail+" .confirm", drop.Ask.Keep)
			eval(t, d.page, `window.update(window.model)`)
			if d.count(t, detail+" .confirm") != 0 || len(d.ran(t)) != 0 {
				t.Fatalf("after Keep it and a push: %d question(s), ran %q", d.count(t, detail+" .confirm"), d.ran(t))
			}
			// A refusal from runAction is drawn as text, in the page's red.
			eval(t, d.page, `window.refusal = `+fmt.Sprintf("%q", markup))
			d.press(t, detail, drop.Label)
			d.press(t, detail+" .confirm", drop.Ask.Confirm)
			if err := d.page.Locator("#refusal:not([hidden])").WaitFor(); err != nil {
				t.Fatalf("no refusal shown: %v", err)
			}
			if got := d.text(t, "#refusal"); got != markup || d.count(t, "img") != 0 {
				t.Errorf("the refusal is drawn as %q with %d img element(s), want the text %q", got, d.count(t, "img"), markup)
			}
			border := rgb(t, eval(t, d.page, `getComputedStyle(document.getElementById("refusal")).borderTopColor`).(string))
			if want := colourOf(t, d.page, "--w-red"); border != want {
				t.Errorf("the refusal's border is %v, want the page's red %v", border, want)
			}
			if got := d.ran(t); !reflect.DeepEqual(got, []string{drop.ID}) {
				t.Errorf("ran %q, want only %q", got, drop.ID)
			}
		})
	}
}

func sampleView(t *testing.T) view {
	t.Helper()
	v, _ := readModel(t, sampleFile)
	return v
}

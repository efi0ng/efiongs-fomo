package browsertest

import (
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const (
	memoryFile  = "../internal/monitor/model/testdata/box_memory_model.json"
	factoryFile = "../internal/monitor/model/testdata/factory_actions_model.json"
	boxesFile   = "../internal/monitor/model/testdata/product_boxes_model.json"
)

// the things each tab draws that no other does, by the tab's id.
var tabMarks = map[string]string{
	"now":     `.group h4 span:text-is("Pods")`,
	"merges":  `.group h4 span:text-is("Factory on this PC")`,
	"history": `.filter`,
}

// above says the first element ends where or before the second begins.
func (d drawn) above(t *testing.T, upper, lower string) {
	t.Helper()
	gap := number(t, d.page, fmt.Sprintf(`document.querySelector(%q).getBoundingClientRect().top - document.querySelector(%q).getBoundingClientRect().bottom`, lower, upper))
	if gap < -0.5 {
		t.Errorf("%s is not above %s (gap %v)", upper, lower, gap)
	}
}

func (d drawn) balance(t *testing.T, where string) {
	t.Helper()
	parts, err := d.page.Locator("#balance > span:not(.sep)").AllTextContents()
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.Split(d.view.Balance, " · "); !reflect.DeepEqual(parts, want) {
		t.Errorf("%s: the balance is drawn as %q, want the model's parts %q", where, parts, want)
	}
	if drawn := eval(t, d.page, `(() => { const b = document.querySelector("#balance"), r = b.getBoundingClientRect(), s = getComputedStyle(b); return r.width > 0 && r.height > 0 && s.display !== "none" && s.visibility !== "hidden" })()`); drawn != true {
		t.Errorf("%s: the balance line is not drawn (hidden or without size)", where)
	}
	d.above(t, "#balance", ".foot")
	if bottom := number(t, d.page, `document.querySelector(".foot").getBoundingClientRect().bottom`); bottom > height {
		t.Errorf("%s: the status bar ends at %v, below the window", where, bottom)
	}
}

func TestEveryTabIsReachableAndTheBalanceLineIsAboveTheStatusBarOnAllOfThem(t *testing.T) {
	for _, engine := range engines {
		t.Run(engine, func(t *testing.T) {
			d := open(t, engine, sampleFile)
			if len(d.view.Tabs) != 3 || d.view.Balance == "" {
				t.Fatalf("the model has %d tab(s) and the balance %q", len(d.view.Tabs), d.view.Balance)
			}
			for _, tab := range d.view.Tabs {
				d.press(t, "#tabs", tab.Name)
				if got := d.count(t, `#tabs [aria-selected="true"]`); got != 1 || !strings.HasPrefix(d.text(t, `#tabs [aria-selected="true"]`), tab.Name) {
					t.Errorf("after pressing %s: %d selected, the selected one reads %q", tab.Name, got, d.text(t, `#tabs [aria-selected="true"]`))
				}
				if d.count(t, tabMarks[tab.ID]) == 0 {
					t.Errorf("%s draws none of its own (%s)", tab.Name, tabMarks[tab.ID])
				}
				d.balance(t, tab.Name)
			}
			if got := d.count(t, ".filter button"); got != len(d.view.History.Choices) {
				t.Errorf("History draws %d filter button(s), the model has %d", got, len(d.view.History.Choices))
			}
			if err := d.page.Locator("#cog").Click(); err != nil {
				t.Fatal(err)
			}
			if d.count(t, "#auto-jobs") != 1 || d.count(t, "#gpu-priority") != 1 {
				t.Error("Settings behind the cog draws none of its own")
			}
			d.balance(t, "Settings")
			// Every control is inside the 360 px window: none is clipped out of reach.
			if out := eval(t, d.page, `[...document.querySelectorAll(".titlebar button, #tabs button, #cog")].filter(b => b.getBoundingClientRect().right > innerWidth + 0.5 || b.getBoundingClientRect().left < 0).map(b => b.textContent)`).([]any); len(out) > 0 {
				t.Errorf("controls outside the window: %v", out)
			}
		})
	}
}

func TestTheNotFactoryFigureAndItsHoverShowOnlyWhenTheModelGivesThem(t *testing.T) {
	for _, engine := range engines {
		for _, file := range []string{sampleFile, factoryFile} {
			t.Run(engine+"/"+file[strings.LastIndex(file, "/")+1:], func(t *testing.T) {
				d := open(t, engine, file)
				h := d.view.Header
				if file == sampleFile && h.Rest == "" || file == factoryFile && h.Rest != "" {
					t.Fatalf("the model's rest is %q, so this does not show both cases", h.Rest)
				}
				if h.Rest == "" {
					if d.count(t, "#burn-storage:not([hidden])") != 0 {
						t.Errorf("the figure shows %q though the model gives none", d.text(t, "#burn-storage"))
					}
					return
				}
				if got := d.text(t, "#burn-storage:not([hidden])"); got != h.Rest {
					t.Errorf("the figure is %q, want %q", got, h.Rest)
				}
				if got, err := d.page.Locator("#burn-storage").GetAttribute("title"); err != nil || got != h.RestHover {
					t.Errorf("the hover is %q (%v), want %q", got, err, h.RestHover)
				}
			})
		}
	}
}

func TestTheNowTabDrawsEachBoxsMemoryUnderItsOwnLineAfterTheSpendBarsAsGoDrewIt(t *testing.T) {
	for _, engine := range engines {
		for _, file := range []string{memoryFile, boxesFile} {
			t.Run(engine+"/"+filepath.Base(file), func(t *testing.T) {
				d := open(t, engine, file)
				boxes := 0
				for _, r := range d.view.Now.Merging.Rows {
					m := r.Memory
					if m == nil {
						continue
					}
					boxes++
					if len(m.Graph) == 0 {
						t.Fatalf("%s has no graph, so this shows nothing of it", r.Name)
					}
					box := fmt.Sprintf(`.rows > div:has(.mem):has(.row .what b:text-is(%q))`, r.Name)
					if got := d.text(t, box+" .mem .words"); got != m.Words {
						t.Errorf("%s: the memory line is %q, want %q", r.Name, got, m.Words)
					}
					if got, err := d.page.Locator(box + " .mem .words").GetAttribute("title"); err != nil || got != m.Hover {
						t.Errorf("%s: the hover is %q (%v), want the top processes %q", r.Name, got, err, m.Hover)
					}
					if got, err := d.page.Locator(box + " .mem svg").GetAttribute("aria-label"); err != nil || got != m.Graph["label"] {
						t.Errorf("%s: the graph is labelled %q (%v), want %q", r.Name, got, err, m.Graph["label"])
					}
					for _, kind := range []string{"memory", "swap", "load", "over"} {
						got, err := d.page.Locator(box + " .mem svg path." + kind).EvaluateAll(`ps => ps.map(p => p.getAttribute("d"))`)
						if err != nil {
							t.Fatal(err)
						}
						var want []any
						if m.Graph[kind] != "" {
							want = []any{m.Graph[kind]}
						}
						if fmt.Sprint(got) != fmt.Sprint(want) {
							t.Errorf("%s: the %s path is %v, want Go's %v", r.Name, kind, got, want)
						}
					}
				}
				if boxes == 0 || d.count(t, ".mem") != boxes {
					t.Fatalf("the model has %d box(es) with memory, the page draws %d", boxes, d.count(t, ".mem"))
				}
				d.above(t, ".rows > div:has(.mem) > .row", ".mem")
				d.above(t, ".spend:last-of-type", ".mem")
				// A process's name is text: it makes no element, and nothing is wider than the window.
				if d.count(t, "#main img, #main b b") != 0 || len(d.ran(t)) != 0 {
					t.Errorf("a box's text was drawn as markup; ran %q", d.ran(t))
				}
				if over := number(t, d.page, `document.querySelector("main").scrollWidth - document.querySelector("main").clientWidth`); over > 0 {
					t.Errorf("the Now tab is %v px wider than the window", over)
				}
			})
		}
	}
}

func TestFactoryOnThisPCDrawsTheModelsActionsAndAPressRunsOnlyThatAction(t *testing.T) {
	const scope = `.group:has(h4 span:text-is("Factory on this PC"))`
	for _, engine := range engines {
		install, back := sampleOf(t, factoryFile)
		t.Run(engine+"/install", func(t *testing.T) {
			d := open(t, engine, factoryFile)
			d.press(t, "#tabs", "Merges")
			labels, err := d.page.Locator(scope + " .acts button").AllTextContents()
			if err != nil || !reflect.DeepEqual(labels, []string{install.Label, back.Label}) {
				t.Fatalf("the buttons are %q (%v), want the model's %q and %q", labels, err, install.Label, back.Label)
			}
			d.press(t, scope, install.Label)
			if got := d.ran(t); !reflect.DeepEqual(got, []string{install.ID}) {
				t.Errorf("ran %q, want only %q", got, install.ID)
			}
		})
		t.Run(engine+"/back", func(t *testing.T) {
			d := open(t, engine, factoryFile)
			d.press(t, "#tabs", "Merges")
			d.press(t, scope, back.Label)
			if got := d.text(t, scope+" .confirm b"); strings.TrimSpace(got) != back.Ask.Question || len(d.ran(t)) != 0 {
				t.Fatalf("the question is %q and ran %q, want %q and nothing", got, d.ran(t), back.Ask.Question)
			}
			d.press(t, scope+" .confirm", back.Ask.Keep)
			if len(d.ran(t)) != 0 {
				t.Fatalf("%q ran after Stay", d.ran(t))
			}
			d.press(t, scope, back.Label)
			d.press(t, scope+" .confirm", back.Ask.Confirm)
			if got := d.ran(t); !reflect.DeepEqual(got, []string{back.ID}) {
				t.Errorf("ran %q, want only %q", got, back.ID)
			}
		})
	}
}

// sampleOf is the factory model's two actions: Install, then Go back.
func sampleOf(t *testing.T, file string) (install, back action) {
	t.Helper()
	v, _ := readModel(t, file)
	acts := v.Merges.Factory.Actions
	if len(acts) != 2 || acts[0].Ask != nil || acts[1].Ask == nil {
		t.Fatalf("the model's Factory actions are %+v, want Install with no question and Go back with one", acts)
	}
	return acts[0], acts[1]
}

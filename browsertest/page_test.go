// Package browsertest draws the Monitor's page in real browsers. It is a module of its own so the browser library does not
// enter the tools' module (a new dependency there changes every tool's source hash).
package browsertest

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/mxschmitt/playwright-go"
)

const (
	pagePath   = "../internal/monitor/window/page.html"
	sampleFile = "../internal/monitor/model/testdata/sample_model.json"
	hostile    = "../internal/monitor/model/testdata/hostile_model.json"
	width      = 360
	height     = 720
)

// bridge stands in for the window's bindings (internal/monitor/window/serve.go): every name the page calls, each recording its
// calls in window.calls. runAction answers with window.refusal, "" when none is set.
const bridge = `
window.calls = {};
window.refusal = "";
const record = (name, answer) => { window[name] = (...args) => { (window.calls[name] ??= []).push(args); return answer(); }; };
const same = () => Promise.resolve(window.model);
record("state", same);
record("ready", () => undefined);
record("openLink", () => undefined);
record("openLog", () => undefined);
record("runAction", () => Promise.resolve(window.refusal));
record("setInstallUpdates", same);
record("setUsePaidKey", same);
record("setHistoryFilter", same);
record("winPin", () => Promise.resolve(true));
record("winShrink", () => undefined);
record("winRestore", () => Promise.resolve());
record("winResize", () => undefined);
record("winExit", () => undefined);
record("winDrag", () => undefined);
`

var engines = []string{"chromium", "webkit"}

// drawn is a page that has drawn a model, with what the test needs of it.
type drawn struct {
	page playwright.Page
	rows []string // the pod names of the model, in order
	raw  string
	view view
}

// readModel is the model file as the tests read it, and its text.
func readModel(t *testing.T, file string) (model view, raw []byte) {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &model); err != nil {
		t.Fatal(err)
	}
	return model, raw
}

// open draws the model file in the engine at 360 x 720 and waits for the first drawing. A missing driver or browser fails the
// test: nothing here downloads or skips.
func open(t *testing.T, engine, modelFile string) drawn {
	t.Helper()
	model, raw := readModel(t, modelFile)
	pw, err := playwright.Run(&playwright.RunOptions{SkipInstallBrowsers: true})
	if err != nil {
		t.Fatalf("no playwright driver: %v", err)
	}
	t.Cleanup(func() { _ = pw.Stop() })
	var kind playwright.BrowserType
	switch engine {
	case "chromium":
		kind = pw.Chromium
	case "webkit":
		kind = pw.WebKit
	default:
		t.Fatalf("unknown engine %q", engine)
	}
	browser, err := kind.Launch()
	if err != nil {
		t.Fatalf("no %s browser: %v", engine, err)
	}
	t.Cleanup(func() { _ = browser.Close() })
	page, err := browser.NewPage(playwright.BrowserNewPageOptions{Viewport: &playwright.Size{Width: width, Height: height}})
	if err != nil {
		t.Fatal(err)
	}
	script := "window.model = " + string(raw) + ";" + bridge
	if err := page.AddInitScript(playwright.Script{Content: &script}); err != nil {
		t.Fatal(err)
	}
	abs, err := filepath.Abs(pagePath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := page.Goto((&url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}).String()); err != nil {
		t.Fatal(err)
	}
	if err := page.Locator("#rate:not(:empty)").WaitFor(); err != nil {
		t.Fatalf("the page did not draw: %v", err)
	}
	d := drawn{page: page, raw: string(raw), view: model}
	for _, r := range model.Now.Pods.Rows {
		d.rows = append(d.rows, r.Name)
	}
	if len(d.rows) == 0 {
		t.Fatal("the model has no pods")
	}
	return d
}

func eval(t *testing.T, p playwright.Page, js string) any {
	t.Helper()
	v, err := p.Evaluate(js)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// number is a script's number, which the driver hands over as an int or a float.
func number(t *testing.T, p playwright.Page, js string) float64 {
	t.Helper()
	switch n := eval(t, p, js).(type) {
	case int:
		return float64(n)
	case float64:
		return n
	}
	t.Fatalf("%s gave no number", js)
	return 0
}

func TestPodsTableFitsTheWindow(t *testing.T) {
	for _, engine := range engines {
		for _, file := range []string{sampleFile, hostile} {
			t.Run(engine+"/"+filepath.Base(file), func(t *testing.T) {
				d := open(t, engine, file)
				if !strings.Contains(d.raw, `"actions": null`) {
					t.Error("the model holds no list sent as null, so this does not show that one still draws")
				}
				names, err := d.page.Locator(".ptab .prow:not(.head) .what b").AllTextContents()
				if err != nil {
					t.Fatal(err)
				}
				if fmt.Sprint(names) != fmt.Sprint(d.rows) {
					t.Errorf("rows drawn %q, the model's %q", names, d.rows)
				}
				// The window scrolls sideways when the page is wider than it; a figure runs out of its column when its text is wider than its box.
				if wide := number(t, d.page, `document.documentElement.scrollWidth - document.documentElement.clientWidth`); wide > 0 {
					t.Errorf("the window scrolls sideways by %v px", wide)
				}
				if wide := number(t, d.page, `document.getElementById("main").scrollWidth - document.getElementById("main").clientWidth`); wide > 0 {
					t.Errorf("the scrolling pane scrolls sideways by %v px", wide)
				}
				if out := eval(t, d.page, `[...document.querySelectorAll(".ptab .c")].filter(c => c.scrollWidth > c.clientWidth || c.getBoundingClientRect().right > c.closest(".prow").getBoundingClientRect().right + 0.5).map(c => c.textContent)`).([]any); len(out) > 0 {
					t.Errorf("figures run out of their column: %v", out)
				}
			})
		}
	}
}

func TestPodMarkupIsDrawnAsText(t *testing.T) {
	for _, engine := range engines {
		t.Run(engine, func(t *testing.T) {
			d := open(t, engine, hostile)
			at := -1
			for i, name := range d.rows {
				if strings.Contains(name, "<img") && strings.Contains(name, "onerror") {
					at = i
				}
			}
			if at < 0 {
				t.Fatal("the model holds no pod named with markup, so this shows nothing")
			}
			markup := d.rows[at]
			names, err := d.page.Locator(".ptab .prow:not(.head) .what b").AllTextContents()
			if err != nil {
				t.Fatal(err)
			}
			if len(names) != len(d.rows) || names[at] != markup {
				t.Fatalf("the names are drawn as %q, want the markup %q as text", names, markup)
			}
			if err := d.page.Locator(".ptab .prow:not(.head)").Nth(at).Click(); err != nil {
				t.Fatal(err)
			}
			detail, err := d.page.Locator(".pdet").InnerText()
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(detail, "Unpushed: "+markup) {
				t.Errorf("the pod's report line is drawn as %q, want it to hold the markup %q", detail, markup)
			}
			// An element is looked for, never an onerror waited on: a handler that did not fire proves nothing.
			if n := number(t, d.page, `document.querySelectorAll("img").length`); n != 0 {
				t.Errorf("%v img element(s) were made from the pod's text", n)
			}
			if calls := number(t, d.page, `(window.calls.runAction ?? []).length`); calls != 0 {
				t.Errorf("runAction was called %v time(s)", calls)
			}
		})
	}
}

// ran is the ids runAction was called with, in order.
func (d drawn) ran(t *testing.T) []string {
	t.Helper()
	var ids []string
	for _, id := range eval(t, d.page, `(window.calls.runAction ?? []).map(a => a[0])`).([]any) {
		ids = append(ids, fmt.Sprint(id))
	}
	return ids
}

// count is how many elements the selector finds.
func (d drawn) count(t *testing.T, selector string) int {
	t.Helper()
	n, err := d.page.Locator(selector).Count()
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// press clicks the one button of the selector's scope with exactly this text.
func (d drawn) press(t *testing.T, scope, text string) {
	t.Helper()
	if err := d.page.Locator(scope + " button:text-is(" + strconv.Quote(text) + ")").Click(); err != nil {
		t.Fatalf("pressing %q in %q: %v", text, scope, err)
	}
}

// text is the text content of the selector's one element.
func (d drawn) text(t *testing.T, selector string) string {
	t.Helper()
	s, err := d.page.Locator(selector).TextContent()
	if err != nil {
		t.Fatalf("%s: %v", selector, err)
	}
	return s
}

// colourOf is the page's own colour for a custom property, as the browser computes it, so a test never holds a colour of its own.
func colourOf(t *testing.T, p playwright.Page, property string) [3]int {
	t.Helper()
	return rgb(t, eval(t, p, `(() => { const e = document.createElement("i"); e.style.color = "var(`+property+`)"; document.body.append(e); const c = getComputedStyle(e).color; e.remove(); return c })()`).(string))
}

// rgb is the three channels of a computed "rgb(...)" or "rgba(...)" colour; an alpha is left out.
func rgb(t *testing.T, css string) [3]int {
	t.Helper()
	var c [3]int
	if _, err := fmt.Sscanf(strings.NewReplacer("rgba(", "", "rgb(", "", ",", " ", ")", "").Replace(css), "%d %d %d", &c[0], &c[1], &c[2]); err != nil {
		t.Fatalf("%q is no colour: %v", css, err)
	}
	return c
}

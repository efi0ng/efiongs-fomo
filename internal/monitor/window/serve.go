//go:build windows || (darwin && cgo)

package window

import (
	"encoding/json"
	"sync"
	"time"
)

// revealAfter is how long the window waits for the page's first drawing before showing itself anyway, so a page that never reports
// leaves a window to read, not a hidden one.
const revealAfter = 3 * time.Second

// view is the web view of either window binding (go-webview2, webview_go).
type view interface {
	Bind(name string, f any) error
	Dispatch(f func())
	Eval(js string)
	SetHtml(html string)
	Run()
}

// windowFrame is what the page's window buttons reach: the same list on every system, each system's code behind it.
type windowFrame interface {
	pin() bool
	shrink()
	restore()
	resize(wanted int, final bool)
	drag()
	reveal()
}

// serve binds the page to the options and the window, starts what Start starts and runs the window until it is closed; exit closes
// it. A failed binding returns its error before the window ran, so the caller can destroy the window.
func serve(o Options, w view, f windowFrame, exit func()) error {
	var shown sync.Once
	reveal := func() { shown.Do(f.reveal) }
	bindings := map[string]any{
		"state":             o.Model,
		"setInstallUpdates": o.SetInstallUpdates,
		"setUsePaidKey":     o.SetUsePaidKey,
		"setHistoryFilter":  o.SetHistoryFilter,
		"openLink":          o.OpenLink,
		"openLog":           o.OpenLog,
		"runAction":         o.Press,
		"ready": func(build string) {
			reveal()
			if o.OnReady != nil {
				o.OnReady(build)
			}
		},
		"winPin":     f.pin,
		"winShrink":  f.shrink,
		"winRestore": f.restore,
		"winResize":  f.resize,
		"winExit":    exit,
		// a move loop must not start inside the page's message callback, and what the page was sent while it ran waits in
		// the queue until the next dispatch, which is posted after it
		"winDrag": func() {
			w.Dispatch(func() { f.drag(); w.Dispatch(func() {}) })
		},
	}
	for name, fn := range bindings {
		if fn == nil {
			continue
		}
		if err := w.Bind(name, fn); err != nil {
			return err
		}
	}
	timer := time.AfterFunc(revealAfter, func() { w.Dispatch(reveal) })
	defer timer.Stop()

	push := func() {
		model := o.Model()
		data, err := json.Marshal(model)
		if err != nil {
			return
		}
		w.Dispatch(func() { w.Eval("window.update && window.update(" + string(data) + ")") })
		if o.OnModel != nil {
			o.OnModel(model)
		}
	}
	if o.Start != nil {
		if stop := o.Start(push); stop != nil {
			defer stop()
		}
	}
	if o.Page == "" {
		o.Page = Page
	}
	w.SetHtml(o.Page)
	w.Run()
	return nil
}

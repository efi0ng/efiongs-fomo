//go:build darwin && cgo

package window

import (
	"errors"
	"runtime"

	webview "github.com/webview/webview_go"
)

// Run shows the window until it is closed, then returns. The binding (webview_go: WKWebView through cgo) makes the NSWindow
// and must run on the main thread, which it locks in its own init.
func Run(o Options) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	w := webview.New(false)
	if w == nil || w.Window() == nil {
		return errors.New("the WebKit window could not be created")
	}
	w.SetTitle(o.Title)
	f := newMacFrame(w.Window(), o.Dir)
	f.open()
	// Terminate ends the run loop and the window goes with the process; Destroy would delete the view inside the page's own
	// message callback. Nothing but a drag moves the window by itself, and that saves, but the exit saves too.
	exit := func() { f.remember(); w.Terminate() }
	if err := serve(o, w, f, exit); err != nil {
		w.Destroy()
		return err
	}
	return nil
}

// Available is whether this build has a window.
const Available = true

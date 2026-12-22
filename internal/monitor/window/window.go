// Package window is the Monitor's window: the page, drawn in a web view (WebView2 on Windows, WKWebView on a Mac built with cgo), with
// the placing, the pill, the grip and the single copy each system needs. The page decides nothing: Go gives it the model, which it
// draws, and it asks for a press or a switch by name. Linux has no window.
package window

import (
	_ "embed"
	"errors"
)

// Page is the page as it is built into the Monitor. It is a string held in memory and shown with SetHtml, so no address or profile
// cache can serve an old page after an update.
//
//go:embed page.html
var Page string

// ErrNoWindow is the answer of a system that has no window.
var ErrNoWindow = errors.New("this system has no window for the Monitor")

// Options is one run of the window. What the page asks for is a function here, so the window knows nothing of the readings.
type Options struct {
	Dir   string // the state folder: window.json and the web view's profile
	Title string
	Page  string // the page; Page when empty
	// OnReady is called when the page has drawn its first model (the real-window test waits on it).
	OnReady func(build string)
	// OnModel is called with each model pushed to the page (the real-window test watches it).
	OnModel func(model any)

	Model             func() any             // the page's model now
	SetHistoryFilter  func(id string) any    // History's choice; returns the model
	SetInstallUpdates func(on bool) any      // the switch of the automatic updates; returns the model
	SetUsePaidKey     func(on bool) any      // the paid-key switch; returns the model
	OpenLink          func(url string)       // an address the page asks to open: the caller lets only what its model gave through
	OpenLog           func(name string)      // a command log the page asks to open
	Press             func(id string) string // a button: "" when it started, else why not, in words for the window
	// Start is called once the page is bound and before the window runs, with the function that pushes the model to the page again. What it
	// returns is called when the window is closed.
	Start func(push func()) (stop func())
}

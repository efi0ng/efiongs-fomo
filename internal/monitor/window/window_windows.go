//go:build windows

package window

import (
	"errors"
	"path/filepath"
	"runtime"

	"github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
)

// iconID is the icon group in the exe's resources (rsrc_windows_amd64.syso).
const iconID = 1

var (
	getSystemMetrics = user32.NewProc("GetSystemMetrics")
	loadImage        = user32.NewProc("LoadImageW")
)

// Run shows the window until it is closed, then returns; it must stay on one OS thread, which it locks.
func Run(o Options) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	makeDPIAware()

	stop := hideNextWindow()
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		DataPath:      filepath.Join(o.Dir, "webview"),
		WindowOptions: webview2.WindowOptions{Title: o.Title, Width: Width, Height: MinHeight, IconId: iconID},
	})
	stop()
	if w == nil {
		return errors.New("the WebView2 window could not be created (is the WebView2 runtime installed?)")
	}
	setSmallIcon(uintptr(w.Window()))
	f := newFrame(uintptr(w.Window()), o.Dir)
	f.open()
	if err := serve(o, w, f, w.Destroy); err != nil {
		destroyWindow(f.hwnd)
		return err
	}
	return nil
}

// destroyWindow closes a window that never got to run.
func destroyWindow(hwnd uintptr) {
	destroy := user32.NewProc("DestroyWindow")
	_, _, _ = destroy.Call(hwnd)
}

// setSmallIcon gives the window the small drawing of the icon (the library sets one large handle for both sizes), which Windows uses
// wherever it asks the window for a small icon. The window has no title bar. LR_SHARED, as the library does: Windows owns and caches
// the handle, so there is nothing to free. A failed load keeps the large one.
func setSmallIcon(hwnd uintptr) {
	const (
		smCxSmIcon, smCySmIcon = 49, 50
		imageIcon, lrShared    = 1, 0x8000
		wmSetIcon, iconSmall   = 0x80, 0
	)
	var module windows.Handle
	_ = windows.GetModuleHandleEx(0, nil, &module)
	width, _, _ := getSystemMetrics.Call(smCxSmIcon)
	height, _, _ := getSystemMetrics.Call(smCySmIcon)
	icon, _, _ := loadImage.Call(uintptr(module), iconID, imageIcon, width, height, lrShared)
	if icon != 0 {
		_, _, _ = sendMessage.Call(hwnd, wmSetIcon, iconSmall, icon)
	}
}

// Available is whether this build has a window.
const Available = true

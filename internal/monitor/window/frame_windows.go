//go:build windows

package window

import (
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The window the web view does not give by itself, done by hand: sharp drawing on a scaled
// display, no title bar, rounded corners, a drag by the page's own header, keep-on-top, the pill and the bottom grip's height,
// every close route saves the place, and a change of display scaling is followed.
var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	dwmapi   = windows.NewLazySystemDLL("dwmapi.dll")
	shcore   = windows.NewLazySystemDLL("shcore.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	setProcessDpiAwarenessContext = user32.NewProc("SetProcessDpiAwarenessContext")
	getDpiForWindow               = user32.NewProc("GetDpiForWindow")
	getDpiForMonitor              = shcore.NewProc("GetDpiForMonitor")
	setWindowLongPtr              = user32.NewProc("SetWindowLongPtrW")
	getWindowLong                 = user32.NewProc("GetWindowLongW")
	setLayeredWindowAttributes    = user32.NewProc("SetLayeredWindowAttributes")
	callWindowProc                = user32.NewProc("CallWindowProcW")
	setWindowPos                  = user32.NewProc("SetWindowPos")
	getWindowRect                 = user32.NewProc("GetWindowRect")
	monitorFromRect               = user32.NewProc("MonitorFromRect")
	getMonitorInfo                = user32.NewProc("GetMonitorInfoW")
	releaseCapture                = user32.NewProc("ReleaseCapture")
	sendMessage                   = user32.NewProc("SendMessageW")
	getAsyncKeyState              = user32.NewProc("GetAsyncKeyState")
	setWindowsHookEx              = user32.NewProc("SetWindowsHookExW")
	unhookWindowsHookEx           = user32.NewProc("UnhookWindowsHookEx")
	callNextHookEx                = user32.NewProc("CallNextHookEx")
	getCurrentThreadID            = kernel32.NewProc("GetCurrentThreadId")
	dwmSetWindowAttribute         = dwmapi.NewProc("DwmSetWindowAttribute")
)

const (
	wsPopup, wsVisible, wsMinimizeBox, wsSysmenu = 0x80000000, 0x10000000, 0x20000, 0x80000
	swpNoSize, swpNoMove, swpNoZOrder            = 0x1, 0x2, 0x4
	swpNoActivate, swpFrameChanged               = 0x10, 0x20
	wmNCLButtonDown, htCaption                   = 0xA1, 2
	wmClose, wmNCDestroy                         = 0x10, 0x82
	wmEndSession, wmDPIChanged                   = 0x16, 0x2E0
	vkLButton                                    = 1
	dwmCornerPreference, dwmRound                = 33, 2
	monitorNearest                               = 2
	whCBT, hcbtCreateWnd                         = 5, 3
	wsExLayered, lwaAlpha                        = 0x80000, 0x2
)

type rect struct{ Left, Top, Right, Bottom int32 }

type monitorInfo struct {
	Size          uint32
	Monitor, Work rect
	Flags         uint32
}

// at reads a Windows structure a message's parameter points to; the double conversion keeps vet from reading it as a
// misused uintptr.
func at[T any](address uintptr) *T { return *(**T)(unsafe.Pointer(&address)) }

// makeDPIAware declares the process per-monitor DPI aware (v2). It has to come before the first window: otherwise Windows
// draws the window at 96 DPI and stretches the bitmap, which blurs it. Neither go-webview2 nor the manifest-less exe does it.
func makeDPIAware() {
	if setProcessDpiAwarenessContext.Find() == nil {
		_, _, _ = setProcessDpiAwarenessContext.Call(^uintptr(3)) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 is -4
	}
}

type createStruct struct {
	CreateParams, Instance, Menu, Parent uintptr
	Cy, Cx, Y, X, Style                  int32
	Name, Class                          uintptr
	ExStyle                              uint32
}

type cbtCreateWnd struct {
	Cs          *createStruct
	InsertAfter uintptr
}

var cbtProc = windows.NewCallback(func(code, wParam, lParam uintptr) uintptr {
	if code == hcbtCreateWnd {
		if cs := at[cbtCreateWnd](lParam).Cs; cs.Parent == 0 {
			// The window is made a popup (no title bar, ever) and layered: a layered window draws nothing until its alpha is
			// set, which frame.reveal does after the page's first drawing. go-webview2 shows the window at once, and a caption
			// or a white box would flash until then. (Off screen hides it too, but WebView2 then paints no frames.)
			popup := uint32(wsPopup | wsMinimizeBox | wsSysmenu)
			cs.Style = int32(popup)
			cs.ExStyle |= wsExLayered
		}
	}
	r, _, _ := callNextHookEx.Call(0, code, wParam, lParam)
	return r
})

// hideNextWindow makes the next window this thread creates a popup off screen, and returns the call that stops it. A hook that
// cannot be set costs only the brief caption flash.
func hideNextWindow() (stop func()) {
	tid, _, _ := getCurrentThreadID.Call()
	hook, _, _ := setWindowsHookEx.Call(whCBT, cbtProc, 0, tid)
	return func() {
		if hook != 0 {
			_, _, _ = unhookWindowsHookEx.Call(hook)
		}
	}
}

var (
	framesMu sync.Mutex
	frames   = map[uintptr]*frame{}
)

// frameProc is the window procedure ahead of go-webview2's: it sees the close routes and the display-scaling change, and
// hands everything to the original.
var frameProc = windows.NewCallback(func(hwnd, msg, wParam, lParam uintptr) uintptr {
	framesMu.Lock()
	f := frames[hwnd]
	framesMu.Unlock()
	if f == nil {
		return 0
	}
	switch msg {
	case wmClose: // the exit button, Alt+F4, the taskbar's Close and the system menu all end here
		f.remember()
	case wmEndSession:
		if wParam != 0 {
			f.remember()
		}
	case wmDPIChanged:
		f.dpiChanged(int(wParam&0xFFFF), at[rect](lParam))
		return 0
	}
	r, _, _ := callWindowProc.Call(f.prev, hwnd, msg, wParam, lParam)
	if msg == wmNCDestroy {
		framesMu.Lock()
		delete(frames, hwnd)
		framesMu.Unlock()
	}
	return r
})

// frame is the window as Windows sees it: physical pixels throughout, with the pill and the placement rules in layout.
type frame struct {
	layout
	hwnd uintptr
	prev uintptr // go-webview2's window procedure
}

func newFrame(hwnd uintptr, dir string) *frame {
	f := &frame{hwnd: hwnd}
	f.layout = layout{s: f, dir: dir, pinned: true, logicalHeight: MinHeight}
	f.dpi = f.windowDPI()
	framesMu.Lock()
	frames[hwnd] = f
	framesMu.Unlock()
	prev, _, _ := setWindowLongPtr.Call(hwnd, ^uintptr(3), frameProc) // GWLP_WNDPROC is -4
	f.prev = prev
	return f
}

func (f *frame) windowDPI() int {
	if d, _, _ := getDpiForWindow.Call(f.hwnd); d != 0 {
		return int(d)
	}
	return 96
}

func (f *frame) rect() rect {
	var r rect
	_, _, _ = getWindowRect.Call(f.hwnd, uintptr(unsafe.Pointer(&r)))
	return r
}

func (f *frame) move(x, y, w, h int, flags uintptr) {
	_, _, _ = setWindowPos.Call(f.hwnd, 0, uintptr(x), uintptr(y), uintptr(w), uintptr(h), flags|swpNoZOrder|swpNoActivate)
}

// monitorAt is the screen nearest to r: its work area (physical pixels) and its scaling.
func monitorAt(r rect) (Area, int) {
	handle, _, _ := monitorFromRect.Call(uintptr(unsafe.Pointer(&r)), monitorNearest)
	info := monitorInfo{Size: uint32(unsafe.Sizeof(monitorInfo{}))}
	_, _, _ = getMonitorInfo.Call(handle, uintptr(unsafe.Pointer(&info)))
	dpi := uint32(96)
	var dpiY uint32
	if getDpiForMonitor.Find() == nil {
		if hr, _, _ := getDpiForMonitor.Call(handle, 0, uintptr(unsafe.Pointer(&dpi)), uintptr(unsafe.Pointer(&dpiY))); hr != 0 || dpi == 0 {
			dpi = 96
		}
	}
	w := info.Work
	return Area{int(w.Left), int(w.Top), int(w.Right), int(w.Bottom)}, int(dpi)
}

func (f *frame) bounds() placement {
	r := f.rect()
	return placement{int(r.Left), int(r.Top), int(r.Right - r.Left), int(r.Bottom - r.Top)}
}

func (f *frame) place(p placement) { f.move(p.X, p.Y, p.W, p.H, 0) }

func (f *frame) workArea() Area {
	a, _ := monitorAt(f.rect())
	return a
}

func (f *frame) onTop(on bool) {
	after := ^uintptr(1) // HWND_NOTOPMOST (-2)
	if on {
		after = ^uintptr(0) // HWND_TOPMOST (-1)
	}
	_, _, _ = setWindowPos.Call(f.hwnd, after, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)
}

// open takes the title bar and frame off, rounds the corners and puts the window at its saved spot (or the middle of the
// screen) at 360 logical pixels wide, on top when pinned; it still draws nothing. A window with no caption and no owner still
// has its taskbar button.
func (f *frame) open() {
	style := uintptr(wsPopup | wsVisible | wsMinimizeBox | wsSysmenu)
	_, _, _ = setWindowLongPtr.Call(f.hwnd, ^uintptr(15), style) // GWL_STYLE is -16
	round := int32(dwmRound)
	_, _, _ = dwmSetWindowAttribute.Call(f.hwnd, dwmCornerPreference, uintptr(unsafe.Pointer(&round)), 4)
	s, known := loadState(f.dir)
	f.logicalHeight = max(s.Height, MinHeight)
	probe := rect{int32(s.X), int32(s.Y), int32(s.X) + 1, int32(s.Y) + 1}
	if !known {
		probe = f.rect()
	}
	a, dpi := monitorAt(probe)
	f.dpi = dpi
	p := openAt(s, known, dpi, a)
	f.move(p.X, p.Y, p.W, p.H, swpFrameChanged)
	f.onTop(f.pinned)
}

// reveal shows the window: full alpha, and no longer layered (WebView2 and the rounded corners do better without it).
func (f *frame) reveal() {
	_, _, _ = setLayeredWindowAttributes.Call(f.hwnd, 0, 255, lwaAlpha)
	exStyle, _, _ := getWindowLong.Call(f.hwnd, ^uintptr(19)) // GWL_EXSTYLE is -20
	_, _, _ = setWindowLongPtr.Call(f.hwnd, ^uintptr(19), exStyle&^wsExLayered)
	f.move(0, 0, 0, 0, swpNoMove|swpNoSize|swpFrameChanged)
}

// dpiChanged follows the display's new scaling: the same logical size at the new one, at the corner Windows suggested.
func (f *frame) dpiChanged(dpi int, suggested *rect) {
	f.dpi = dpi
	a, _ := monitorAt(*suggested)
	if f.full != nil {
		f.full = &placement{X: int(suggested.Left), Y: int(suggested.Top)}
		f.place(placement{int(suggested.Left), int(suggested.Top), f.px(PillW), f.px(PillH)})
		return
	}
	p := afterDPIChange(f.logicalHeight, dpi, int(suggested.Left), int(suggested.Top), a)
	f.place(p)
}

// drag hands the window to Windows' own move loop, as if its title bar were held. It does nothing when the button is
// already up: the loop would wait for a release that has happened and then carry the window along with the pointer.
func (f *frame) drag() {
	if state, _, _ := getAsyncKeyState.Call(vkLButton); state&0x8000 == 0 {
		return
	}
	_, _, _ = releaseCapture.Call()
	_, _, _ = sendMessage.Call(f.hwnd, wmNCLButtonDown, htCaption, 0)
	if f.full == nil {
		f.remember()
	}
}

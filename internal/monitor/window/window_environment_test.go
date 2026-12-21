//go:build windows && environment

package window

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/model"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/words"
)

// The one real-window test (the window is checked in the environment lane, run on a Windows computer, never at
// submit or on a pod): the real WebView2 window, opened four times over one profile.

const waitFor = 30 * time.Second

var (
	postMessage = user32.NewProc("PostMessageW")
	getStyle    = user32.NewProc("GetWindowLongW")
)

type openWindow struct {
	done  chan error
	ready chan string
	hwnd  uintptr
}

func open(t *testing.T, dir, title, build string) *openWindow {
	t.Helper()
	return openWith(t, Options{Dir: dir, Title: title}, build)
}

// openWith opens the window with these options (the page and the ready hook are the test's) and waits for its first drawing.
func openWith(t *testing.T, o Options, build string) *openWindow {
	t.Helper()
	title := o.Title
	if o.Model == nil {
		o.Model = func() any { return model.New(words.Setup{}, "v0.0.0").Model() }
	}
	w := &openWindow{done: make(chan error, 1), ready: make(chan string, 1)}
	o.Page = strings.Replace(Page, `data-build="shell"`, `data-build="`+build+`"`, 1)
	o.OnReady = func(b string) { w.ready <- b }
	go func() { w.done <- Run(o) }()
	select {
	case got := <-w.ready:
		if got != build {
			t.Fatalf("the window drew build %q, want %q", got, build)
		}
	case err := <-w.done:
		t.Fatalf("the window ended before it drew: %v", err)
	case <-time.After(waitFor):
		t.Fatal("the window did not draw its page")
	}
	if w.hwnd = findWindow(title); w.hwnd == 0 {
		t.Fatal("no window with the monitor's title")
	}
	return w
}

func (w *openWindow) rect() rect {
	var r rect
	_, _, _ = getWindowRect.Call(w.hwnd, uintptr(unsafe.Pointer(&r)))
	return r
}

func (w *openWindow) moveTo(x, y int) {
	r := w.rect()
	_, _, _ = setWindowPos.Call(w.hwnd, 0, uintptr(x), uintptr(y), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), swpNoZOrder|swpNoActivate)
}

func (w *openWindow) closedBy(t *testing.T, route func()) {
	t.Helper()
	route()
	select {
	case err := <-w.done:
		if err != nil {
			t.Fatalf("the window ended with %v", err)
		}
	case <-time.After(waitFor):
		t.Fatal("the window did not close")
	}
}

// sameRect polls until the window has the size and place, since Windows applies a move the page's thread asked for later.
func (w *openWindow) sameRect(want placement) rect {
	deadline := time.Now().Add(5 * time.Second)
	for {
		r := w.rect()
		if int(r.Left) == want.X && int(r.Top) == want.Y && int(r.Right-r.Left) == want.W && int(r.Bottom-r.Top) == want.H || time.Now().After(deadline) {
			return r
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestTheRealWindowOpensAtItsSavedPlaceAndSavesItOnEveryCloseRoute(t *testing.T) {
	makeDPIAware() // so the test reads the same physical pixels the window works in
	dir, err := os.MkdirTemp(filepath.Join(os.TempDir(), "efiongs-fomo"), "gomon-")
	if err != nil {
		if os.MkdirAll(filepath.Join(os.TempDir(), "efiongs-fomo"), 0o700) != nil {
			t.Fatal(err)
		}
		dir, _ = os.MkdirTemp(filepath.Join(os.TempDir(), "efiongs-fomo"), "gomon-")
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	title := fmt.Sprintf("Factory Monitor T%d", os.Getpid())
	if err := saveState(dir, saved{X: 120, Y: 90, Height: 800}); err != nil {
		t.Fatal(err)
	}

	// 1. Opens at the saved place, frameless, on top; the exit route (the page's button posts WM_CLOSE) saves a new place.
	w := open(t, dir, title, "A")
	a, dpi := monitorAt(w.rect())
	want := openAt(saved{X: 120, Y: 90, Height: 800}, true, dpi, a)
	got := w.sameRect(want)
	if int(got.Left) != want.X || int(got.Top) != want.Y || int(got.Right-got.Left) != want.W || int(got.Bottom-got.Top) != want.H {
		t.Errorf("opened at %+v, want %+v", got, want)
	}
	style, _, _ := getStyle.Call(w.hwnd, ^uintptr(15))
	exStyle, _, _ := getStyle.Call(w.hwnd, ^uintptr(19)) // GWL_EXSTYLE is -20
	if uint32(style)&0xC00000 != 0 || exStyle&0x8 == 0 {
		t.Errorf("style %#x, exstyle %#x: want no caption and topmost", style, exStyle)
	}
	if !w.drawsItsPage() {
		t.Error("the window shows no page: its middle is not the page's dark background")
	}
	w.moveTo(200, 150)
	w.closedBy(t, func() { _, _, _ = postMessage.Call(w.hwnd, wmClose, 0, 0) })
	if s, _ := loadState(dir); s.X != 200 || s.Y != 150 || s.Height != 800 {
		t.Errorf("after WM_CLOSE window.json holds %+v, want 200,150,800", s)
	}

	// 2. Reopened over a changed page (same profile): the new page shows. A synthetic change of display scaling keeps the
	// logical height; then Alt+F4 saves the place it was moved to.
	w = open(t, dir, title, "B")
	w.sameRect(openAt(saved{X: 200, Y: 150, Height: 800}, true, dpi, a))
	newDPI := dpi * 2
	suggested := w.rect()
	_, _, _ = sendMessage.Call(w.hwnd, wmDPIChanged, uintptr(newDPI)<<16|uintptr(newDPI), uintptr(unsafe.Pointer(&suggested)))
	wantAfter := afterDPIChange(800, newDPI, int(suggested.Left), int(suggested.Top), a)
	got = w.sameRect(wantAfter)
	if int(got.Right-got.Left) != wantAfter.W || int(got.Bottom-got.Top) != wantAfter.H {
		t.Errorf("after WM_DPICHANGED to %d DPI the window is %dx%d, want %dx%d", newDPI, got.Right-got.Left, got.Bottom-got.Top, wantAfter.W, wantAfter.H)
	}
	if wantAfter.H < a.Bottom-a.Top && unscale(int(got.Bottom-got.Top), newDPI) != 800 {
		t.Errorf("the logical height after the change is %d, want 800", unscale(int(got.Bottom-got.Top), newDPI))
	}
	w.moveTo(60, 40)
	const altF4Context = 1<<29 | 1 // WM_SYSKEYDOWN with the Alt key down: what Alt+F4 sends the focused window
	w.closedBy(t, func() { _, _, _ = postMessage.Call(w.hwnd, 0x104, 0x73, altF4Context) })
	if s, _ := loadState(dir); s.X != 60 || s.Y != 40 || s.Height != 800 {
		t.Errorf("after Alt+F4 window.json holds %+v, want 60,40,800", s)
	}

	// 3. Opens once more where Alt+F4 left it, and closes by the system menu's Close (what the taskbar's Close sends).
	w = open(t, dir, title, "C")
	w.sameRect(openAt(saved{X: 60, Y: 40, Height: 800}, true, dpi, a))
	w.closedBy(t, func() { _, _, _ = postMessage.Call(w.hwnd, 0x112, 0xF060, 0) }) // WM_SYSCOMMAND, SC_CLOSE

	// 4. What Start starts is stopped when the window closes, and a push reaches the page without waiting on anything.
	pushed := make(chan any, 4)
	stopped := make(chan struct{})
	w = openWith(t, Options{Dir: dir, Title: title, OnModel: func(m any) { pushed <- m },
		Start: func(push func()) func() { go push(); return func() { close(stopped) } }}, "D")
	select {
	case <-pushed:
	case <-time.After(waitFor):
		t.Fatal("no model was pushed")
	}
	w.closedBy(t, func() { _, _, _ = postMessage.Call(w.hwnd, wmClose, 0, 0) })
	select {
	case <-stopped:
	case <-time.After(waitFor):
		t.Fatal("closing the window did not stop what Start started")
	}
}

var (
	gdi32               = windows.NewLazySystemDLL("gdi32.dll")
	getWindowDC         = user32.NewProc("GetWindowDC")
	releaseDC           = user32.NewProc("ReleaseDC")
	printWindow         = user32.NewProc("PrintWindow")
	createCompatibleDC  = gdi32.NewProc("CreateCompatibleDC")
	createCompatibleBmp = gdi32.NewProc("CreateCompatibleBitmap")
	selectObject        = gdi32.NewProc("SelectObject")
	deleteObject        = gdi32.NewProc("DeleteObject")
	deleteDC            = gdi32.NewProc("DeleteDC")
	getPixel            = gdi32.NewProc("GetPixel")
)

// pixel is the colour the window itself paints at (x, y), WebView2's content included (PW_RENDERFULLCONTENT).
func (w *openWindow) pixel(x, y int) (r, g, b uint8) {
	size := w.rect()
	dc, _, _ := getWindowDC.Call(w.hwnd)
	defer releaseDC.Call(w.hwnd, dc)
	mem, _, _ := createCompatibleDC.Call(dc)
	defer deleteDC.Call(mem)
	bmp, _, _ := createCompatibleBmp.Call(dc, uintptr(size.Right-size.Left), uintptr(size.Bottom-size.Top))
	defer deleteObject.Call(bmp)
	selectObject.Call(mem, bmp)
	printWindow.Call(w.hwnd, mem, 2)
	c, _, _ := getPixel.Call(mem, uintptr(x), uintptr(y))
	return uint8(c), uint8(c >> 8), uint8(c >> 16)
}

// drawsItsPage polls until the window paints the page's dark background where nothing else is, so a window that shows a white
// or empty box fails.
func (w *openWindow) drawsItsPage() bool {
	deadline := time.Now().Add(10 * time.Second)
	for {
		size := w.rect()
		if r, g, b := w.pixel(int(size.Right-size.Left)/2, int(size.Bottom-size.Top)/2); r < 64 && g < 64 && b < 64 {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(50 * time.Millisecond)
	}
}

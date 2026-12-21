//go:build windows || (darwin && cgo)

package window

// surface is what a window system gives the shared placement rules: the window as a corner and a size in physical pixels (top-left
// origin), and the few things done to it. Windows and the Mac each implement it; the pill, the grip's height and the saved
// place are decided here, once.
type surface interface {
	bounds() placement // the window's corner and size now
	place(p placement) // moves and sizes it without activating or restacking it
	workArea() Area    // the work area of the screen it is on
	onTop(on bool)     // keeps it above other windows, or stops
}

// layout is the window's state: pinned, the page's logical height, and the full window while it is the pill.
type layout struct {
	s             surface
	dir           string // the state folder: window.json
	pinned        bool   // keep on top: the window opens on top
	dpi           int    // 96 is 100%; a Mac works in points and stays at 96
	logicalHeight int    // what the page and window.json speak
	full          *placement
}

func (l *layout) px(logical int) int { return scale(logical, l.dpi) }

// remember saves the full window's corner and logical height; the pill saves where the full window was.
func (l *layout) remember() {
	p := l.s.bounds()
	if l.full != nil {
		p = *l.full
	}
	_ = saveState(l.dir, saved{X: p.X, Y: p.Y, Height: l.logicalHeight})
}

// pin toggles keeping on top and returns the new state; the pill stays on top whatever this says.
func (l *layout) pin() bool {
	l.pinned = !l.pinned
	if l.full == nil {
		l.s.onTop(l.pinned)
	}
	return l.pinned
}

func (l *layout) shrink() {
	if l.full != nil {
		return
	}
	p := l.s.bounds()
	l.full = &p
	l.s.onTop(true)
	l.s.place(placement{p.X, p.Y, l.px(PillW), l.px(PillH)})
}

func (l *layout) restore() {
	if l.full == nil {
		return
	}
	r := *l.full
	l.full = nil
	l.s.onTop(l.pinned)
	a := l.s.workArea()
	h := clampHeight(l.px(l.logicalHeight), l.px(MinHeight), a)
	x, y := fit(r.X, r.Y, l.px(Width), h, a)
	l.s.place(placement{x, y, l.px(Width), h})
}

// resize makes the full window wanted logical pixels high, width unchanged, and lifts it if its bottom would leave the screen.
func (l *layout) resize(wanted int, final bool) {
	if l.full != nil {
		return
	}
	r, a := l.s.bounds(), l.s.workArea()
	h := clampHeight(l.px(wanted), l.px(MinHeight), a)
	l.logicalHeight = unscale(h, l.dpi)
	x, y := fit(r.X, r.Y, l.px(Width), h, a)
	l.s.place(placement{x, y, l.px(Width), h})
	if final {
		l.remember()
	}
}

// unscale is physical pixels as logical ones at a display's DPI.
func unscale(px, dpi int) int { return px * 96 / dpi }

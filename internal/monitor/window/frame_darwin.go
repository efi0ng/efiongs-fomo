//go:build darwin && cgo

package window

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa
#import <Cocoa/Cocoa.h>
#import <objc/runtime.h>
#include <math.h>
#include <stdlib.h>

// Cocoa counts in points and has its origin at the bottom left of the primary screen; the shared rules count from the top
// left, so every rectangle crosses here flipped. Called on the main thread only.
typedef struct { int x, y, w, h; } mRect;
typedef struct { int left, top, right, bottom; } mArea;

static CGFloat mPrimaryHeight(void) {
	NSScreen *primary = [[NSScreen screens] firstObject];
	return primary ? primary.frame.size.height : 0;
}

static mRect mBounds(void *win) {
	NSRect f = ((NSWindow *)win).frame;
	mRect r = { (int)f.origin.x, (int)(mPrimaryHeight() - f.origin.y - f.size.height), (int)f.size.width, (int)f.size.height };
	return r;
}

static void mPlace(void *win, int x, int y, int w, int h) {
	[(NSWindow *)win setFrame:NSMakeRect(x, mPrimaryHeight() - y - h, w, h) display:YES animate:NO];
}

// The work area (the screen less the menu bar and the Dock) of the screen the rectangle overlaps most, else the nearest.
static mArea mWorkAreaNear(int x, int y, int w, int h) {
	@autoreleasepool {
		CGFloat top = mPrimaryHeight();
		NSRect r = NSMakeRect(x, top - y - h, w, h);
		NSScreen *best = nil;
		CGFloat bestScore = 0;
		for (NSScreen *s in [NSScreen screens]) {
			NSRect both = NSIntersectionRect(r, s.frame);
			CGFloat score = both.size.width * both.size.height;
			if (score <= 0) {
				score = -hypot(NSMidX(r) - NSMidX(s.frame), NSMidY(r) - NSMidY(s.frame));
			}
			if (!best || score > bestScore) {
				best = s;
				bestScore = score;
			}
		}
		NSRect v = best ? best.visibleFrame : NSZeroRect;
		mArea a = { (int)v.origin.x, (int)(top - v.origin.y - v.size.height), (int)(v.origin.x + v.size.width), (int)(top - v.origin.y) };
		return a;
	}
}

// A borderless NSWindow answers NO to canBecomeKeyWindow, so it would get no keyboard focus and no tooltips. The binding makes a
// plain NSWindow, so NSWindow's own answers are replaced once by ones that say YES for this window and ask the original for any
// other. The window's class is never swapped: WebKit observes the window from the moment the view is in it, the observation lives
// in the window's class, and a swap loses it (macOS 26 then ends the program). Main thread only.
static NSWindow *mKeyable;

static void mAnswerYes(SEL ask) {
	Method m = class_getInstanceMethod([NSWindow class], ask);
	BOOL (*original)(id, SEL) = (BOOL (*)(id, SEL))method_getImplementation(m);
	method_setImplementation(m, imp_implementationWithBlock(^BOOL(id self) { return self == mKeyable || original(self, ask); }));
}

static void mAllowKey(NSWindow *w) {
	if (!mKeyable) {
		mAnswerYes(@selector(canBecomeKeyWindow));
		mAnswerYes(@selector(canBecomeMainWindow));
	}
	mKeyable = w;
}

// No title bar, no frame, rounded corners, and invisible until the page has drawn (alpha 0, as the layered window is on Windows).
// The binding has already ordered the window front (makeKeyAndOrderFront: in its constructor) at size 0, so alpha 0 is set here,
// before the run loop first turns and before anything is drawn.
static void mStyle(void *win) {
	NSWindow *w = (NSWindow *)win;
	mAllowKey(w);
	[w setStyleMask:NSWindowStyleMaskBorderless];
	[w setOpaque:NO];
	[w setBackgroundColor:[NSColor clearColor]];
	[w setHasShadow:YES];
	[w setAlphaValue:0.0];
	NSView *content = w.contentView;
	content.wantsLayer = YES;
	content.layer.cornerRadius = 10;
	content.layer.masksToBounds = YES;
}

static void mOnTop(void *win, int on) {
	[(NSWindow *)win setLevel:on ? NSFloatingWindowLevel : NSNormalWindowLevel];
}

static void mReveal(void *win) {
	NSWindow *w = (NSWindow *)win;
	[w setAlphaValue:1.0];
	[w invalidateShadow];
	[NSApp activateIgnoringOtherApps:YES];
	[w makeKeyAndOrderFront:nil];
}

// Moves the window with the pointer until the left button is released, in a loop of its own on the main thread (the move
// starts from the page's message, so [NSApp currentEvent] is not the mouse-down and performWindowDragWithEvent: has nothing to
// follow). It returns at once when the button is already up; the short wait re-checks the button, so a release seen before the
// loop never leaves it waiting.
static void mDrag(void *win) {
	if (!([NSEvent pressedMouseButtons] & 1)) {
		return;
	}
	NSWindow *w = (NSWindow *)win;
	NSPoint start = [NSEvent mouseLocation];
	NSPoint origin = w.frame.origin;
	while ([NSEvent pressedMouseButtons] & 1) {
		@autoreleasepool {
			NSEvent *e = [NSApp nextEventMatchingMask:NSEventMaskLeftMouseDragged | NSEventMaskLeftMouseUp
											untilDate:[NSDate dateWithTimeIntervalSinceNow:0.2]
											   inMode:NSEventTrackingRunLoopMode
											  dequeue:YES];
			if (!e) {
				continue;
			}
			if (e.type == NSEventTypeLeftMouseUp) {
				break;
			}
			NSPoint now = [NSEvent mouseLocation];
			[w setFrameOrigin:NSMakePoint(origin.x + now.x - start.x, origin.y + now.y - start.y)];
		}
	}
}

// The bundle only starts a program outside it, so the Dock would show a blank icon: the application's icon is set from the
// embedded .icns. Main thread only.
static void mSetDockIcon(const void *bytes, int n) {
	@autoreleasepool {
		NSImage *img = [[NSImage alloc] initWithData:[NSData dataWithBytes:bytes length:n]];
		if (img) {
			[NSApp setApplicationIconImage:img];
		}
		[img release];
	}
}

static void mAlert(const char *title, const char *text) {
	@autoreleasepool {
		[NSApplication sharedApplication];
		[NSApp setActivationPolicy:NSApplicationActivationPolicyRegular];
		[NSApp activateIgnoringOtherApps:YES];
		NSAlert *a = [[NSAlert alloc] init];
		a.messageText = [NSString stringWithUTF8String:title];
		a.informativeText = [NSString stringWithUTF8String:text];
		a.alertStyle = NSAlertStyleCritical;
		[a runModal];
		[a release];
	}
}
*/
import "C"

import (
	"unsafe"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/icon"
)

// The window the web view does not give by itself, done by hand for WKWebView as frame_windows.go does it for WebView2: no
// title bar, rounded corners, a drag by the page's own header, keep-on-top, the pill and the bottom grip's height. Cocoa scales
// by itself, so everything here is in points and the layout runs at 96 DPI, which makes a pixel a point.
type macFrame struct {
	layout
	win unsafe.Pointer // the NSWindow
}

func newMacFrame(win unsafe.Pointer, dir string) *macFrame {
	f := &macFrame{win: win}
	f.layout = layout{s: f, dir: dir, pinned: true, dpi: 96, logicalHeight: MinHeight}
	return f
}

func (f *macFrame) bounds() placement {
	r := C.mBounds(f.win)
	return placement{int(r.x), int(r.y), int(r.w), int(r.h)}
}

func (f *macFrame) place(p placement) {
	C.mPlace(f.win, C.int(p.X), C.int(p.Y), C.int(p.W), C.int(p.H))
}

func (f *macFrame) workArea() Area {
	p := f.bounds()
	return workAreaNear(p)
}

func workAreaNear(p placement) Area {
	a := C.mWorkAreaNear(C.int(p.X), C.int(p.Y), C.int(p.W), C.int(p.H))
	return Area{int(a.left), int(a.top), int(a.right), int(a.bottom)}
}

func (f *macFrame) onTop(on bool) {
	v := 0
	if on {
		v = 1
	}
	C.mOnTop(f.win, C.int(v))
}

// open takes the title bar and frame off, rounds the corners and puts the window at its saved spot (or the middle of the
// screen) at 360 points wide, on top when pinned; it still draws nothing.
func (f *macFrame) open() {
	C.mStyle(f.win)
	C.mSetDockIcon(unsafe.Pointer(&icon.Icns[0]), C.int(len(icon.Icns)))
	s, known := loadState(f.dir)
	f.logicalHeight = max(s.Height, MinHeight)
	probe := placement{s.X, s.Y, 1, 1}
	if !known {
		probe = placement{0, 0, 1, 1} // the primary screen's top-left
	}
	f.place(openAt(s, known, f.dpi, workAreaNear(probe)))
	f.onTop(f.pinned)
}

func (f *macFrame) reveal() { C.mReveal(f.win) }

func (f *macFrame) drag() {
	C.mDrag(f.win)
	if f.full == nil {
		f.remember()
	}
}

// Alert shows an error in a modal alert, before any window exists.
func Alert(title, text string) {
	t, m := C.CString(title), C.CString(text)
	defer C.free(unsafe.Pointer(t))
	defer C.free(unsafe.Pointer(m))
	C.mAlert(t, m)
}

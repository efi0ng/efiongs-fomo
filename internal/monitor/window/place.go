package window

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/efi0ng/efiongs-fomo/internal/privatefile"
)

// The window's measures, in logical pixels.
// Physical pixels are these times the display's scaling.
const (
	Width     = 360
	MinHeight = 720
	PillW     = 150
	PillH     = 40
)

// Area is a work area in physical pixels: the screen less the taskbar.
type Area struct{ Left, Top, Right, Bottom int }

// clampHeight keeps wanted between low and the work area's height; low wins on a screen shorter than that.
func clampHeight(wanted, low int, a Area) int {
	return max(low, min(wanted, a.Bottom-a.Top))
}

func inside(start, size, low, high int) int {
	if size > high-low {
		return low
	}
	return min(max(start, low), high-size)
}

// fit moves the window's corner the least that puts the whole window in a; a window larger than a goes to its top-left.
func fit(x, y, w, h int, a Area) (int, int) {
	return inside(x, w, a.Left, a.Right), inside(y, h, a.Top, a.Bottom)
}

// scale is logical pixels at a display's DPI (96 is 100%).
func scale(logical, dpi int) int { return logical * dpi / 96 }

// placement is where the full window goes, in physical pixels.
type placement struct{ X, Y, W, H int }

// openAt is where the window opens at dpi: the saved corner brought inside area, at the saved logical height (the floor
// when it is lower, the work area's when it is taller); centred in area when nothing was saved.
func openAt(s saved, known bool, dpi int, a Area) placement {
	w := scale(Width, dpi)
	h := clampHeight(scale(max(s.Height, MinHeight), dpi), scale(MinHeight, dpi), a)
	x, y := (a.Left+a.Right-w)/2, (a.Top+a.Bottom-h)/2
	if known {
		x, y = fit(s.X, s.Y, w, h, a)
	}
	return placement{x, y, w, h}
}

// afterDPIChange is the window after Windows moved it to a display at newDPI: the same logical height and width, so a window
// 900 logical pixels high stays 900 (clamped to the new display), with its corner where Windows suggested, brought inside area.
func afterDPIChange(logicalHeight, newDPI, suggestedX, suggestedY int, a Area) placement {
	w := scale(Width, newDPI)
	h := clampHeight(scale(logicalHeight, newDPI), scale(MinHeight, newDPI), a)
	x, y := fit(suggestedX, suggestedY, w, h, a)
	return placement{x, y, w, h}
}

// saved is where the full window was last: the corner in physical pixels, the height in logical ones.
type saved struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Height int `json:"height"`
}

func statePath(dir string) string { return filepath.Join(dir, "window.json") }

// loadState reads the saved spot; ok is false when there is no usable one (a missing or corrupt file never stops the window).
func loadState(dir string) (s saved, ok bool) {
	data, err := os.ReadFile(statePath(dir))
	if err != nil || json.Unmarshal(data, &s) != nil {
		return saved{}, false
	}
	if s.Height < MinHeight {
		s.Height = MinHeight
	}
	return s, true
}

func saveState(dir string, s saved) error {
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return privatefile.Write(statePath(dir), data)
}

package window

import (
	"os"
	"testing"
)

var screen = Area{0, 0, 1920, 1040}

func TestPlacementFitsTheScreenAndKeepsTheLogicalHeightAcrossDPIChanges(t *testing.T) {
	if x, y := fit(1800, 900, 360, 720, screen); x != 1560 || y != 320 {
		t.Errorf("fit pulled the window to %d,%d, want 1560,320", x, y)
	}
	if x, y := fit(-500, -50, 360, 720, screen); x != 0 || y != 0 {
		t.Errorf("fit put an off-screen window at %d,%d, want 0,0", x, y)
	}
	// The 720 floor, clamped to the work area, at width 360.
	if got := openAt(saved{X: 10, Y: 10, Height: 5000}, true, 96, screen); got != (placement{10, 0, 360, 1040}) {
		t.Errorf("a window taller than the work area opened as %+v", got)
	}
	if got := openAt(saved{}, false, 96, screen); got != (placement{780, 160, 360, 720}) {
		t.Errorf("nothing saved opened as %+v, want centred 360x720", got)
	}
	if got := openAt(saved{X: 0, Y: 0, Height: 900}, true, 96, Area{0, 0, 800, 600}); got.H != MinHeight {
		t.Errorf("on a screen shorter than the floor the floor wins: %d", got.H)
	}
	// Moved to a display at 200%: the same 900 logical pixels, 360 logical wide; at 125% on a short work area, clamped.
	if got := afterDPIChange(900, 192, 100, 0, Area{0, 0, 3840, 2100}); got != (placement{100, 0, 720, 1800}) {
		t.Errorf("after a change to 192 DPI: %+v, want 720x1800", got)
	}
	if got := afterDPIChange(900, 120, 3000, 500, screen); got != (placement{1470, 0, 450, 1040}) {
		t.Errorf("after a change to 144 DPI on a short screen: %+v, want 540x1040 pulled inside", got)
	}
}

func TestTheSavedSpotReadsBackAndMissingOrCorruptFilesAreIgnored(t *testing.T) {
	dir := t.TempDir()
	if _, ok := loadState(dir); ok {
		t.Fatal("no file must give no spot")
	}
	if err := saveState(dir, saved{X: 40, Y: 50, Height: 900}); err != nil {
		t.Fatal(err)
	}
	if s, ok := loadState(dir); !ok || s != (saved{40, 50, 900}) {
		t.Errorf("read back %+v %v", s, ok)
	}
	if err := os.WriteFile(statePath(dir), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if s, ok := loadState(dir); ok {
		t.Errorf("a corrupt file read as %+v", s)
	}
	_ = saveState(dir, saved{X: 1, Y: 2, Height: 10})
	if s, _ := loadState(dir); s.Height != MinHeight {
		t.Errorf("a height under the floor reads as %d, want %d", s.Height, MinHeight)
	}
}

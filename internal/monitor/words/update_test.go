package words

import (
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

// Claim 1: an update waits while a command or a merge run is going, and while a reading cannot tell; with none of these it may go.
func TestAnUpdateWaitsForACommandAMergeRunAndAReadingThatCannotTell(t *testing.T) {
	for name, c := range map[string]struct {
		changes []sources.Result
		busy    bool
	}{
		"nothing going on":    {nil, false},
		"a command runs":      {[]sources.Result{ok("activity", "Last command", sources.Activity{Running: true, Action: "start:droplet"})}, true},
		"a merge run is on":   {[]sources.Result{ok("droplet_merge", "Droplet merge run", sources.DropletMerge{Up: true, Merging: true})}, true},
		"merge run unknown":   {[]sources.Result{failed("droplet_merge", "Droplet merge run", "the Droplet didn't answer")}, true},
		"activity not read":   {[]sources.Result{pending("activity", "Last command")}, true},
		"box up, not merging": {[]sources.Result{ok("droplet_merge", "Droplet merge run", sources.DropletMerge{Up: true})}, false},
	} {
		if got := BusyWhy(with(c.changes...), listed); (got != "") != c.busy {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// The Factory lines offer Go back and Install only when there is a release for them, and the buttons are among those the window runs.
func TestTheFactoryLinesOfferGoBackAndInstallWhenThereIsAReleaseAndSayWhyAnUpdateStopped(t *testing.T) {
	setup := listed
	view := Decide(with(), now, 600, setup)
	if _, back := view.Offers()[UpdateBackID]; len(view.Merges.Factory.Actions) != 0 || back {
		t.Fatalf("buttons with no release: %+v", view.Merges.Factory.Actions)
	}
	setup.Factory = Factory{Monitor: Release{Tag: "v1.0.0"}, Back: "v0.20261201.0", Install: "v0.20261220.2", Failure: "the new Monitor did not start"}
	view = Decide(with(), now, 600, setup)
	offers := view.Offers()
	if offers[UpdateBackID].Label != "Go back to v0.20261201.0" || offers[UpdateBackID].Ask == nil || offers[UpdateInstallID].Label != "Install v0.20261220.2" {
		t.Errorf("offers %+v", offers)
	}
	last := view.Merges.Factory.Rows[len(view.Merges.Factory.Rows)-1]
	if last.Name != "Last update" || last.Sub != "the new Monitor did not start" {
		t.Errorf("the reason is not on the lines: %+v", last)
	}
}

// A window whose settings were refused has no reading at all: its update is not held for ever by a reading that can never come; a window
// with readable settings and no reading still waits.
func TestARefusedSettingsWindowIsIdleForTheUpdate(t *testing.T) {
	if got := BusyWhy(nil, Setup{Refused: true}); got != "" {
		t.Errorf("refused window: %q", got)
	}
	if BusyWhy(nil, Setup{}) == "" {
		t.Error("a window with readable settings and no reading is idle")
	}
}

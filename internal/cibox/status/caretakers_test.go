package status_test

import (
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/boxtest"
)

// Each caretaker entry has its schedule's line: its last run and next due day by its own period, from its own place in
// the log store, or off.
func TestStatusShowsEachCaretakerEntrysSchedule(t *testing.T) {
	r := newRig(t)
	box, err := cibox.CentralBox(strings.Replace(boxtest.CentralEntriesText(), "days = 1", "days = 0", 1), "central.toml", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r.deps.Box = box
	r.deps.Sweeps = fakeSweeps{"caretakers/skills/map-caretaker": {{"result": "ok", "started": "2026-12-05T03:00:00+00:00"}}}
	said := strings.Join(r.run("example-factory"), "\n")
	for _, want := range []string{"map-caretaker (acme/tools): off\n", "map-caretaker (acme/skills): last 2026-12-05 ok, next due 2026-12-12\n"} {
		if !strings.Contains(said, want) {
			t.Errorf("status lacks %q:\n%s", want, said)
		}
	}
}

package launch

import (
	"runtime"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/launcher"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/update"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/words"
)

// The updater's pace: the first look after the window has been up two minutes (the readings are in by then), then every half hour.
const (
	updateFirst = 2 * time.Minute
	updateEvery = 30 * time.Minute
)

// newUpdates is the Factory lines' view and the gate of the unattended update.
func (m *monitor) newUpdates(c Config, projects []update.Project) {
	m.view = &update.View{Store: update.Store{Dir: m.dir, GOOS: runtime.GOOS}, State: m.dir, Running: c.Suite, Monitor: c.Version,
		Projects: projects, Source: launcher.Default(), Pin: update.PinOf, Tags: update.PackageTags}
	m.app.Factory = m.view.Factory
	m.gate = update.Gate{On: func() bool { return m.app.Switches().InstallUpdates }, Busy: m.app.Busy}
}

// updateLoop reads the Factory lines' outside facts and, when the switch is on and nothing is running, starts the update: a command like a
// button's, so its log shows on the activity line and the readings see it run.
func (m *monitor) updateLoop(stop <-chan struct{}, push func()) {
	timer := time.NewTimer(updateFirst)
	defer timer.Stop()
	for {
		select {
		case <-stop:
			return
		case <-timer.C:
		}
		m.view.Refresh()
		push()
		m.gate.Run(func() { _ = m.controls.Automatic(words.UpdateAutoID, "Update the Factory", m.gate.Allowed) })
		timer.Reset(updateEvery)
	}
}

// pressUpdate runs Go back or Install, which wait while a command or a merge run is going.
func (m *monitor) pressUpdate(id string) string {
	if why := m.app.Busy(); why != "" {
		return "Can't update now: " + why
	}
	return m.controls.Run(id)
}

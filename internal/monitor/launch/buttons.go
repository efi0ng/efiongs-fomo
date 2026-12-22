package launch

import (
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/commands"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

// newControls is what runs the buttons' commands: it decides from the readings the model holds, and a press reads the command logs again
// first so two presses never start two commands.
func (m *monitor) newControls(exe string) *commands.Controls {
	return &commands.Controls{
		Offered: m.app.Offers, Refusal: m.app.Refusal, Command: m.w.commands.Command, Logs: commandLogs(m.dir), Exe: exe,
		Spawn: commands.Spawn, Now: time.Now,
		Wake: m.wake,
		Reread: func() {
			for _, s := range m.w.sources {
				if s.Source.Name() == "activity" {
					m.app.SetResult(sources.ReadSafely(s.Source))
				}
			}
		},
	}
}

// setScheduler is told which scheduler runs the readings, so a press can ask the activity source again at once.
func (m *monitor) setScheduler(s *sources.Scheduler) {
	m.mu.Lock()
	m.scheduler = s
	m.mu.Unlock()
}

func (m *monitor) wake(name string) {
	m.mu.Lock()
	s := m.scheduler
	m.mu.Unlock()
	if s != nil {
		s.Wake(name)
	}
}

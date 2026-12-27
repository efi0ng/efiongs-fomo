package setup_test

import (
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox/setup"
)

// The memory timer is enabled and started and its service is neither: the timer runs the program's `memory` command as the daemon user with no
// install section. A timer that will not start is said and never fatal, and a second run restarts nothing.
func TestTheMemoryTimerIsEnabledAndStartedAndItsServiceIsNeither(t *testing.T) {
	w := centralUp(t)
	if err := w.run(setup.Options{}); err != nil {
		t.Fatal(err)
	}
	service, timer := w.host.Text("/etc/systemd/system/factory-memory.service"), w.host.Text("/etc/systemd/system/factory-memory.timer")
	if !strings.Contains(service, "User=factory\n") || !strings.Contains(service, "Type=oneshot\n") || strings.Contains(service, "[Install]") ||
		!strings.Contains(service, "ExecStart=/srv/factory/app/.fomo-bin/fomo ci-box memory\n") ||
		!strings.Contains(timer, "OnBootSec=60\nOnUnitActiveSec=60\nAccuracySec=5s\n") || !strings.Contains(timer, "WantedBy=timers.target") {
		t.Errorf("the service is\n%s\nthe timer\n%s", service, timer)
	}
	cmds := w.host.Commands()
	if !contains(cmds, "systemctl enable factory-nats factory-pool factory-cistore factory-jobs factory-needs-you factory-memory.timer factory-daemon") || !contains(cmds, "systemctl start factory-memory.timer") {
		t.Errorf("the commands were %v", cmds)
	}
	w.host.Events = nil
	if err := w.run(setup.Options{}); err != nil {
		t.Fatal(err)
	}
	for _, c := range w.host.Commands() {
		if strings.HasPrefix(c, "systemctl try-restart") {
			t.Errorf("the second run ran %q", c)
		}
	}

	w = centralUp(t)
	w.host.Answer = func(argv []string) (int, string, bool) {
		return 1, "unit masked", strings.Join(argv, " ") == "systemctl start factory-memory.timer"
	}
	if err := w.run(setup.Options{}); err != nil {
		t.Fatal(err)
	}
	if said := strings.Join(w.host.Said(), "\n"); !strings.Contains(said, "the memory timer did not start (1: unit masked); the next run tries again") {
		t.Errorf("said %q", said)
	}
}

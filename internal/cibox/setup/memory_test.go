package setup_test

import (
	"strings"
	"testing"
)

// The memory timer is enabled and started and its service is neither: the timer runs the program's `memory` command as the daemon user with no
// install section. A timer that will not start is said and never fatal, and a second run restarts nothing.
func TestTheMemoryTimerIsEnabledAndStartedAndItsServiceIsNeither(t *testing.T) {
	w := newWorld(t)
	w.inUse()
	if err := w.run(master); err != nil {
		t.Fatal(err)
	}
	service, timer := w.host.Text("/etc/systemd/system/example-memory.service"), w.host.Text("/etc/systemd/system/example-memory.timer")
	if !strings.Contains(service, "User=ci\n") || !strings.Contains(service, "Type=oneshot\n") || strings.Contains(service, "[Install]") ||
		!strings.Contains(service, "ExecStart=/srv/box/project/.fomo-bin/fomo ci-box memory\n") ||
		!strings.Contains(timer, "OnBootSec=60\nOnUnitActiveSec=60\nAccuracySec=5s\n") || !strings.Contains(timer, "WantedBy=timers.target") {
		t.Errorf("the service is\n%s\nthe timer\n%s", service, timer)
	}
	cmds := w.host.Commands()
	if !contains(cmds, "systemctl enable example-nats example-pool example-cistore example-jobs example-needs-you example-memory.timer") || !contains(cmds, "systemctl start example-memory.timer") {
		t.Errorf("the commands were %v", cmds)
	}
	w.host.Events = nil
	if err := w.run(master); err != nil {
		t.Fatal(err)
	}
	for _, c := range w.host.Commands() {
		if strings.HasPrefix(c, "systemctl try-restart") {
			t.Errorf("the second run ran %q", c)
		}
	}

	w = newWorld(t)
	w.inUse()
	w.host.Answer = func(argv []string) (int, string, bool) {
		return 1, "unit masked", strings.Join(argv, " ") == "systemctl start example-memory.timer"
	}
	if err := w.run(master); err != nil {
		t.Fatal(err)
	}
	if said := strings.Join(w.host.Said(), "\n"); !strings.Contains(said, "the memory timer did not start (1: unit masked); the next run tries again") {
		t.Errorf("said %q", said)
	}
}

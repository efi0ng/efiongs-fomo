package commands

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
)

// stopLogs is a logs folder with a Start that runs (wrapper pid 4242), one that ended, and the Stop's own log, which runs.
func stopLogs(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range map[string]string{
		"20261204-100000-000.log": "# {\"action\": \"start:droplet\", \"title\": \"Start on the Droplet\"}\n# pid 1111\nstarting\n# exit 0\n",
		"20261204-101000-000.log": "# {\"action\": \"start:droplet\", \"title\": \"Start on the Droplet\"}\n# pid 4242\nstarting\n",
		"20261204-101500-000.log": "# {\"action\": \"stop_start:droplet\", \"title\": \"Stop\"}\n# pid 5555\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func stopStart(t *testing.T, ended func(int) bool, stop func(func(string)) (int, error)) (code int, said string, order []string) {
	var out bytes.Buffer
	code = StopStart{Logs: stopLogs(t), Out: &out, Alive: func(pid int) bool { return pid == 4242 || pid == 5555 },
		End: func(pid int) bool { order = append(order, fmt.Sprint("end ", pid)); return ended(pid) },
		Stop: func(say func(string)) (int, error) {
			order = append(order, "stop")
			return stop(say)
		}}.Run()
	return code, out.String(), order
}

// Claim 5: Stop while the Droplet starts ends the running start first (only a start, only one that runs), then stops the box, and says when
// something is left in DigitalOcean or it is not known.
func TestStopWhileItStartsEndsTheRunningStartFirstThenStopsAndSaysWhatIsLeft(t *testing.T) {
	left := func(droplets, firewalls int) func(func(string)) (int, error) {
		return func(say func(string)) (int, error) {
			say(fmt.Sprintf("left in DigitalOcean: %d Droplets, %d firewalls", droplets, firewalls))
			return 0, nil
		}
	}
	yes := func(int) bool { return true }
	for _, c := range []struct {
		name  string
		ended func(int) bool
		stop  func(func(string)) (int, error)
		code  int
		said  string
	}{
		{"nothing left", yes, left(0, 0), 0, ""},
		{"a Droplet left", yes, left(1, 0), exitLeftBehind, ""},
		{"a firewall left", yes, left(0, 1), exitLeftBehind, ""},
		{"no count said", yes, func(func(string)) (int, error) { return 0, nil }, exitUnreadable, "check it by hand"},
		{"the stop failed", yes, func(func(string)) (int, error) { return 2, nil }, 2, ""},
		{"the stop did not run", yes, func(func(string)) (int, error) { return 0, fmt.Errorf("no launcher") }, exitUnreadable, "the stop did not run: no launcher"},
		{"the start could not be ended", func(int) bool { return false }, left(0, 0), exitUnreadable, "the start (process 4242) could not be ended"},
	} {
		code, said, order := stopStart(t, c.ended, c.stop)
		if code != c.code || !strings.Contains(said, c.said) || strings.Join(order, ", ") != "end 4242, stop" {
			t.Errorf("%s: exit %d (want %d), order %v, said %q", c.name, code, c.code, order, said)
		}
		if !strings.Contains(said, "ending the start (process 4242 and what it started)") {
			t.Errorf("%s: it does not say it ends the start: %q", c.name, said)
		}
	}
}

// The stop is the launcher's own `ci-box stop --force`, its lines passed on in order and the DigitalOcean counts added up.
func TestTheStopRunsTheLaunchersForceStopAndPassesOnWhatItSays(t *testing.T) {
	var out bytes.Buffer
	code := StopStart{Logs: t.TempDir(), Out: &out, Alive: func(int) bool { return false }, End: func(int) bool { return true },
		Stop: forceStop(os.Args[0], t.TempDir(), "box.toml")}.Run()
	if code != exitLeftBehind || !strings.Contains(out.String(), "destroyed Droplet 4001\n") || !strings.Contains(out.String(), "a warning on stderr\n") ||
		!strings.Contains(out.String(), "left in DigitalOcean: 1 Droplets, 1 firewalls\n") {
		t.Errorf("exit %d, output %q", code, out.String())
	}
}

// A Stop offered while the Droplet started may run after the Start reached the product boxes. The Droplet may be landing
// by then, so nothing is ended or forced.
func TestAStopRunAfterTheDropletIsReadyEndsAndForcesNothing(t *testing.T) {
	logs := stopLogs(t)
	start := "# {\"action\": \"start:droplet\", \"title\": \"Start on the Droplet\"}\n# pid 4242\n" + cibox.ProductBoxesLine + "\nproduct box sample-acme\n"
	if err := os.WriteFile(filepath.Join(logs, "20261204-101000-000.log"), []byte(start), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	code := StopStart{Logs: logs, Out: &out, Alive: func(pid int) bool { return pid == 4242 },
		End:  func(int) bool { t.Error("the Start was ended"); return true },
		Stop: func(func(string)) (int, error) { t.Error("the Droplet was force-stopped"); return 0, nil },
	}.Run()
	if code != exitReady || out.String() != "the Droplet is ready now, so nothing was stopped: press Stop again for the usual choices\n" {
		t.Errorf("exit %d, said %q", code, out.String())
	}
}

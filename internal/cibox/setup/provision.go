package setup

import (
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
)

// packages are the operating system's that a central Droplet's set-up needs.
var packages = []string{"git", "openssh-client", "sudo"}

const (
	packageLimit = 10 * time.Minute
	placeLimit   = 10 * time.Minute
	// provisionMargin is what the run leaves of the provisioning service's limit, so it says what failed before it is killed.
	provisionMargin = 30 * time.Second
)

// Provision is what a central Droplet's provisioning service runs, as root: the operating system's packages, the
// Factory's release in its folder on the box, then that release's own set-up (a trial's program when trialProgram is
// there). The release is placed by the daemon's user once that user exists, so its folder stays that user's (git refuses
// a root run in another user's folder), and by root only on a fresh box. The set-up's output is said as it was, and ok is
// its own answer; err is a step before it, which changed no service.
func Provision(box *cibox.Box, h Host, trialProgram string, trial bool) (ok bool, err error) {
	deadline := h.Now().Add(unitTimeout*time.Second - provisionMargin)
	l := layout{box}
	if err := installPackages(h); err != nil {
		return false, err
	}
	app := box.Folders.App
	if _, err := writeIfChanged(h, path.Join(app, "factory.toml"), cibox.CentralFactoryToml, 0o644); err != nil {
		return false, err
	}
	// The daemon user's home for both, so the install reads the host file there and takes the Factory's range.
	install := []string{"env", "HOME=" + box.Folders.Home, l.launcherPath(), "fomo-agents", "install", app}
	if code, _ := h.Run([]string{"id", l.ci()}); code == 0 {
		install = l.asCI(l.launcherPath(), "fomo-agents", "install", app)
	}
	if code, out := h.RunWithin(install, placeLimit); code != 0 {
		return false, fmt.Errorf("the Factory's release was not placed in %s (%d): %s", app, code, oneLine(out, 300))
	}
	return runSetUp(l, h, trialProgram, trial, deadline)
}

// runSetUp is the placed release's own set-up, a trial's own program when trialProgram is there.
func runSetUp(l layout, h Host, trialProgram string, trial bool, deadline time.Time) (bool, error) {
	argv := []string{l.launcherPath(), "ci-box"}
	if code, _ := h.Run([]string{"test", "-x", trialProgram}); code == 0 {
		argv = []string{trialProgram}
	}
	argv = append(argv, "set-up")
	if trial {
		argv = append(argv, "--trial")
	}
	return sayRun(h, argv, "the set-up", deadline)
}

// sayRun runs a step of a provisioning within what is left of its service's time and says its output as it was; ok is
// the step's own answer.
func sayRun(h Host, argv []string, what string, deadline time.Time) (ok bool, err error) {
	code, out := h.RunWithin(argv, deadline.Sub(h.Now()))
	if out = strings.TrimRight(out, "\n"); out != "" {
		h.Say(out)
	}
	if code == 124 {
		return false, fmt.Errorf("%s ran over the provisioning service's time", what)
	}
	return code == 0, nil
}

func installPackages(h Host) error {
	if code, _ := h.Run(append([]string{"dpkg", "-s"}, packages...)); code == 0 {
		return nil
	}
	apt := []string{"env", "DEBIAN_FRONTEND=noninteractive", "apt-get"}
	for _, args := range [][]string{{"update", "-qq"}, append([]string{"install", "-y", "-qq", "--no-install-recommends"}, packages...)} {
		if code, out := h.RunWithin(append(append([]string{}, apt...), args...), packageLimit); code != 0 {
			return fmt.Errorf("apt-get %s failed (%d): %s", args[0], code, oneLine(out, 300))
		}
	}
	return nil
}

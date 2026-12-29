package setup

import (
	"fmt"
	"path"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
)

// What a product box's set-up is: the job service and the jobs that run its one product's code, the scope user and the
// timers. It has no daemon, broker, pool, log store, pages or needs-you, and is given no key of theirs.

// gitLimit is one git call of a provisioning.
const gitLimit = 5 * time.Minute

// productPrograms are the pinned programs a product box's jobs run: without one the set-up fails.
var productPrograms = []string{programLanding, programJobs, programCistore}

// RunProduct brings a product box to this release's state: Run's counterpart, with the same put-back.
func RunProduct(box *cibox.Box, h Host, fetch Fetcher, opt Options) error {
	r := &run{box: box, l: layout{box}, h: h, fetch: fetch, opt: opt}
	if err := r.addUsers(); err != nil {
		return err
	}
	files := []fallback{{box.Users.Sudoers, "", 0o440}, {r.l.JobConfig(), r.l.ci(), 0o600}}
	for _, program := range productPrograms {
		files = append(files, fallback{box.Program(program), "", programMode})
	}
	was := make([]*saved, len(files))
	for i, f := range files {
		var err error
		if was[i], err = save(h, f); err != nil {
			return err
		}
	}
	if opt.Trial {
		r.serves = serving(h)
		if code, _ := h.Run([]string{"test", "-x", cibox.TrialProgram}); code == 0 {
			r.program = cibox.TrialProgram
		}
	}
	units := r.l.productUnits(opt.Trial, r.program)
	before := make([]*saved, len(units))
	for i, u := range units {
		var err error
		if before[i], err = save(h, fallback{u.path, "root", 0o644}); err != nil {
			return err
		}
	}
	changed := make([]bool, len(units))
	if err := r.applyProduct(units, changed); err != nil {
		r.restoreUnits(units, before, changed)
		restore(h, files, was)
		return err
	}
	return nil
}

func (r *run) applyProduct(units []unitFile, changed []bool) error {
	h, ci, box := r.h, r.l.ci(), r.box
	for _, program := range productPrograms {
		if _, err := r.installRequired(program); err != nil {
			return err
		}
	}
	if err := sh(h, "install", "-d", "-o", ci, "-g", ci, "-m", "0755", box.Folders.Daemon, box.Folders.Bin, box.Pool.Dir); err != nil {
		return err
	}
	r.ensureSwap()
	for _, step := range []func() error{r.installSudoers, r.putGitFiles, r.ensureFiles, r.putHostFile, r.own} {
		if err := step(); err != nil {
			return err
		}
	}
	jobsChanged, err := writeIfChanged(h, r.l.JobConfig(), r.l.jobConfigText(box.Product.Broker, !r.lands()), 0o600)
	if err != nil {
		return err
	}
	if jobsChanged {
		if err := sh(h, "chown", ci+":"+ci, r.l.JobConfig()); err != nil {
			return err
		}
	}
	if err := r.writeUnits(units, changed); err != nil {
		return err
	}
	if err := sh(h, append([]string{"systemctl", "enable"}, r.l.productBootUnits(!r.lands())...)...); err != nil {
		return err
	}
	if r.unitChanged(units, changed, r.l.unit(box.Services.Jobs)) || jobsChanged {
		if err := r.restart(box.Services.Jobs); err != nil {
			return err
		}
	}
	r.startTimer(r.l.memoryTimerName(), "memory")
	if r.lands() {
		r.startTimer(r.l.updateTimerName(), "self-update")
	}
	return r.lockRoot()
}

func (l layout) updateTimerName() string { return cibox.ProductUpdate + ".timer" }

// productUnits are a product box's service files.
func (l layout) productUnits(trial bool, program string) []unitFile {
	s := l.Services
	return []unitFile{
		{l.unit(s.Jobs), l.jobsUnit()}, {l.unit(s.Provision), l.provisionUnit(trial, program)},
		{l.unit(s.Memory), l.memoryUnit()}, {l.memoryTimerPath(), l.memoryTimer()},
		{l.unit(cibox.ProductUpdate), l.updateUnit()}, {path.Join("/etc/systemd/system", l.updateTimerName()), l.updateTimer()},
	}
}

// productBootUnits are enabled at boot. A plain trial box never updates itself.
func (l layout) productBootUnits(trial bool) []string {
	boot := []string{l.Services.Jobs, l.memoryTimerName()}
	if !trial {
		boot = append(boot, l.updateTimerName())
	}
	return boot
}

// The self-update's service looks for a newer Factory release and, with no job running, installs it and has the
// provisioning service set the box up. Its limit holds an install, that service's run and, after a failure, a second.
const (
	updateFirstLook = 300
	updateInterval  = 1200
	updateTimeout   = 3600
)

func (l layout) updateUnit() string {
	return "[Unit]\n" + l.nameLine("box self-update") + "After=network-online.target\nWants=network-online.target\n" +
		fmt.Sprintf("\n[Service]\nType=oneshot\nUser=%s\nGroup=%s\nWorkingDirectory=%s\nEnvironment=HOME=%s\nTimeoutStartSec=%d\nExecStart=%s\n",
			l.ci(), l.ci(), l.Folders.App, l.Folders.Home, updateTimeout, quoted(l.launcherPath(), "ci-box", "self-update"))
}

func (l layout) updateTimer() string {
	return "[Unit]\n" + l.nameLine("box self-update, every 20 minutes") +
		fmt.Sprintf("\n[Timer]\nOnBootSec=%d\nOnUnitActiveSec=%d\n\n[Install]\nWantedBy=timers.target\n", updateFirstLook, updateInterval)
}

// ProvisionProduct is what a product box's provisioning service runs, as root: the operating system's packages, the tip
// of the branch the product's clone follows, the product's own provisioning script, then the set-up of the Factory's
// release, which is already placed (a start and the self-update place it, so a release put back stays). A plain trial
// box's clone is the tree its start sent; one that serves has a real clone and runs the script as a live box does. err
// is a step before the script, which changed no service.
func ProvisionProduct(h Host, trialProgram string, trial bool) (ok bool, err error) {
	deadline := h.Now().Add(unitTimeout*time.Second - provisionMargin)
	text, err := h.Read(cibox.ProductCopy)
	if err != nil {
		return false, fmt.Errorf("%s cannot be read: %w", cibox.ProductCopy, err)
	}
	note, err := cibox.ParseProductNote(string(text))
	if err != nil {
		return false, err
	}
	if err := installPackages(h); err != nil {
		return false, err
	}
	l := layout{cibox.FactoryProductBox()}
	plain := trial && !serving(h)
	// Before the daemon's user exists the start has just made the clone, at the tip.
	if code, _ := h.Run([]string{"id", l.ci()}); code == 0 && !plain {
		for _, args := range [][]string{{"fetch", "-q", "origin", note.Branch}, {"checkout", "-q", "-f", "--detach", "FETCH_HEAD"}} {
			if code, out := h.RunWithin(l.asCI(append([]string{"git", "-C", cibox.ProductDir}, args...)...), gitLimit); code != 0 {
				return false, fmt.Errorf("the product's clone was not brought to %s (%d): %s", note.Branch, code, oneLine(out, 300))
			}
		}
	}
	box, err := cibox.OpenProductBox(h.Read)
	if err != nil {
		return false, err
	}
	argv := []string{"env", "-C", cibox.ProductDir, "bash", path.Join(cibox.ProductDir, box.Services.ProvisionScript), "--target", box.Product.Target}
	if plain {
		argv = append(argv, "--trial")
	}
	if ok, err := sayRun(h, argv, "the product's script", deadline); !ok || err != nil {
		return false, err
	}
	return runSetUp(layout{box}, h, trialProgram, trial, deadline)
}

package setup

import (
	"fmt"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/agentconf"
	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/machinedir"
)

// Options say which box this is: whether it is a trial.
type Options struct {
	Trial bool
	// Caddy is the pages server's release; it is used only when the box has pages.
	Caddy CaddyPin
}

// run is one set-up.
type run struct {
	box   *cibox.Box
	l     layout
	h     Host
	fetch Fetcher
	nats  NatsPin
	opt   Options
	// daemon is the daemon's file for this box, "" when the box waits for the next set-up.
	daemon string
	// program is a central trial box's own set-up program, which its provisioning service then runs; "" is the release's.
	program string
	// serves is a trial with the serving mark.
	serves bool
}

// lands is whether the box does a live box's work: the live box, or a trial that serves. Such a trial still keeps a
// trial's pool settings and records no pod.
func (r *run) lands() bool { return !r.opt.Trial || r.serves }

// serving is whether the box has the mark of a trial that serves.
func serving(h Host) bool {
	code, _ := h.Run([]string{"test", "-e", cibox.ServingMark})
	return code == 0
}

// Run brings a central Droplet to this release's state. It stops at the first step that cannot be done; from the first program
// swapped on, a failure puts back the service files this run wrote and the files of the put-back list.
func Run(box *cibox.Box, h Host, fetch Fetcher, nats NatsPin, opt Options) error {
	r := &run{box: box, l: layout{box}, h: h, fetch: fetch, nats: nats, opt: opt}
	r.serves = opt.Trial && serving(h)
	started := h.Now()
	if err := r.addUsers(); err != nil {
		return err
	}
	// The files a failed set-up puts back, read before the programs are swapped: a failure from here on puts them back too.
	files := r.putBack()
	was := make([]*saved, len(files))
	for i, f := range files {
		var err error
		if was[i], err = save(h, f); err != nil {
			return err
		}
	}
	var err error
	if r.daemon, err = r.daemonFile(); err != nil { // before anything changes
		return err
	}
	if opt.Trial { // the release may not provision yet what the trial's own program does
		if code, _ := h.Run([]string{"test", "-x", cibox.TrialProgram}); code == 0 {
			r.program = cibox.TrialProgram
		}
	}
	units := r.l.units(opt.Trial, r.daemon != "", r.program)
	before := make([]*saved, len(units))
	for i, u := range units {
		var err error
		if before[i], err = save(h, fallback{u.path, "root", 0o644}); err != nil {
			return err
		}
	}
	changed := make([]bool, len(units))
	if err := r.apply(units, changed); err != nil {
		r.restoreUnits(units, before, changed)
		restore(h, files, was)
		return err
	}
	r.installPages(started.Add(unitTimeout*time.Second - pagesMargin)) // after everything a landing needs: it says what fails and never fails the set-up
	return nil
}

// putBack is the files a failed set-up puts back, with the owner and mode the box makes each with.
func (r *run) putBack() []fallback {
	ci := r.l.ci()
	return []fallback{
		{r.box.Users.Sudoers, "", 0o440}, {r.l.JobConfig(), ci, 0o600}, {r.box.DaemonFile(), "", 0o644},
		{r.l.startPath(), ci, 0o755}, {r.box.Program(programLanding), "", 0o755}, {r.box.Program(programReview), "", 0o755},
		// rebuilt whole from the box file and this release: a failed one leaves the pool its old file
		{r.l.poolConfig(), ci, 0o640},
	}
}

// addUsers makes the broker's user, the daemon's and, where the box runs a product's scope, the scope step's, none of which can log in.
func (r *run) addUsers() error {
	users := [][2]string{{r.box.Users.Broker, r.box.Users.BrokerHome}, {r.l.ci(), r.box.Folders.Home}}
	if r.l.scope() != "" {
		users = append(users, [2]string{r.l.scope(), r.box.Users.ScopeHome})
	}
	for _, u := range users {
		if u[0] == "" { // a product box has no broker
			continue
		}
		if code, _ := r.h.Run([]string{"id", u[0]}); code != 0 {
			if err := sh(r.h, "useradd", "--system", "--home-dir", u[1], "--shell", "/usr/sbin/nologin", u[0]); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *run) apply(units []unitFile, changed []bool) error {
	h, ci, broker := r.h, r.l.ci(), r.box.Users.Broker
	landing, err := r.installRequired(programLanding) // before anything else changes: no box is left with a job file that names a program it does not have
	if err != nil {
		return err
	}
	if _, err := r.installRequired(programReview); err != nil {
		return err
	}
	if err := sh(h, "install", "-d", "-o", ci, "-g", ci, "-m", "0755", r.box.Folders.Daemon, r.box.Folders.Review, r.box.Folders.Bin); err != nil {
		return err
	}
	if err := r.putStartPath(landing); err != nil {
		return err
	}
	if err := sh(h, "install", "-d", "-o", broker, "-g", broker, "-m", "0750", r.box.Users.BrokerHome); err != nil {
		return err
	}
	if err := sh(h, "install", "-d", "-o", ci, "-g", broker, "-m", "0750", r.box.Pool.Dir); err != nil {
		return err
	}
	r.ensureSwap()
	natsNew, err := r.installNats()
	if err != nil {
		return err
	}
	poolSwapped, poolPinned, err := r.swapPool()
	if err != nil {
		return err
	}
	limits, err := r.refreshPool(poolPinned)
	if err != nil {
		return err
	}
	cistore, err := r.swapOptional(programCistore, "serve")
	if err != nil {
		return err
	}
	jobs, err := r.swapOptional(programJobs, "the job service")
	if err != nil {
		return err
	}
	needsYou, err := r.swapOptional(programNeedsYou, "the needs-you service")
	if err != nil {
		return err
	}
	if r.box.JobOfKind(cibox.JobMapCaretaker) != "" { // the job file names the program, so a box that lists the job must have it; one with no audit job has none
		for _, program := range []string{programMapCaretaker, programMapCheck} { // the daemon runs both by bare name from the program folder
			if _, err := r.installRequired(program); err != nil {
				return err
			}
		}
	}
	needsYouConfig, err := r.putNeedsYouConfig()
	if err != nil {
		return err
	}
	if err := r.installSudoers(); err != nil {
		return err
	}
	if err := r.putGitFiles(); err != nil {
		return err
	}
	if _, err := writeIfChanged(h, cibox.CentralProgressFile, cibox.CentralProgressToml, 0o644); err != nil {
		return err
	}
	store, err := r.takeStoreNames()
	if err != nil {
		return err
	}
	if err := r.ensureFiles(); err != nil {
		return err
	}
	if err := r.putHostFile(); err != nil {
		return err
	}
	if r.daemon != "" {
		if _, err := writeIfChanged(h, r.box.DaemonFile(), r.daemon, 0o644); err != nil {
			return err
		}
	}
	if err := r.own(); err != nil {
		return err
	}
	if err := r.ensureRepos(); err != nil {
		return err
	}
	r.warmToolCache()
	jobsConfig, err := r.putJobConfig() // before the daemon's check and its unit: the check reads the config the daemon will run with
	if err != nil {
		return err
	}
	if r.daemon != "" && r.lands() { // the daemon's own check, with its file, the programs and the key as the service will find them: before its unit is written
		if err := r.checkDaemonFile(); err != nil {
			return err
		}
	}
	if err := r.writeUnits(units, changed); err != nil {
		return err
	}
	if err := sh(h, append([]string{"systemctl", "enable"}, r.l.bootUnits(!r.lands(), r.daemon != "")...)...); err != nil {
		return err
	}
	s := r.box.Services
	restarts := []struct {
		service string
		force   bool
	}{{s.Broker, natsNew}, {s.Pool, poolSwapped || limits}, {s.Cistore, cistore || store}, {s.Jobs, jobs}, {s.NeedsYou, needsYou || needsYouConfig}}
	for _, x := range restarts {
		if r.unitChanged(units, changed, r.l.unit(x.service)) || x.force {
			if err := r.restart(x.service); err != nil {
				return err
			}
		}
	}
	if r.unitChanged(units, changed, r.l.memoryTimerPath()) {
		if err := r.restart(r.l.memoryTimerName()); err != nil {
			return err
		}
	}
	r.startTimer(r.l.memoryTimerName(), "memory")
	if err := r.lockRoot(); err != nil {
		return err
	}
	if jobsConfig { // a refusal fails the set-up: the old job process would run on under a config it was not given
		return sh(h, "systemctl", "try-restart", "--no-block", s.Jobs)
	}
	return nil
}

// writeUnits writes each service file that differs, marking it, and has systemd read them.
func (r *run) writeUnits(units []unitFile, changed []bool) error {
	for i, u := range units {
		var err error
		if changed[i], err = writeIfChanged(r.h, u.path, u.text, 0o644); err != nil {
			return err
		}
	}
	if anyTrue(changed) {
		return sh(r.h, "systemctl", "daemon-reload")
	}
	return nil
}

// lockRoot locks root's password, when it is not locked, and makes it never expire: PAM refuses root's sessions and cron
// jobs with an expired password, locked or not. DigitalOcean marks it as to be changed (a last change on day 0) and gives it
// a limit of 14600 days; both go, since PAM counts a password with no last change from 1970, which is past that limit.
func (r *run) lockRoot() error {
	_, out := r.h.Run([]string{"passwd", "-S", "root"})
	state := strings.Fields(out)
	if len(state) < 2 || state[1] != "L" {
		if err := sh(r.h, "passwd", "-l", "root"); err != nil {
			return err
		}
	}
	if len(state) > 4 && (strings.Contains(state[2], "1970") || state[4] != "-1") {
		return sh(r.h, "chage", "-d", "-1", "-M", "-1", "root")
	}
	return nil
}

// startTimer starts a timer: enabling alone waits for a reboot. No landing needs it at once, so a timer that does not
// start is said and the next run tries again.
func (r *run) startTimer(name, what string) {
	if code, out := r.h.Run([]string{"systemctl", "start", name}); code != 0 {
		r.h.Say(fmt.Sprintf("provision: the %s timer did not start (%d: %s); the next run tries again", what, code, oneLine(out, 200)))
	}
}

func anyTrue(b []bool) bool {
	for _, x := range b {
		if x {
			return true
		}
	}
	return false
}

func (r *run) unitChanged(units []unitFile, changed []bool, file string) bool {
	for i, u := range units {
		if u.path == file {
			return changed[i]
		}
	}
	return false
}

// restart takes effect what changed, without waiting. The broker's restart must work (the services are bound to it); another's that systemd rejects is said, not fatal: it runs as it was until restarted.
func (r *run) restart(service string) error {
	argv := []string{"systemctl", "try-restart", "--no-block", service}
	if service == r.box.Services.Broker {
		return sh(r.h, argv...)
	}
	if code, out := r.h.Run(argv); code != 0 {
		r.h.Say(fmt.Sprintf("provision: systemctl try-restart %s failed (%d): %s; %s runs as it was until it is restarted", service, code, oneLine(out, 200), service))
	}
	return nil
}

// restoreUnits puts back the service files this run wrote (their old bytes, owner and mode; one that did not exist is removed) and reloads systemd, so a failed run
// leaves the box's services as they were. Best effort: the failure being reported is the run's, not this.
func (r *run) restoreUnits(units []unitFile, before []*saved, changed []bool) {
	wrote := false
	for i, u := range units {
		if !changed[i] {
			continue
		}
		wrote = true
		if before[i] == nil {
			r.h.Run([]string{"rm", "-f", u.path})
		} else if err := r.h.Write(u.path, before[i].data, Spec{Owner: before[i].owner, Group: before[i].group, Mode: before[i].mode}); err != nil {
			r.h.Say(fmt.Sprintf("provision: could not restore %s: %v", u.path, err))
		}
	}
	if wrote {
		r.h.Run([]string{"systemctl", "daemon-reload"})
	}
}

// installSudoers writes the drop-in under a name sudo ignores and checks it there: only a file `visudo` accepts takes its place.
func (r *run) installSudoers() error {
	wanted, place := r.l.sudoers(!r.lands()), r.box.Users.Sudoers
	if old, found, err := read(r.h, place); err != nil || (found && string(old) == wanted) {
		return err
	}
	staged := place + ".staged"
	if err := r.h.Write(staged, []byte(wanted), Spec{Mode: 0o440}); err != nil {
		return err
	}
	if err := sh(r.h, "visudo", "-c", "-f", staged); err != nil {
		r.h.Run([]string{"rm", "-f", staged})
		return err
	}
	return sh(r.h, "mv", "-f", staged, place)
}

// putGitFiles writes GitHub's published host key and the git settings of the daemon's user and the scope step's, where each of them reads them.
func (r *run) putGitFiles() error {
	files := []struct{ path, text string }{{r.l.knownHosts(), r.box.Droplet.HostKey + "\n"}, {r.l.gitConfig(), r.l.gitConfigText()}}
	if r.l.scope() != "" {
		files = append(files, struct{ path, text string }{r.l.scopeGitConfig(), scopeGitConfigText()})
	}
	for _, f := range files {
		if _, err := writeIfChanged(r.h, f.path, f.text, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// ensureFiles makes the box's secrets and settings files exist (empty when new), so `own` gives each its owner and mode; a file there is never touched.
func (r *run) ensureFiles() error {
	for _, path := range []string{r.box.SecretsFile(), r.box.SettingsFile(), r.l.onceFile()} {
		if _, found, err := read(r.h, path); err != nil {
			return err
		} else if !found {
			if err := r.h.Write(path, nil, Spec{Mode: 0o600}); err != nil {
				return err
			}
		}
	}
	return nil
}

// putHostFile makes the daemon user a Factory host: its `fomo-agents install` then takes the Factory's range, whatever a project's
// [agents] package says. A file the user holds that reads, or the machine-wide one when the user's is absent (the lookup `fomo-agents`
// makes), is kept, so a host's own choice stands and no empty per-user file shadows it; the user's file is its own, so its own
// `fomo-agents host set` can change it.
func (r *run) putHostFile() error {
	file := r.box.HostFile()
	for _, place := range []string{file, machinedir.LinuxMachineHostFile()} {
		old, found, err := read(r.h, place)
		if err != nil {
			return err
		}
		if !found {
			continue
		}
		if _, perr := agentconf.ParseHost(string(old)); perr != nil {
			return fmt.Errorf("the host file %s does not parse, so it is left as it is: %w", place, perr)
		}
		return nil
	}
	text, err := agentconf.Host{}.Text()
	if err != nil {
		return err
	}
	return r.h.Write(file, []byte(text), Spec{Owner: r.l.ci(), Group: r.l.ci(), Mode: 0o644})
}

// own hands every file and folder of the daemon's user and the scope step's over with its mode: the last thing a root process writes, so a file the
// daemon opens is never one root made after.
func (r *run) own() error {
	h, ci := r.h, r.l.ci()
	if err := sh(h, "chown", "-R", ci+":"+ci, r.box.Folders.Home, r.box.Pool.Dir); err != nil {
		return err
	}
	if scope := r.l.scope(); scope != "" {
		if err := sh(h, "install", "-d", "-o", scope, "-g", scope, "-m", "0700", r.box.Users.ScopeHome); err != nil {
			return err
		}
	}
	for _, o := range append(r.l.folders(), r.l.files()...) {
		if o.path == "" { // a folder this kind of box has none of
			continue
		}
		if code, _ := h.Run([]string{"test", "-e", o.path}); code != 0 {
			continue
		}
		if err := sh(h, "chown", o.owner+":"+o.group, o.path); err != nil {
			return err
		}
		if err := sh(h, "chmod", fmt.Sprintf("%04o", uint32(o.mode)), o.path); err != nil {
			return err
		}
	}
	return nil
}

// putNeedsYouConfig writes the needs-you service's file at the broker's address from the pool's settings; true when it changed (the service restarts).
// With no pool settings yet it waits for a start. It holds no login.
func (r *run) putNeedsYouConfig() (bool, error) {
	url, err := r.brokerURL()
	if err != nil || url == "" {
		return false, err
	}
	return writeIfChanged(r.h, r.l.needsYouConfig(), r.l.needsYouConfigText(url), 0o600)
}

// putJobConfig writes the job service's file (the kinds this release's daemon starts, at the broker's address); true when it changed (the service
// restarts). With no pool settings yet it waits: a start makes them and sets up again. It holds no login. It is written after `own` and handed to the
// daemon's user at once, and after the programs it names are in place.
func (r *run) putJobConfig() (bool, error) {
	url, err := r.brokerURL()
	if err != nil || url == "" {
		return false, err
	}
	changed, err := writeIfChanged(r.h, r.l.JobConfig(), r.l.jobConfigText(url, !r.lands()), 0o600)
	if err != nil || !changed {
		return false, err
	}
	return true, sh(r.h, "chown", r.l.ci()+":"+r.l.ci(), r.l.JobConfig())
}

func (r *run) brokerURL() (string, error) {
	text, _, err := read(r.h, r.l.poolConfig())
	return brokerAddress(text), err
}

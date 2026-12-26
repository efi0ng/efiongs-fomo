package setup

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/brokerconf"
	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
	"github.com/efi0ng/efiongs-fomo/internal/landing/boxjob"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/mapcaretaker"
)

const (
	systemctl = "/usr/bin/systemctl"
	// unitTimeout is how long systemd lets the provisioning service run: it ends before the daemon's update gives up and rolls back.
	unitTimeout = 1200
	// The job service waits this long for a job to end before it kills it, and its stop waits a little longer.
	jobGraceSeconds = 120
	jobStopSeconds  = jobGraceSeconds + 30
	// jobOOMScore makes a job the first thing killed when memory runs short, before the daemon, the broker and the pool.
	jobOOMScore = 1000
)

// quoted is a word list as a POSIX shell reads it.
func quoted(words ...string) string {
	q := make([]string, len(words))
	for i, w := range words {
		q[i] = remote.Quote(w)
	}
	return strings.Join(q, " ")
}

// str is a TOML basic string.
func str(s string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return strings.TrimSuffix(b.String(), "\n")
}

func strs(list []string) string {
	q := make([]string, len(list))
	for i, s := range list {
		q[i] = str(s)
	}
	return "[" + strings.Join(q, ", ") + "]"
}

// sudoers is the one drop-in: the daemon user starts the root provisioning service (that exact command) and, on a box
// that runs a project's scope, runs the scope command [landing] names as its scope user (the job appends the base and the
// merge commit, which the * takes).
func (l layout) sudoers() string {
	what, scope := "the one thing", ""
	if l.scope() != "" {
		what, scope = "the two things", fmt.Sprintf("%s ALL=(%s) NOPASSWD: %s *\n", l.ci(), l.scope(), quoted(l.Landing.ScopeCommand...))
	}
	return fmt.Sprintf("# %s box: %s %s may do with another user's rights, and nothing else.\n%s ALL=(root) NOPASSWD: %s\n%s",
		l.Droplet.Label, what, l.ci(), l.ci(), quoted(systemctl, "start", l.provisionUnitName()), scope)
}

// sshCommand is a clone's core.sshCommand: the deploy key and the pinned host key.
func (l layout) sshCommand() string {
	return l.Box.SSHCommand()
}

// gitConfigText is the daemon user's global git identity and ssh command.
func (l layout) gitConfigText() string {
	return fmt.Sprintf("[user]\n\tname = %s\n\temail = %s\n[core]\n\tsshCommand = %s\n", l.Landing.BotName, l.Landing.BotEmail, l.sshCommand())
}

// scopeGitConfigText is the scope user's: it only reads trees the daemon user made, so any directory is safe for it, and it writes into none of them.
func scopeGitConfigText() string { return "[safe]\n\tdirectory = *\n" }

func (l layout) nameLine(what string) string {
	return fmt.Sprintf("Description=%s %s\n", l.Droplet.Label, what)
}

// recordsLines are the unit lines of a box that records its pods: the shared folder (0750, the daemon user's) and the setting that points at it.
func recordsLines(envName string, extra ...string) string {
	lines := append([]string{"StateDirectory=" + recordsState, "StateDirectoryMode=0750", "Environment=" + envName + "=/var/lib/" + recordsState}, extra...)
	return strings.Join(lines, "\n") + "\n"
}

func (l layout) conditions(paths ...string) string {
	var b strings.Builder
	for _, p := range paths {
		b.WriteString("ConditionPathExists=" + p + "\n")
	}
	return b.String()
}

func (l layout) brokerUnit() string {
	return "[Unit]\n" + l.nameLine("pod pool broker") + "After=network-online.target\nWants=network-online.target\n\n[Service]\nUser=" + l.Users.Broker +
		"\nExecStart=" + l.Program("nats-server") + " -c " + l.pool(brokerconf.ConfigFile) + "\nRestart=on-failure\nRestartSec=5\n\n[Install]\nWantedBy=multi-user.target\n"
}

// after is what a unit that speaks to the broker waits for: the box's own broker, or on a product box, whose broker is
// another box's, the network.
func (l layout) after() string {
	if l.Services.Broker == "" {
		return "After=network-online.target\nWants=network-online.target\n"
	}
	return "After=" + l.Services.Broker + ".service\nRequires=" + l.Services.Broker + ".service\n"
}

// poolUnit: a trial box's pool records nothing (no folder, no setting).
func (l layout) poolUnit(trial bool) string {
	records := ""
	if !trial {
		records = recordsLines("POD_POOL_RECORDS")
	}
	return "[Unit]\n" + l.nameLine("pod pool") + l.after() + "\n[Service]\nUser=" + l.ci() + "\nGroup=" + l.ci() + "\nEnvironmentFile=" + l.pool(poolEnvName) + "\n" + records +
		"ExecStart=" + l.Program(programPool) + " serve --config " + l.poolConfig() + "\nRestart=on-failure\nRestartSec=10\n\n[Install]\nWantedBy=multi-user.target\n"
}

// cistoreUnit: the conditions skip it, with no failure, until the program, the config, its login and the issuer seed are there (a start makes the last two).
func (l layout) cistoreUnit(trial bool) string {
	records := ""
	if !trial {
		records = recordsLines("CISTORE_POD_RECORDS", "Environment=CISTORE_POD_RECORDS_FOLDER="+recordsFolder)
	}
	return "[Unit]\n" + l.nameLine("cistore serve") + l.after() +
		l.conditions(l.Program(programCistore), l.cistoreConfig(), l.pool(brokerconf.ServeCred), l.IssuerSeed()) +
		"\n[Service]\nUser=" + l.ci() + "\nGroup=" + l.ci() + "\n" + records +
		"ExecStart=" + l.Program(programCistore) + " serve --config " + l.cistoreConfig() + " --secrets-file " + l.SecretsFile() + "\nRestart=on-failure\nRestartSec=10\n\n[Install]\nWantedBy=multi-user.target\n"
}

// jobsUnit: stopping it interrupts every job and waits out the grace time first, so the stop timeout is longer.
func (l layout) jobsUnit() string {
	return "[Unit]\n" + l.nameLine("job service") + l.after() +
		l.conditions(l.Program(programJobs), l.JobConfig(), l.pool(brokerconf.JobsCred)) +
		"\n[Service]\nUser=" + l.ci() + "\nGroup=" + l.ci() + "\nWorkingDirectory=" + l.jobDir() + "\nEnvironmentFile=-" + l.SettingsFile() +
		"\nExecStart=" + l.Program(programJobs) + " serve --config " + l.JobConfig() + fmt.Sprintf("\nOOMScoreAdjust=%d\nTimeoutStopSec=%d\n", jobOOMScore, jobStopSeconds) +
		"Restart=on-failure\nRestartSec=10\n\n[Install]\nWantedBy=multi-user.target\n"
}

func (l layout) needsYouUnit() string {
	return "[Unit]\n" + l.nameLine("needs-you service") + l.after() +
		l.conditions(l.Program(programNeedsYou), l.needsYouConfig(), l.pool(brokerconf.NeedsYouCred)) +
		"\n[Service]\nUser=" + l.ci() + "\nGroup=" + l.ci() + "\nExecStart=" + l.Program(programNeedsYou) + " serve --config " + l.needsYouConfig() +
		"\nRestart=on-failure\nRestartSec=10\n\n[Install]\nWantedBy=multi-user.target\n"
}

// provisionUnit runs the project's set-up script as root, or a central Droplet's or product box's `ci-box provision`
// from the Factory's release; the daemon user's sudo starts it. A product box's stops the job service for the run, so no
// job starts under a set-up, and starts it again whatever the run made of it. It sets HOME itself: a service gives none, and the Factory's launcher it
// runs refuses to start without one. program, when given, provisions in the release's place.
func (l layout) provisionUnit(target string, trial bool, program string) string {
	argv := []string{"bash", path.Join(l.Folders.App, l.Services.ProvisionScript), "--target", target}
	around := [2]string{}
	if l.Product != nil {
		jobs := l.Services.Jobs + ".service"
		around = [2]string{"ExecStartPre=-" + quoted(systemctl, "stop", jobs) + "\n", "ExecStopPost=-" + quoted(systemctl, "start", "--no-block", jobs) + "\n"}
	}
	if l.FactorySetUp() { // no target: each product's copy names its own
		argv = []string{l.launcherPath(), "ci-box", "provision"}
		if program != "" {
			argv = []string{program, "provision"}
		}
	}
	if trial {
		argv = append(argv, "--trial")
	}
	return "[Unit]\n" + l.nameLine("box provisioning") + fmt.Sprintf("\n[Service]\nType=oneshot\nTimeoutStartSec=%d\nWorkingDirectory=%s\nEnvironment=HOME=%s\n%sExecStart=%s\n%s",
		unitTimeout, l.Folders.App, rootHome, around[0], quoted(argv...), around[1])
}

// rootHome is the HOME the provisioning service gives its launcher.
const rootHome = "/root"

// unitFile is one service file the set-up writes.
type unitFile struct{ path, text string }

// units are the files of every service the set-up writes, in the order it writes them.
// The daemon's service is left out while its file waits: the service the box has stays.
func (l layout) units(target string, trial, daemon bool, program string) []unitFile {
	s := l.Services
	units := []unitFile{
		{l.unit(s.Broker), l.brokerUnit()}, {l.unit(s.Pool), l.poolUnit(trial)}, {l.unit(s.Cistore), l.cistoreUnit(trial)},
		{l.unit(s.Jobs), l.jobsUnit()}, {l.unit(s.NeedsYou), l.needsYouUnit()}, {l.unit(s.Provision), l.provisionUnit(target, trial, program)},
		{l.unit(s.Memory), l.memoryUnit()}, {l.memoryTimerPath(), l.memoryTimer()},
	}
	if daemon {
		units = append([]unitFile{{l.unit(s.Daemon), l.daemonUnit()}}, units...)
	}
	return units
}

// bootUnits are the services and the memory timer enabled at boot. A plain trial box never lands, so its daemon is never enabled; nor is the
// daemon of a box that has no daemon unit yet.
func (l layout) bootUnits(trial, daemonUnit bool) []string {
	s := l.Services
	boot := []string{s.Broker, s.Pool, s.Cistore, s.Jobs, s.NeedsYou, l.memoryTimerName()}
	if daemonUnit && !trial {
		boot = append(boot, s.Daemon)
	}
	return boot
}

// needsYouConfigText holds limits, the broker's address and the login's path; no login's content.
func (l layout) needsYouConfigText(url string) string {
	return fmt.Sprintf("out_of_reach_seconds = 180\npod_list_hours = 12\nanswer_hours = 12\ncontext_max_chars = 1000\n\n[broker]\nurl = %s\ncredentials_file = %s\n",
		str(url), str(l.pool(brokerconf.NeedsYouCred)))
}

// jobCommand is what the job service runs for a job: the Factory's own commands, with paths and names only.
func (l layout) jobCommand(job cibox.Job, target string) []string {
	kind := job.Kind
	switch kind {
	case cibox.JobReview:
		argv := []string{l.Program(programReview), "answer", "--daemon-file", l.DaemonFile(), "--settings-from", l.Folders.App, "--pool-login", l.CredsDir()}
		if l.Central != nil { // each repository of the daemon's file names its own key, so no product's is handed to all of them
			return argv
		}
		return append(argv, "--deploy-key-file", l.Landing.DeployKey)
	case cibox.JobDownloads:
		return []string{l.Program(programLanding), "scheduled-check", "downloads", "--dir", l.Folders.Home}
	case cibox.JobMapCaretaker:
		if l.Central != nil {
			return l.caretakerCommand(job.Name)
		}
		return l.mapCaretakerCommand(target)
	}
	if check, ok := daemon.CheckName(kind); ok {
		argv := []string{l.Program(programLanding), "scheduled-check", check, "--dir", l.Folders.Home}
		if l.Product != nil { // its job runs from the product's clone, at the target's tip, with no login in its environment
			argv = append(argv, "--target", target, "--box-jobs", l.JobConfig(), "--factory", l.Folders.App,
				"--cistore", l.Program(programCistore), "--cistore-config", l.cistoreConfig(), "--cistore-secrets", l.SecretsFile())
		}
		return argv
	}
	argv := []string{l.Program(programLanding), kind, "--dir", l.Folders.Home, "--target", target, "--pool-config", l.cred(cibox.PoolConfigName), "--pod-key", l.cred(cibox.AgentKeyName),
		"--cistore", l.Program(programCistore), "--cistore-config", l.cistoreConfig(), "--cistore-secrets", l.SecretsFile()}
	if l.Product != nil {
		argv = append(argv, "--box-jobs", l.JobConfig(), "--factory", l.Folders.App)
	}
	return argv
}

// jobConfigText is the job service's file: one kind for each of the project's jobs, run in the release's tree (a
// product box's in the product's clone).
func (l layout) jobConfigText(url, target string) string {
	var b strings.Builder
	box := ""
	if l.Product != nil { // its job service takes the box's own subjects and bucket
		box = "box = " + str(l.Product.Box) + "\n"
	}
	fmt.Fprintf(&b, "grace_seconds = %d\nlog_dir = %s\n%s\n[broker]\nurl = %s\ncredentials_file = %s\n", jobGraceSeconds, str(l.Folders.JobLogs), box, str(url), str(l.pool(brokerconf.JobsCred)))
	for _, j := range l.Jobs {
		fmt.Fprintf(&b, "\n[kinds.%s]\ncommand = %s\ndir = %s\ntime_limit_seconds = %d\n", j.Name, strs(l.jobCommand(j, target)), str(l.jobDir()), j.TimeLimitSeconds)
		if j.Kind == cibox.JobMapCaretaker {
			fmt.Fprintf(&b, "args_match = %s\n", strs([]string{mapcaretaker.RunIDPattern, mapcaretaker.CardPattern, mapcaretaker.DroppedPattern}))
		}
		if l.Product != nil { // the central daemon's request
			match := boxjob.ScheduledArgsMatch
			if j.Kind == cibox.JobTest {
				match = boxjob.ArgsMatch
			}
			fmt.Fprintf(&b, "args_match = %s\n", strs(match))
		}
	}
	return b.String()
}

// memoryInterval is the seconds between two readings of the box's memory.
const memoryInterval = 60

func (l layout) memoryTimerName() string { return l.Services.Memory + ".timer" }
func (l layout) memoryTimerPath() string {
	return path.Join("/etc/systemd/system", l.memoryTimerName())
}

// memoryUnit is started by the timer only, so it has no [Install] and is never enabled. It reads /proc only, as the daemon user, and prints one line to the journal.
func (l layout) memoryUnit() string {
	return "[Unit]\n" + l.nameLine("box memory reading") + "\n[Service]\nType=oneshot\nUser=" + l.ci() + "\nGroup=" + l.ci() + "\nExecStart=" + quoted(l.launcherPath(), "ci-box", "memory") + "\n"
}

func (l layout) memoryTimer() string {
	return "[Unit]\n" + l.nameLine(fmt.Sprintf("box memory reading, every %d s", memoryInterval)) +
		fmt.Sprintf("\n[Timer]\nOnBootSec=%d\nOnUnitActiveSec=%d\nAccuracySec=5s\n\n[Install]\nWantedBy=timers.target\n", memoryInterval, memoryInterval)
}

// mapCaretakerCommand is the audit's job: paths and the names of secrets and settings, never a key. The schedule adds the run's id and the card.
func (l layout) mapCaretakerCommand(target string) []string {
	m := l.MapCaretaker
	argv := []string{l.Program(programMapCaretaker), "run", "--dir", l.Folders.Home, "--target", target, "--repo", l.Droplet.Repo, "--settings", m.Settings, "--session", m.Session,
		"--secrets", l.SecretsFile(), "--client-id-secret", m.ClientIDSecret, "--key-file-secret", l.Secrets.CaretakerKeyFile,
		"--review", l.Program(programReview), "--pool-login", l.CredsDir(), "--deploy-key-file", l.Landing.DeployKey, "--release-from", l.Folders.App}
	return withOptional(argv, [][2]string{{"--model-key-secret", m.ModelKeySecret}, {"--pod-cap-env", m.PodCapSetting}, {"--model-cap-env", m.ModelCapSetting}})
}

// withOptional is argv with each flag whose value is given.
func withOptional(argv []string, flags [][2]string) []string {
	for _, f := range flags {
		if f[1] != "" {
			argv = append(argv, f[0], f[1])
		}
	}
	return argv
}

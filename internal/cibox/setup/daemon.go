package setup

import (
	"bytes"
	"fmt"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/secretfile"
)

const (
	// A daemon check asks GitHub for the queue and reads the job service, and the daemon retries a failed first look itself, so a refusal from one bad
	// answer is tried again. The worst case of the whole step is 3*90 + 2*10 + 90 = 380 s of the provisioning service's 1200.
	checkTries = 3
	checkWait  = 10 * time.Second
	checkLimit = 90 * time.Second
	// A review desk's lines are told apart in the whole file's check by this start.
	deskLine = "review desk"
)

// appKey is the GitHub App's key file, the daemon user's, which the daemon's file names.
func (l layout) appKey() string { return l.AppKey() }

// daemonFile is the daemon's file for this box, from the box's own files (the App's client id in the secrets file, the periods in the settings file) and
// its box file; "" when the box cannot have it yet. A trial box that has no client id never lands and says nothing. Any other
// box waits for the next set-up and says so, as its first set-up runs before a start puts the client id and the key there; one that has the daemon's
// unit already fails: the old updater must roll back, not commit a switch to a daemon it cannot run.
func (r *run) daemonFile() (string, error) {
	secrets, settings, err := r.boxEnv()
	if err != nil {
		return "", err
	}
	clientID := strings.TrimSpace(secrets[r.box.Daemon.ClientIDSecret])
	var wanted string
	if clientID != "" {
		if wanted, err = r.l.daemonText(clientID, settings); err != nil {
			return "", err
		}
	}
	if !r.lands() {
		return wanted, nil
	}
	var missing []string
	if clientID == "" {
		missing = append(missing, fmt.Sprintf("%s in %s", r.box.Daemon.ClientIDSecret, r.box.SecretsFile()))
	}
	if code, _ := r.h.Run([]string{"test", "-e", r.l.appKey()}); code != 0 {
		missing = append(missing, "App key "+r.l.appKey())
	}
	if len(missing) == 0 {
		return wanted, nil
	}
	if _, installed, err := read(r.h, r.l.unit(r.box.Services.Daemon)); err != nil {
		return "", err
	} else if installed {
		return "", fmt.Errorf("the daemon cannot be set up: no %s; the box's daemon stays as it is", strings.Join(missing, " and no "))
	}
	r.h.Say(fmt.Sprintf("provision: the daemon waits for the next set-up: no %s yet; the daemon's unit stays as it is", strings.Join(missing, " and no ")))
	return "", nil
}

// boxEnv is the box's secrets and settings files as pairs: one that is absent or not a dotenv file has none.
func (r *run) boxEnv() (secrets, settings map[string]string, err error) {
	for i, file := range []string{r.box.SecretsFile(), r.box.SettingsFile()} {
		text, _, err := read(r.h, file)
		if err != nil {
			return nil, nil, err
		}
		pairs, perr := secretfile.Parse(string(text), file)
		if perr != nil {
			pairs = nil
		}
		if i == 0 {
			secrets = pairs
		} else {
			settings = pairs
		}
	}
	return secrets, settings, nil
}

// daemonText is the daemon's file: paths, names, days and ids, never a secret (the keys it names stay in their own files). It is built from the Factory's own
// types and encoded by the library; the daemon's own reader refuses an unknown or empty key, which `daemon check` finds.
func (l layout) daemonText(clientID string, settings map[string]string) (string, error) {
	d := l.Daemon
	var reviews *daemon.Reviews
	if repos := l.centralReviewRepos(clientID); len(repos) > 0 {
		// A central Droplet has no session bot of its own: each repository's factory.toml fills that mark.
		reviews = &daemon.Reviews{Kind: l.JobOfKind(cibox.JobReview), Dir: l.Folders.Review, Progress: d.Progress,
			Marks: map[string]string{"LANDING_BOT": l.Landing.BotLogin}, Repos: repos}
	}
	// A product's copy is only read: nothing is installed into it or run from it.
	update := &daemon.Update{Program: l.startPath(), Setup: []string{"sudo", "-n", systemctl, "start", l.provisionUnitName()}, Tools: d.Tools, Release: l.Folders.App}
	host := daemon.Host{
		Dir:      l.Folders.Daemon,
		Service:  daemon.Service{Runner: l.Program(programJobs), Config: l.JobConfig(), Credentials: l.JobCaller()},
		LogStore: &daemon.LogStore{Program: l.Program(programCistore), Config: l.cistoreConfig(), Secrets: []string{l.SecretsFile()}},
		Update:   update,
		Reviews:  reviews,
		Projects: l.centralEntries(clientID, settings),
		// none for a box file with no [[caretaker]]
		Caretakers: l.centralCaretakers(clientID),
	}
	var b bytes.Buffer
	if err := toml.NewEncoder(&b).Encode(host); err != nil {
		return "", fmt.Errorf("the daemon's file cannot be written: %w", err)
	}
	return b.String(), nil
}

// daemonUnit runs the daemon from its file. It restarts after a failure, not after a stop (`stop` writes daemon.stop, which ends it idle, and a finished
// update exits 75). No check before a start: it would keep the daemon from repairing an update cut short.
func (l layout) daemonUnit() string {
	return "[Unit]\n" + l.nameLine("landing daemon") + "After=network-online.target\nWants=network-online.target\n\n[Service]\nUser=" + l.ci() + "\nGroup=" + l.ci() +
		"\nWorkingDirectory=" + l.Folders.Home + "\nExecStart=" + l.startPath() + " daemon run --file " + l.DaemonFile() + "\nRestart=on-failure\nRestartSec=30\n\n[Install]\nWantedBy=multi-user.target\n"
}

// asCI is the command as the daemon's user, with its home.
func (l layout) asCI(argv ...string) []string {
	return append([]string{"runuser", "-u", l.ci(), "--", "env", "HOME=" + l.Folders.Home}, argv...)
}

// runCheck is `daemon check` of the daemon's file, as the daemon's user with the start path's program (the one the service will run); a try that overruns is a failure.
func (r *run) runCheck(extra ...string) (int, string) {
	argv := r.l.asCI(r.l.startPath(), "daemon", "check", "--file", r.box.DaemonFile())
	return r.h.RunWithin(append(argv, extra...), checkLimit)
}

// checkDaemonFile is the daemon's own check of the file, up to three tries: a refusal fails the set-up with the check's last lines, before the daemon's
// unit is written. Then the check of the whole file, only for the lines of the review desk and of the caretaker entries, which are said and never fail:
// neither lands a thing, so a repository that cannot be read keeps nothing else from landing.
func (r *run) checkDaemonFile() error {
	for _, p := range r.box.Central.Products {
		if err := r.checkProject(p.Repo); err != nil {
			return err
		}
	}
	code, text := r.runCheck()
	if code == 0 {
		return nil
	}
	desk := checkBlock(text, deskLine)
	said := false
	for _, c := range r.box.Central.Caretakers {
		block := strings.Join(checkBlock(text, c.Repo+" (daemon "), " | ")
		if strings.Contains(block, "check failed:") || strings.Contains(block, "refused:") {
			r.h.Say(fmt.Sprintf("provision: the map caretaker of %s is not whole (%s); landings are not held back", c.Repo, block))
			said = true
		}
	}
	if said && !strings.Contains(strings.Join(desk, " "), "not answered:") {
		return nil
	}
	if len(desk) == 0 {
		desk = []string{fmt.Sprintf("the check of the review desk did not finish (%s)", oneLine(text, 200))}
	}
	r.h.Say(fmt.Sprintf("provision: the review desk is not whole (%s); landings are not held back", strings.Join(desk, " | ")))
	return nil
}

// checkBlock is the check's lines from the one that begins with start, with the indented lines below it, each trimmed.
func checkBlock(text, start string) []string {
	var block []string
	inside := false
	for _, line := range strings.Split(text, "\n") {
		inside = strings.HasPrefix(line, start) || (inside && strings.HasPrefix(line, " "))
		if inside {
			block = append(block, strings.TrimSpace(line))
		}
	}
	return block
}

// checkProject is the daemon's check of one project of its file, up to three tries.
func (r *run) checkProject(project string) error {
	for try := 1; ; try++ {
		code, text := r.runCheck("--project", project)
		if code == 0 {
			return nil
		}
		if try == checkTries {
			return fmt.Errorf("the daemon's check of %s refused it after %d tries: %s", r.box.DaemonFile(), checkTries, lastLines(text, 8))
		}
		r.h.Say(fmt.Sprintf("provision: the daemon's check refused the file (%s); trying again", oneLine(text, 200)))
		r.h.Sleep(checkWait)
	}
}

// lastLines is the last n lines of the text, joined on one line.
func lastLines(text string, n int) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	return strings.Join(lines[max(0, len(lines)-n):], " | ")
}

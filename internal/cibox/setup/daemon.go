package setup

import (
	"bytes"
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/secretfile"
	"github.com/efi0ng/efiongs-fomo/internal/tomlstrict"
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

// reviewRepo is one repository of the project's list of those whose reviews the daemon answers; the marker is for the review desk's own reader.
type reviewRepo struct {
	Name         string `toml:"name"`
	Marker       string `toml:"marker"`
	Config       string `toml:"config"`
	Template     string `toml:"template"`
	TemplateFrom string `toml:"template_from" optional:"true"`
	// A central Droplet's own, never a project's list's: the repository's deploy key on the box, and git's ssh command with it.
	DeployKeyFile string `toml:"-" optional:"true"`
	SSHCommand    string `toml:"-" optional:"true"`
}

// appKey is the GitHub App's key file, the daemon user's, which the daemon's file names.
func (l layout) appKey() string { return l.AppKey() }

// daemonFile is the daemon's file for this box, from the box's own files (the App's client id in the secrets file, the periods in the settings file) and
// the project's list of review repositories; "" when the box cannot have it yet. A trial box that has no client id never lands and says nothing. Any other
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
		repos, err := r.reviewRepos()
		if err != nil {
			return "", err
		}
		if wanted, err = r.l.daemonText(clientID, settings, repos); err != nil {
			return "", err
		}
	}
	if r.opt.Trial {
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

// reviewRepos are the repositories the desk answers: a central Droplet's box file's, else the project's list in its release.
func (r *run) reviewRepos() ([]reviewRepo, error) {
	if r.box.Central != nil {
		return r.l.centralReviewRepos(), nil
	}
	file := path.Join(r.box.Folders.App, r.box.Daemon.ReviewRepos)
	text, found, err := read(r.h, file)
	if err != nil || !found {
		if err == nil {
			err = fmt.Errorf("%s is not there", file)
		}
		return nil, err
	}
	var list struct {
		Repo []reviewRepo `toml:"repo"`
	}
	if err := tomlstrict.Decode(string(text), file, &list); err != nil {
		return nil, err
	}
	return list.Repo, nil
}

// daemonText is the daemon's file: paths, names, days and ids, never a secret (the keys it names stay in their own files). It is built from the Factory's own
// types and encoded by the library; the daemon's own reader refuses an unknown or empty key, which `daemon check` finds.
func (l layout) daemonText(clientID string, settings map[string]string, repos []reviewRepo) (string, error) {
	d := l.Daemon
	var reviews *daemon.Reviews
	if len(repos) > 0 {
		reviews = &daemon.Reviews{Kind: l.JobOfKind(cibox.JobReview), Dir: l.Folders.Review, Progress: d.Progress, Marks: map[string]string{}}
		for name, value := range map[string]string{"DEV_BOT": d.DevBot, "DEV_EMAIL": d.DevEmail, "LANDING_BOT": l.Landing.BotLogin} {
			if value != "" { // a central Droplet has no session bot of its own: each repository's factory.toml fills that mark
				reviews.Marks[name] = value
			}
		}
		for _, repo := range repos {
			reviews.Repos = append(reviews.Repos, daemon.ReviewRepo{Name: repo.Name, Config: repo.Config, Template: repo.Template, TemplateFrom: repo.TemplateFrom,
				ClientID: clientID, KeyFile: l.appKey(), DeployKeyFile: repo.DeployKeyFile, SSHCommand: repo.SSHCommand})
		}
	}
	update := &daemon.Update{Program: l.startPath(), Setup: []string{"sudo", "-n", systemctl, "start", l.provisionUnitName()}, Tools: d.Tools}
	var projects []daemon.Entry
	if l.Central != nil {
		update.Release = l.Folders.App // a product's copy is only read: nothing is installed into it or run from it
		projects = l.centralEntries(clientID, settings)
	} else {
		entry := daemon.Entry{
			Repo: d.Repo, Checkout: l.Folders.App, Dir: l.Folders.Home, Work: l.Folders.Work, JobKind: l.JobOfKind(cibox.JobTest),
			LogPrefix: d.LogPrefix, ClientID: clientID, KeyFile: l.appKey(),
		}
		for _, sw := range l.Sweeps {
			if days, _ := cibox.Period(settings, sw.Setting); days > 0 {
				entry.Schedule = append(entry.Schedule, daemon.Schedule{Name: sw.Name, Kind: sw.Job, Days: days, Task: sw.Task})
			}
		}
		projects = []daemon.Entry{entry}
	}
	host := daemon.Host{
		Dir:      l.Folders.Daemon,
		Service:  daemon.Service{Runner: l.Program(programJobs), Config: l.JobConfig(), Credentials: l.JobCaller()},
		LogStore: &daemon.LogStore{Program: l.Program(programCistore), Config: l.cistoreConfig(), Secrets: []string{l.SecretsFile()}},
		Update:   update,
		Reviews:  reviews,
		Projects: projects,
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
// unit is written. Then the check of the whole file, only for the review desk's lines, which are said and never fail: a repository that cannot be read keeps
// nothing else from landing.
func (r *run) checkDaemonFile() error {
	projects := []string{r.box.Daemon.Repo}
	if r.box.Central != nil {
		projects = nil
		for _, p := range r.box.Central.Products {
			projects = append(projects, p.Repo)
		}
	}
	for _, project := range projects {
		if err := r.checkProject(project); err != nil {
			return err
		}
	}
	code, text := r.runCheck()
	var desk []string
	inside := false
	for _, line := range strings.Split(text, "\n") {
		inside = strings.HasPrefix(line, deskLine) || (inside && strings.HasPrefix(line, " "))
		if inside {
			desk = append(desk, strings.TrimSpace(line))
		}
	}
	if code != 0 && len(desk) == 0 {
		desk = []string{fmt.Sprintf("the check of the review desk did not finish (%s)", oneLine(text, 200))}
	}
	if code != 0 {
		r.h.Say(fmt.Sprintf("provision: the review desk is not whole (%s); landings are not held back", strings.Join(desk, " | ")))
	}
	return nil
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

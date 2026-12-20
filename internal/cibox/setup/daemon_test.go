package setup_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox/setup"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/setup/settest"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
)

const (
	daemonUnit  = "/etc/systemd/system/example-daemon.service"
	appKey      = "/srv/box/github-app.pem"
	secretsFile = "/srv/box/secrets.env"
	settingsEnv = "/srv/box/settings.env"
	reviewRepos = `[[repo]]
name = "acme/project"
marker = "p-review"
config = "tools/review.toml"
template = "docs/review.md"

[[repo]]
name = "acme/other"
marker = "o-review"
config = "review.toml"
template = "docs/review.md"
template_from = "acme/project"
`
)

// withDaemon gives the box what its daemon needs: the App's client id and key, the project's list of review repositories and its periods.
func (w *world) withDaemon() {
	w.host.Files[secretsFile] = &settest.File{Data: []byte("BUCKET_NAME=b\nLOG_KEY=k\nAPP_CLIENT_ID=Iv1.example\n"), Owner: "ci", Group: "ci", Mode: 0o600}
	w.host.Files[appKey] = &settest.File{Data: []byte("key"), Owner: "ci", Group: "ci", Mode: 0o600}
	w.host.Files[settingsEnv] = &settest.File{Data: []byte("SWEEP_SUITE_DAYS=2\nSWEEP_CHECK_DAYS=0\n"), Owner: "ci", Group: "ci", Mode: 0o600}
	w.host.Files["/srv/box/project/tools/review_repos.toml"] = &settest.File{Data: []byte(reviewRepos)}
}

// refuseCheck makes the daemon's own check refuse, as the box's program would for a file it cannot run.
func (w *world) refuseCheck() {
	w.host.Answer = func(argv []string) (int, string, bool) {
		return 1, "daemon check: [[project]] 1: client_id is empty", contains(argv, "daemon") && contains(argv, "check")
	}
}

// A daemon's file written for a project is accepted by the daemon's own reader, with the project's facts in it: the folders and programs from the
// settings, a schedule for each period above 0, a review desk with its repositories, and the key's path, never a key.
func TestTheDaemonsOwnReaderAcceptsTheFileWrittenForTheProject(t *testing.T) {
	w := newWorld(t)
	w.inUse()
	w.withDaemon()
	if err := w.run(master); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "example.toml")
	if err := os.WriteFile(file, []byte(w.host.Text(daemonFile)), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := daemon.LoadFile(file)
	if err != nil {
		t.Fatalf("the daemon refuses its file: %v\n%s", err, w.host.Text(daemonFile))
	}
	h, p := f.Host, f.Host.Projects[0]
	if p.Repo != "acme/project" || p.JobKind != "pr-test" || p.Checkout != "/srv/box/project" || p.KeyFile != appKey || p.ClientID != "Iv1.example" {
		t.Errorf("the project is %+v", p)
	}
	if len(p.Schedule) != 1 || p.Schedule[0].Name != "full-suite" || p.Schedule[0].Days != 2 || p.Schedule[0].Kind != "full-suite" || p.Schedule[0].Task != "suite" {
		t.Errorf("a period of 0 is no schedule, and the other is: %+v", p.Schedule)
	}
	if h.Update.Program != startPath || strings.Join(h.Update.Setup, " ") != "sudo -n /usr/bin/systemctl start example-provision.service" || strings.Join(h.Update.Tools, " ") != "cistore job-runner review" {
		t.Errorf("the update is %+v", h.Update)
	}
	if h.Reviews.Kind != "review" || len(h.Reviews.Repos) != 2 || h.Reviews.Repos[1].TemplateFrom != "acme/project" || h.Reviews.Marks["LANDING_BOT"] != "example-bot[bot]" || h.Reviews.Marks["DEV_BOT"] != "example-dev[bot]" {
		t.Errorf("the review desk is %+v", h.Reviews)
	}
	if strings.Contains(w.host.Text(daemonFile), "key\n") || f.Name != "example" {
		t.Errorf("the file is %q named %q", w.host.Text(daemonFile), f.Name)
	}
	// A period that is no whole number is the day a day.
	w.host.Files[settingsEnv].Data = []byte("SWEEP_SUITE_DAYS=soon\nSWEEP_CHECK_DAYS=3\n")
	if err := w.run(master); err != nil {
		t.Fatal(err)
	}
	if text := w.host.Text(daemonFile); !strings.Contains(text, "days = 1") || !strings.Contains(text, "days = 3") {
		t.Errorf("the periods are in\n%s", text)
	}
}

// A refused daemon check fails the set-up and leaves the daemon's file, its start-path copy of landing and its service as they were; so does a failure
// at any other effect of a box whose daemon is set up.
func TestARefusedDaemonCheckLeavesTheFileTheCopyAndTheServiceAsTheyWere(t *testing.T) {
	kept := append([]string{daemonUnit}, putBack...)
	prepare := func() *world {
		w := newWorld(t)
		w.inUse()
		w.withDaemon()
		if err := w.run(master); err != nil {
			t.Fatal(err)
		}
		w.fetch.Programs["landing"] = []byte("landing v2") // a later release: another program, other periods
		w.host.Files[settingsEnv].Data = []byte("SWEEP_SUITE_DAYS=3\n")
		w.host.Events, w.host.Slept = nil, 0
		return w
	}
	w := prepare()
	before := w.host.Snapshot(kept...)
	w.refuseCheck()
	err := w.run(master)
	if err == nil || !strings.Contains(err.Error(), "refused it after 3 tries") {
		t.Fatalf("a refused check gave %v", err)
	}
	if wrote := strings.Join(w.host.Writes(), " "); !strings.Contains(wrote, daemonFile) || !strings.Contains(wrote, startPath) || strings.Contains(wrote, daemonUnit) {
		t.Errorf("the refused run wrote %q: the file and the copy are written before the check and the service after it", wrote)
	}
	if after := w.host.Snapshot(kept...); after != before {
		t.Errorf("after the refusal\n%s\nbefore\n%s", after, before)
	}
	if w.host.Slept != 2 || !strings.Contains(strings.Join(w.host.Said(), "\n"), "trying again") {
		t.Errorf("the check was tried again %d times, saying %q", w.host.Slept, w.host.Said())
	}

	counting := prepare()
	counting.host.Counting = true
	if err := counting.run(master); err != nil {
		t.Fatal(err)
	}
	for k := 1; k <= counting.host.Counted; k++ {
		w := prepare()
		before := w.host.Snapshot(kept...)
		w.host.Counting, w.host.FailAt = true, k
		if w.run(master) != nil {
			if after := w.host.Snapshot(kept...); after != before {
				t.Fatalf("effect %d failed: the files are now\n%s\nwere\n%s", k, after, before)
			}
		}
	}
}

// A box with no App login yet waits for its next set-up, says so and leaves the daemon's service as it is; a box that has the daemon's service
// already fails, before anything changes. A trial box with no login never lands and says nothing.
func TestAMissingAppLoginWaitsOnANewBoxAndFailsOnOneWithADaemon(t *testing.T) {
	w := newWorld(t)
	w.inUse()
	if err := w.run(master); err != nil {
		t.Fatal(err)
	}
	if said := strings.Join(w.host.Said(), "\n"); !strings.Contains(said, "the daemon waits for the next set-up: no APP_CLIENT_ID in /srv/box/secrets.env and no App key /srv/box/github-app.pem yet") {
		t.Errorf("said %q", said)
	}
	if w.host.Text(daemonFile) != "" || w.host.Text(daemonUnit) != "" || !contains(w.host.Commands(), "systemctl enable example-nats example-pool example-cistore example-jobs example-needs-you example-memory.timer") {
		t.Errorf("a waiting box has a daemon's file or service, or enables it: %v", w.host.Commands())
	}

	w = newWorld(t)
	w.inUse()
	w.host.Files[daemonUnit] = &settest.File{Data: []byte("# the installed daemon\n")}
	before := w.host.Snapshot(append([]string{daemonUnit}, putBack...)...)
	if err := w.run(master); err == nil || !strings.Contains(err.Error(), "the box's daemon stays as it is") {
		t.Fatalf("a box with a daemon gave %v", err)
	}
	if after := w.host.Snapshot(append([]string{daemonUnit}, putBack...)...); after != before || len(w.host.Writes()) != 0 {
		t.Errorf("the box changed: wrote %v", w.host.Writes())
	}

	w = newWorld(t)
	w.inUse()
	if err := w.run(setup.Options{Target: "master", Trial: true}); err != nil {
		t.Fatal(err)
	}
	for _, line := range w.host.Said() {
		if strings.Contains(line, "daemon") {
			t.Errorf("a trial said %q", line)
		}
	}
}

// A trial box with its login has its daemon's file and service but never enables it and never asks it to check; a box that lands enables it.
func TestATrialsDaemonServiceIsWrittenButNeverEnabledOrChecked(t *testing.T) {
	for _, trial := range []bool{true, false} {
		w := newWorld(t)
		w.inUse()
		w.withDaemon()
		if err := w.run(setup.Options{Target: "master", Trial: trial}); err != nil {
			t.Fatal(err)
		}
		if w.host.Text(daemonFile) == "" || w.host.Text(daemonUnit) == "" {
			t.Errorf("trial=%v: no daemon file or service", trial)
		}
		var enabled, checked bool
		for _, c := range w.host.Commands() {
			enabled = enabled || (strings.HasPrefix(c, "systemctl enable") && strings.Contains(c, "example-daemon"))
			checked = checked || strings.Contains(c, " daemon check ")
		}
		if enabled == trial || checked == trial {
			t.Errorf("trial=%v: the daemon was enabled %v, checked %v", trial, enabled, checked)
		}
	}
}

// The landing clone is made once, as the daemon's user, with the deploy key and the bot's identity; a failure is said and never fatal, as is a tool
// that cannot be put in the cache. A box that has the clone, and a trial box, make none.
func TestTheLandingCloneAndTheToolCacheAreSaidAndNeverFatal(t *testing.T) {
	w := newWorld(t)
	w.inUse()
	w.host.Answer = func(argv []string) (int, string, bool) {
		return 1, "no route to host", contains(argv, "clone") || (contains(argv, "review") && contains(argv, "--version"))
	}
	if err := w.run(master); err != nil {
		t.Fatal(err)
	}
	said := strings.Join(w.host.Said(), "\n")
	if !strings.Contains(said, "the landing clone /srv/box/work was not made (no route to host)") || !strings.Contains(said, "the pinned tools are not in ci's cache (review: no route to host)") {
		t.Errorf("said %q", said)
	}
	var clone string
	for _, c := range w.host.Commands() {
		if strings.Contains(c, " clone ") {
			clone = c
		}
	}
	want := "runuser -u ci -- env HOME=/srv/box git clone -q -c user.name=example-bot[bot] -c user.email=1+example-bot[bot]@users.noreply.example.test " +
		"-c core.sshCommand=ssh -i /srv/box/.ssh/deploy -o IdentitiesOnly=yes -o UserKnownHostsFile=/srv/box/.ssh/known_hosts git@example.test:acme/project.git /srv/box/work"
	if clone != want {
		t.Errorf("the clone ran\n%s\nwant\n%s", clone, want)
	}
	for _, again := range []setup.Options{{Target: "master", Trial: true}, master} {
		w = newWorld(t)
		w.inUse()
		w.host.Files["/srv/box/work/.git/HEAD"] = &settest.File{}
		if again.Trial {
			delete(w.host.Files, "/srv/box/work/.git/HEAD")
		}
		if err := w.run(again); err != nil {
			t.Fatal(err)
		}
		for _, c := range w.host.Commands() {
			if strings.Contains(c, " clone ") {
				t.Errorf("trial=%v: %s", again.Trial, c)
			}
		}
	}
}

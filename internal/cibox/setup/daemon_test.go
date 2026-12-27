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
	daemonUnit  = "/etc/systemd/system/factory-daemon.service"
	appKey      = "/srv/factory/github-app.pem"
	secretsFile = "/srv/factory/secrets.env"
	settingsEnv = "/srv/factory/settings.env"
)

// noLogin takes the App's client id and key off the box.
func (w *world) noLogin() {
	w.host.Files[secretsFile].Data = nil
	delete(w.host.Files, appKey)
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
	if err := os.WriteFile(file, []byte(w.host.Text(oneBoxDaemonFile)), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := daemon.LoadFile(file)
	if err != nil {
		t.Fatalf("the daemon refuses its file: %v\n%s", err, w.host.Text(oneBoxDaemonFile))
	}
	h, p := f.Host, f.Host.Projects[0]
	if p.Repo != "acme/project" || p.JobKind != "pr-test" || p.Checkout != "/srv/box/project" || p.KeyFile != oneBoxAppKey || p.ClientID != "Iv1.example" {
		t.Errorf("the project is %+v", p)
	}
	if len(p.Schedule) != 1 || p.Schedule[0].Name != "full-suite" || p.Schedule[0].Days != 2 || p.Schedule[0].Kind != "full-suite" || p.Schedule[0].Task != "suite" {
		t.Errorf("a period of 0 is no schedule, and the other is: %+v", p.Schedule)
	}
	if h.Update.Program != oneBoxStartPath || strings.Join(h.Update.Setup, " ") != "sudo -n /usr/bin/systemctl start example-provision.service" || strings.Join(h.Update.Tools, " ") != "cistore job-runner review" {
		t.Errorf("the update is %+v", h.Update)
	}
	if h.Reviews.Kind != "review" || len(h.Reviews.Repos) != 2 || h.Reviews.Repos[1].TemplateFrom != "acme/project" || h.Reviews.Marks["LANDING_BOT"] != "example-bot[bot]" || h.Reviews.Marks["DEV_BOT"] != "example-dev[bot]" {
		t.Errorf("the review desk is %+v", h.Reviews)
	}
	if strings.Contains(w.host.Text(oneBoxDaemonFile), "key\n") || f.Name != "example" {
		t.Errorf("the file is %q named %q", w.host.Text(oneBoxDaemonFile), f.Name)
	}
	// A period that is no whole number is the day a day.
	w.host.Files[oneBoxSettings].Data = []byte("SWEEP_SUITE_DAYS=soon\nSWEEP_CHECK_DAYS=3\n")
	if err := w.run(master); err != nil {
		t.Fatal(err)
	}
	if text := w.host.Text(oneBoxDaemonFile); !strings.Contains(text, "days = 1") || !strings.Contains(text, "days = 3") {
		t.Errorf("the periods are in\n%s", text)
	}
}

// A refused daemon check fails the set-up and leaves the daemon's file, its start-path copy of landing and its service as they were; so does a failure
// at any other effect of a box whose daemon is set up.
func TestARefusedDaemonCheckLeavesTheFileTheCopyAndTheServiceAsTheyWere(t *testing.T) {
	kept := append([]string{daemonUnit}, putBack...)
	prepare := func() *world {
		w := centralUp(t)
		if err := w.run(setup.Options{}); err != nil {
			t.Fatal(err)
		}
		w.fetch.Programs["landing"] = []byte("landing v2") // a later release: another program, other periods
		w.host.Files[settingsEnv].Data = []byte("SWEEP_SUITE_DAYS=4\n")
		w.host.Events, w.host.Slept = nil, 0
		return w
	}
	w := prepare()
	before := w.host.Snapshot(kept...)
	w.refuseCheck()
	err := w.run(setup.Options{})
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
	if err := counting.run(setup.Options{}); err != nil {
		t.Fatal(err)
	}
	for k := 1; k <= counting.host.Counted; k++ {
		w := prepare()
		before := w.host.Snapshot(kept...)
		w.host.Counting, w.host.FailAt = true, k
		if w.run(setup.Options{}) != nil {
			if after := w.host.Snapshot(kept...); after != before {
				t.Fatalf("effect %d failed: the files are now\n%s\nwere\n%s", k, after, before)
			}
		}
	}
}

// A box with no App login yet waits for its next set-up, says so and leaves the daemon's service as it is; a box that has the daemon's service
// already fails, before anything changes. A trial box with no login never lands and says nothing.
func TestAMissingAppLoginWaitsOnANewBoxAndFailsOnOneWithADaemon(t *testing.T) {
	w := centralUp(t)
	w.noLogin()
	if err := w.run(setup.Options{}); err != nil {
		t.Fatal(err)
	}
	if said := strings.Join(w.host.Said(), "\n"); !strings.Contains(said, "the daemon waits for the next set-up: no APP_CLIENT_ID in /srv/factory/secrets.env and no App key /srv/factory/github-app.pem yet") {
		t.Errorf("said %q", said)
	}
	if w.host.Text(daemonFile) != "" || w.host.Text(daemonUnit) != "" || !contains(w.host.Commands(), "systemctl enable factory-nats factory-pool factory-cistore factory-jobs factory-needs-you factory-memory.timer") {
		t.Errorf("a waiting box has a daemon's file or service, or enables it: %v", w.host.Commands())
	}

	w = centralUp(t)
	w.noLogin()
	w.host.Files[daemonUnit] = &settest.File{Data: []byte("# the installed daemon\n")}
	before := w.host.Snapshot(append([]string{daemonUnit}, putBack...)...)
	if err := w.run(setup.Options{}); err == nil || !strings.Contains(err.Error(), "the box's daemon stays as it is") {
		t.Fatalf("a box with a daemon gave %v", err)
	}
	if after := w.host.Snapshot(append([]string{daemonUnit}, putBack...)...); after != before || len(w.host.Writes()) != 0 {
		t.Errorf("the box changed: wrote %v", w.host.Writes())
	}

	w = centralUp(t)
	w.noLogin()
	if err := w.run(setup.Options{Trial: true}); err != nil {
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
		w := centralUp(t)
		if err := w.run(setup.Options{Trial: trial}); err != nil {
			t.Fatal(err)
		}
		if w.host.Text(daemonFile) == "" || w.host.Text(daemonUnit) == "" {
			t.Errorf("trial=%v: no daemon file or service", trial)
		}
		var enabled, checked bool
		for _, c := range w.host.Commands() {
			enabled = enabled || (strings.HasPrefix(c, "systemctl enable") && strings.Contains(c, "factory-daemon"))
			checked = checked || strings.Contains(c, " daemon check ")
		}
		if enabled == trial || checked == trial {
			t.Errorf("trial=%v: the daemon was enabled %v, checked %v", trial, enabled, checked)
		}
	}
}

// A product's copy and the daemon's landing clone are made once, as the daemon's user, with the product's deploy key and the bot's identity. A central
// Droplet fails its set-up for a copy it cannot make; a landing clone it cannot make is said and never fatal, as is a tool that cannot be put in the
// cache. A box that has the clones, and a trial box, make none.
func TestTheLandingCloneAndTheToolCacheAreSaidAndNeverFatal(t *testing.T) {
	const copyDir, workDir = "/srv/factory/products/acme/project/copy", "/srv/factory/products/acme/project/work"
	fail := func(dir string) func([]string) (int, string, bool) {
		return func(argv []string) (int, string, bool) {
			clone := contains(argv, "clone") && contains(argv, dir)
			return 1, "no route to host", clone || (contains(argv, "review") && contains(argv, "--version"))
		}
	}
	w := centralUp(t)
	w.host.Answer = fail(workDir)
	if err := w.run(setup.Options{}); err != nil {
		t.Fatal(err)
	}
	said := strings.Join(w.host.Said(), "\n")
	if !strings.Contains(said, "the landing clone "+workDir+" was not made (no route to host)") || !strings.Contains(said, "the pinned tools are not in factory's cache (review: no route to host)") {
		t.Errorf("said %q", said)
	}
	var clone string
	for _, c := range w.host.Commands() {
		if strings.Contains(c, " clone ") && strings.HasSuffix(c, " "+workDir) {
			clone = c
		}
	}
	want := "runuser -u factory -- env HOME=/srv/factory git clone -q -c user.name=example-bot[bot] -c user.email=1+example-bot[bot]@users.noreply.github.com " +
		"-c core.sshCommand=ssh -i /srv/factory/.ssh/repos/acme/project -o IdentitiesOnly=yes -o UserKnownHostsFile=/srv/factory/.ssh/known_hosts -c core.symlinks=false git@github.com:acme/project.git " + workDir
	if clone != want {
		t.Errorf("the clone ran\n%s\nwant\n%s", clone, want)
	}
	w = centralUp(t)
	w.host.Answer = fail(copyDir)
	if err := w.run(setup.Options{}); err == nil || !strings.Contains(err.Error(), "the copy of acme/project was not made: no route to host") {
		t.Errorf("a copy that cannot be made: %v", err)
	}
	for _, trial := range []bool{true, false} {
		w = centralUp(t)
		if !trial {
			w.host.Files[copyDir+"/.git/HEAD"], w.host.Files[workDir+"/.git/HEAD"] = &settest.File{}, &settest.File{}
		}
		if err := w.run(setup.Options{Trial: trial}); err != nil {
			t.Fatal(err)
		}
		for _, c := range w.host.Commands() {
			if strings.Contains(c, " clone ") {
				t.Errorf("trial=%v: %s", trial, c)
			}
		}
	}
}

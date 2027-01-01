package setup_test

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/boxtest"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/setup"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/setup/settest"
	"github.com/efi0ng/efiongs-fomo/internal/jobs"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/progresslog"
)

// centralText is a box file with two products, the first with a map caretaker, and three repositories of the review
// desk: a public one, a private one and a product's own.
func centralText() string {
	text := strings.Replace(boxtest.CentralCaretakerText(), "[secrets]", `[[review.repo]]
name = "acme/private"
config = "review.toml"
template = "docs/prompt.md"
deploy_key = ".ssh/example-private-deploy"

[[review.repo]]
name = "acme/other"
config = "review.toml"
template = "docs/prompt.md"

[secrets]`, 1)
	return strings.Replace(text, "[[review.repo]]", `[[product]]
repo = "acme/other"
box = "example-other"
tag = "tag:example-other"
settings = "box.toml"
log_prefix = "other"
deploy_key = ".ssh/example-other-deploy"

[[review.repo]]`, 1)
}

// centralWorld is a central Droplet of that box file, and the paths its set-up reads as root.
func centralWorld(t *testing.T, text string) *world {
	t.Helper()
	box, err := cibox.CentralBox(text, "central.toml", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w := baseWorld(t, box)
	w.fetch.Programs["map-caretaker"], w.fetch.Programs["map-check"] = []byte("caretaker v1"), []byte("check v1")
	return w
}

// centralUp is a central Droplet after its start, of the shared box file: one product, no caretaker.
func centralUp(t *testing.T) *world {
	t.Helper()
	w := centralWorld(t, boxtest.CentralText)
	w.started(t)
	return w
}

// centralNew is that Droplet with nothing on it.
func centralNew(t *testing.T) *world {
	t.Helper()
	return centralWorld(t, boxtest.CentralText)
}

// started puts on the box what a start puts there after the first set-up: the secrets, the settings, the App's key and the
// pool file with the box's address and the agent's key.
func (w *world) started(t *testing.T) {
	t.Helper()
	template, err := w.box.PoolTemplate()
	if err != nil {
		t.Fatal(err)
	}
	filled := strings.NewReplacer("@TAILNET_IP@", "100.64.0.9", "@TAILNET_NAME@", "100.64.0.9", "@CREDENTIALS_FILE@", "/etc/pod-pool/pool.json", "@AGENT_PUBLIC_KEY@", "ssh-ed25519 AAAAagent").Replace(template)
	for path, text := range map[string]string{
		"/etc/pod-pool/pod-pool.toml": filled, "/srv/factory/github-app.pem": "key\n", "/srv/factory/secrets.env": "APP_CLIENT_ID=id-1\n",
		"/srv/factory/settings.env": "SWEEP_MAP_CARETAKER_DAYS=2\nSWEEP_SUITE_DAYS=3\nSWEEP_SLOW_TESTS_DAYS=0\n",
	} {
		w.host.Files[path] = &settest.File{Data: []byte(text), Mode: 0o600}
	}
}

// reads records what the set-up, which runs as root, reads.
type reads struct {
	*settest.Host
	paths []string
}

func (r *reads) Read(path string) ([]byte, error) {
	r.paths = append(r.paths, path)
	return r.Host.Read(path)
}

// A central Droplet's set-up is the Factory's own: fresh, started, again after a changed box file, and as a trial. Root
// reads nothing of a product's, no scope user or venv is made, each product's copy is cloned by the daemon's user, and
// the daemon's, job service's and pool's files are ones their readers take. The golden pins it all.
func TestACentralSetUpRunsNothingOfAProductAndGivesItsGolden(t *testing.T) {
	w := centralWorld(t, centralText())
	root := &reads{Host: w.host}
	run := func(opt setup.Options) {
		t.Helper()
		opt.Caddy = w.caddy
		if err := setup.Run(w.box, root, w.fetch, w.nats, opt); err != nil {
			t.Fatal(err, w.host.Said())
		}
	}
	run(setup.Options{})
	if _, ok := w.host.Files["/etc/landing/daemons/factory.toml"]; ok {
		t.Error("a box with no App id has a daemon file")
	}
	w.started(t)
	run(setup.Options{})

	file := filepath.Join(t.TempDir(), "factory.toml")
	if err := os.WriteFile(file, []byte(w.host.Text("/etc/landing/daemons/factory.toml")), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := daemon.LoadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if refused := daemon.Refusals([]daemon.File{loaded}); len(refused) != 0 {
		t.Errorf("the daemon would refuse its file: %v", refused)
	}
	h := loaded.Host
	if h.Update.Release != "/srv/factory/app" || len(h.Projects) != 2 || h.Projects[0].Checkout != "/srv/factory/products/acme/project/copy" ||
		len(h.Projects[0].Schedule) != 1 || len(h.Projects[1].Schedule) != 0 || h.Projects[1].LogPrefix != "other" ||
		!maps.Equal(h.Projects[1].Periods, map[string]int{"SWEEP_SUITE_DAYS": 3, "SWEEP_SLOW_TESTS_DAYS": 0}) {
		t.Errorf("the daemon file: %+v %+v %+v", h.Update, h.Projects, h.Reviews)
	}
	// The desk reads each repository with its own key, a public one with none, and no product's key is handed to all.
	var keys []string
	for _, r := range h.Reviews.Repos {
		keys = append(keys, r.Name+" "+r.DeployKeyFile)
		if (r.DeployKeyFile == "") != (r.SSHCommand == "") || (r.DeployKeyFile != "" && !strings.HasPrefix(r.SSHCommand, "ssh -i "+r.DeployKeyFile+" ")) {
			t.Errorf("%s: ssh command %q for key %q", r.Name, r.SSHCommand, r.DeployKeyFile)
		}
	}
	if want := []string{"acme/factory ", "acme/private /srv/factory/.ssh/repos/acme/private", "acme/other /srv/factory/.ssh/repos/acme/other"}; !slices.Equal(keys, want) {
		t.Errorf("the review repositories and keys: %q", keys)
	}
	// The plan's progress log link comes from the box's own settings, not from a factory.toml of the Factory's folder.
	progressFile := filepath.Join(t.TempDir(), "progress.toml")
	if err := os.WriteFile(progressFile, []byte(w.host.Text(cibox.CentralProgressFile)), 0o600); err != nil {
		t.Fatal(err)
	}
	progress, err := progresslog.LoadSettings(progressFile)
	if err != nil || filepath.Base(progress.Write) != "cistore.toml" || progress.Folder != "ci-logs" ||
		!slices.Equal(h.Reviews.Progress[1:], []string{"progress", "link", "--config", cibox.CentralProgressFile, "--secrets-file", "/srv/factory/secrets.env"}) {
		t.Errorf("the progress command %q, its settings %+v, %v", h.Reviews.Progress, progress, err)
	}
	jobsFile := filepath.Join(t.TempDir(), "job-runner.toml")
	if err := os.WriteFile(jobsFile, []byte(w.host.Text("/srv/factory/.config/efiongs-fomo-ci/job-runner.toml")), 0o600); err != nil {
		t.Fatal(err)
	}
	kinds, err := jobs.LoadConfig(jobsFile)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := kinds.Kinds["map-caretaker-example-product"]; !ok || len(kinds.Kinds) != 2 {
		t.Errorf("the job service's kinds: %v", kinds.Kinds)
	}
	if command := kinds.Kinds["review"].Command; slices.Contains(command, "--deploy-key-file") {
		t.Errorf("the review job is handed one key for every repository: %v", command)
	}

	for _, command := range w.host.Commands() {
		if strings.Contains(command, "git clone") && !strings.HasPrefix(command, "runuser -u factory -- ") {
			t.Errorf("a clone that is not the daemon user's: %s", command)
		}
		for _, never := range []string{"venv", "pip ", "python", "provision.sh", "scope"} {
			if strings.Contains(command, never) {
				t.Errorf("a central set-up ran %q: %s", never, command)
			}
		}
	}
	if slices.ContainsFunc(root.paths, func(p string) bool { return strings.HasPrefix(p, "/srv/factory/products/") }) {
		t.Errorf("root read a product's file: %v", root.paths)
	}

	// A box push raised a price: the self-update's set-up gives the pool file it, keeping the box's own address and key.
	changed := centralWorld(t, strings.Replace(centralText(), "max_price_per_hour = 1.10", "max_price_per_hour = 1.50", 1))
	w.box = changed.box
	run(setup.Options{})
	if got := w.host.Text("/etc/pod-pool/pod-pool.toml"); !strings.Contains(got, "max_price_per_hour = 1.5\n") || !strings.Contains(got, `url = "nats://100.64.0.9:4222"`) || !strings.Contains(got, "ssh-ed25519 AAAAagent") {
		t.Errorf("the refreshed pool file:\n%s", got)
	}

	trial := centralWorld(t, centralText())
	trial.host.Files["/root/ci-box-trial"] = &settest.File{Data: []byte("a trial's program"), Mode: 0o755}
	if err := trial.run(setup.Options{Trial: true}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(trial.host.Commands(), "\n"), "git clone") {
		t.Error("a trial box, which has no deploy key, clones")
	}
	// The fake says the trial's own program is there: the service runs it, not the release's, which may not provision yet.
	if unit := trial.host.Text("/etc/systemd/system/factory-provision.service"); !strings.Contains(unit, "ExecStart=/root/ci-box-trial provision --trial\n") {
		t.Errorf("the trial's provisioning service:\n%s", unit)
	}

	got := "### a fresh box, started, then updated\n" + w.dump() + "### trial box\n" + trial.dump()
	golden := filepath.Join("testdata", "setup-golden-central.txt")
	if out := os.Getenv("SETUP_GOLDEN_WRITE"); out != "" {
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Fatalf("the set-up differs from the golden %s; first difference:\n%s", golden, firstDifference(string(want), got))
	}

	// A set-up that fails after it rebuilt the pool file leaves the pool the file it had.
	w.box = centralWorld(t, strings.Replace(centralText(), "max_price_per_hour = 1.10", "max_price_per_hour = 1.70", 1)).box
	before := w.host.Text("/etc/pod-pool/pod-pool.toml")
	w.host.Answer = func(argv []string) (int, string, bool) {
		if strings.Contains(strings.Join(argv, " "), "daemon check") {
			return 1, "refused", true
		}
		return 0, "", false
	}
	if err := w.run(setup.Options{}); err == nil || w.host.Text("/etc/pod-pool/pod-pool.toml") != before {
		t.Errorf("after a failed set-up (%v) the pool file is:\n%s", err, w.host.Text("/etc/pod-pool/pod-pool.toml"))
	}
}

// The daemon file gives each review repository its own model key, else the shared one, else none; a product's repository
// may name its own.
func TestACentralDaemonFileNamesEachReviewRepositorysModelKey(t *testing.T) {
	keyed := strings.NewReplacer(
		"[[product]]\nrepo = \"acme/other\"", "[review]\nmodel_key_secret = \"SHARED_MODEL_KEY\"\n\n[[product]]\nrepo = \"acme/other\"",
		"name = \"acme/other\"\n", "name = \"acme/other\"\nmodel_key_secret = \"OTHER_MODEL_KEY\"\n",
		`box = ["APP_CLIENT_ID", `, `box = ["APP_CLIENT_ID", "SHARED_MODEL_KEY", "OTHER_MODEL_KEY", `,
	).Replace(centralText())
	for name, c := range map[string]struct {
		text string
		want []string
	}{
		"shared and own": {keyed, []string{"acme/factory SHARED_MODEL_KEY", "acme/private SHARED_MODEL_KEY", "acme/other OTHER_MODEL_KEY"}},
		"neither":        {centralText(), []string{"acme/factory ", "acme/private ", "acme/other "}},
	} {
		w := centralWorld(t, c.text)
		w.started(t)
		if err := w.run(setup.Options{}); err != nil {
			t.Fatal(err, w.host.Said())
		}
		file := filepath.Join(t.TempDir(), "factory.toml")
		if err := os.WriteFile(file, []byte(w.host.Text("/etc/landing/daemons/factory.toml")), 0o600); err != nil {
			t.Fatal(err)
		}
		loaded, err := daemon.LoadFile(file)
		if err != nil {
			t.Fatal(name, ": ", err)
		}
		var got []string
		for _, r := range loaded.Host.Reviews.Repos {
			got = append(got, r.Name+" "+r.ModelKeySecret)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: the review repositories and model keys: %q", name, got)
		}
	}
}

// The App's key is the daemon user's alone, and a box that has its daemon fails its set-up without it, naming it.
func TestACentralSetUpWithoutTheAppKeyFailsAndNamesIt(t *testing.T) {
	w := centralWorld(t, centralText())
	set := func() error { return setup.Run(w.box, w.host, w.fetch, w.nats, setup.Options{Caddy: w.caddy}) }
	if err := set(); err != nil {
		t.Fatal(err)
	}
	w.started(t)
	if err := set(); err != nil {
		t.Fatal(err, w.host.Said())
	}
	for _, want := range []string{"chown factory:factory /srv/factory/github-app.pem", "chmod 0600 /srv/factory/github-app.pem"} {
		if !slices.Contains(w.host.Commands(), want) {
			t.Errorf("the set-up lacks %q", want)
		}
	}
	delete(w.host.Files, "/srv/factory/github-app.pem")
	if err := set(); err == nil || !strings.Contains(err.Error(), "App key /srv/factory/github-app.pem") {
		t.Errorf("a missing App key: %v", err)
	}
}

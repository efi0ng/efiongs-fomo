package setup_test

import (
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
	"github.com/efi0ng/efiongs-fomo/internal/landing/boxjob"
)

const productNote = `repo = "acme/project"
box = "example-product"
settings = "tools/box/product.toml"
branch = "main"
broker = "nats://100.64.0.5:4222"
deploy_key = "/srv/box/.ssh/deploy"
deploy_key_proof = "/etc/box-deploy.sha256"
`

// productBoxWorld is a product box as its start leaves it before the set-up: its note and its product's clone.
func productBoxWorld(t *testing.T) *world {
	t.Helper()
	w := centralNew(t)
	for path, text := range map[string]string{
		cibox.ProductCopy:                            productNote,
		cibox.ProductDir + "/factory.toml":           boxtest.ProductFactoryToml,
		cibox.ProductDir + "/tools/box/product.toml": boxtest.ProductSettings,
		"/srv/box/.ssh/deploy":                       "key\n",
	} {
		w.host.Files[path] = &settest.File{Data: []byte(text), Mode: 0o600}
	}
	box, err := cibox.OpenProductBox(w.host.Read)
	if err != nil {
		t.Fatal(err)
	}
	w.box = box
	return w
}

// A product box's set-up makes the job service with the kinds that run its product's code, the scope user and the
// timers, and no daemon, broker, pool, log store, pages or needs-you. It takes no key of theirs.
func TestAProductBoxSetUpMakesItsJobsAndNoServiceOfTheCentralDroplets(t *testing.T) {
	w := productBoxWorld(t)
	if err := setup.RunProduct(w.box, w.host, w.fetch, setup.Options{}); err != nil {
		t.Fatal(err, w.host.Said())
	}
	var units []string
	for path := range w.host.Files {
		if name, ok := strings.CutPrefix(path, "/etc/systemd/system/"); ok {
			units = append(units, name)
		}
	}
	slices.Sort(units)
	want := []string{"factory-jobs.service", "factory-memory.service", "factory-memory.timer", "factory-provision.service", "factory-update.service", "factory-update.timer"}
	if !slices.Equal(units, want) {
		t.Errorf("units %v", units)
	}

	file := filepath.Join(t.TempDir(), "job-runner.toml")
	if err := os.WriteFile(file, []byte(w.host.Text("/srv/factory/.config/efiongs-fomo-ci/job-runner.toml")), 0o600); err != nil {
		t.Fatal(err)
	}
	config, err := jobs.LoadConfig(file)
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for name, k := range config.Kinds {
		kinds = append(kinds, name)
		if k.Dir != cibox.ProductDir {
			t.Errorf("%s runs in %s, not the product's clone", name, k.Dir)
		}
	}
	slices.Sort(kinds)
	if !slices.Equal(kinds, []string{"box-update-example-product", "check-downloads-example-product", "full-suite-example-product", "pr-test-example-product"}) || config.Broker.URL != "nats://100.64.0.5:4222" || config.Box != "example-product" {
		t.Errorf("kinds %v at %s for box %q", kinds, config.Broker.URL, config.Box)
	}
	// The test takes the central daemon's request as arguments, and knows from the box's job file and Factory folder that it
	// is on a product box; the other jobs know it too.
	test := config.Kinds["pr-test-example-product"]
	onBox := " --box-jobs /srv/factory/.config/efiongs-fomo-ci/job-runner.toml --factory /srv/factory/app"
	if line := strings.Join(test.Command, " "); !strings.HasPrefix(line, "/usr/local/bin/landing test --dir /srv/factory --target main ") || !strings.HasSuffix(line, onBox) || !slices.Equal(test.ArgsMatch, boxjob.ArgsMatch) {
		t.Errorf("the test's command %v, args_match %v", test.Command, test.ArgsMatch)
	}
	if line := strings.Join(config.Kinds["full-suite-example-product"].Command, " "); !strings.HasSuffix(line, onBox) {
		t.Errorf("the suite's command %v", line)
	}
	for _, name := range []string{"full-suite-example-product", "check-downloads-example-product"} {
		if got := config.Kinds[name].ArgsMatch; !slices.Equal(got, boxjob.ScheduledArgsMatch) {
			t.Errorf("%s takes %v, not the central daemon's request", name, got)
		}
	}
	if check := config.Kinds["check-downloads-example-product"].Command; strings.Join(check, " ") != "/usr/local/bin/landing scheduled-check downloads --dir /srv/factory --target main"+
		" --box-jobs /srv/factory/.config/efiongs-fomo-ci/job-runner.toml --factory /srv/factory/app --cistore /usr/local/bin/cistore"+
		" --cistore-config /etc/pod-pool/cistore.toml --cistore-secrets /srv/factory/secrets.env" {
		t.Errorf("the check's command %v", check)
	}
	// The central daemon's ask takes no argument, and runs exactly what the sudo rule allows.
	update := config.Kinds["box-update-example-product"]
	allowed, ran := strings.CutPrefix(strings.Join(update.Command, " "), "sudo -n ")
	if !ran || !strings.Contains(w.host.Text(sudoers), "factory ALL=(root) NOPASSWD: "+allowed+"\n") || len(update.Args)+len(update.ArgsMatch) != 0 || update.TimeLimitSeconds != 60 {
		t.Errorf("the update's kind %+v", update)
	}
	if timer := w.host.Text("/etc/systemd/system/factory-update.timer"); !strings.Contains(timer, "OnBootSec=300\nOnUnitActiveSec=1200\n") {
		t.Errorf("the self-update's timer:\n%s", timer)
	}
	for _, program := range []string{"nats-server", "pod-pool", "needs-you", "review", "map-caretaker"} {
		if _, there := w.host.Files["/usr/local/bin/"+program]; there {
			t.Errorf("a product box was given %s", program)
		}
	}
	commands := strings.Join(w.host.Commands(), "\n")
	for _, never := range []string{"git clone", "systemctl enable factory-daemon", "useradd --system --home-dir  "} {
		if strings.Contains(commands, never) {
			t.Errorf("a product box's set-up ran %q", never)
		}
	}
	if !strings.Contains(commands, "useradd --system --home-dir /var/lib/factory-scope") {
		t.Errorf("no scope user:\n%s", commands)
	}
	unit := w.host.Text("/etc/systemd/system/factory-provision.service")
	if !strings.Contains(unit, "ExecStartPre=-/usr/bin/systemctl stop factory-jobs.service\nExecStart=/srv/factory/app/.fomo-bin/fomo ci-box provision\nExecStopPost=-/usr/bin/systemctl start --no-block factory-jobs.service\n") {
		t.Errorf("the provisioning service:\n%s", unit)
	}
}

// A product box's provisioning brings the clone to its branch's tip as the daemon's user, runs the product's own script
// as root from the clone, then the release's set-up, and places no release itself, so one put back stays. A script that
// fails stops it there.
func TestProductProvisioningRunsTheProductsScriptThenTheReleasesSetUp(t *testing.T) {
	w := productBoxWorld(t)
	w.host.Users["factory"] = true
	failing := false
	w.host.Answer = func(argv []string) (int, string, bool) {
		switch {
		case strings.HasPrefix(strings.Join(argv, " "), "test -x"):
			return 1, "", true
		case slices.Contains(argv, "bash") && failing:
			return 1, "no such package", true
		}
		return 0, "", false
	}
	provision := func() (bool, string) {
		t.Helper()
		before := len(w.host.Commands())
		ok, err := setup.ProvisionProduct(w.host, "/root/ci-box-trial", false)
		if err != nil {
			t.Fatal(err)
		}
		return ok, strings.Join(w.host.Commands()[before:], "\n")
	}
	ok, ran := provision()
	script := "env -C /srv/factory/product bash /srv/factory/product/tools/box/provision.sh --target main"
	want := "runuser -u factory -- env HOME=/srv/factory git -C /srv/factory/product fetch -q origin main\n" +
		"runuser -u factory -- env HOME=/srv/factory git -C /srv/factory/product checkout -q -f --detach FETCH_HEAD\n" +
		script + "\ntest -x /root/ci-box-trial\n/srv/factory/app/.fomo-bin/fomo ci-box set-up"
	if !ok || !strings.HasSuffix(ran, want) || strings.Contains(ran, "fomo-agents install") {
		t.Errorf("ok %v, ran\n%s", ok, ran)
	}
	failing = true
	if ok, ran := provision(); ok || !strings.HasSuffix(ran, script) || !slices.Contains(w.host.Said(), "no such package") {
		t.Errorf("a failing script: ok %v, said %v, ran\n%s", ok, w.host.Said(), ran)
	}
}

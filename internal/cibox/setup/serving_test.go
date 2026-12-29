package setup_test

import (
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/setup"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/setup/settest"
)

// A trial with the serving mark is set up as the live box is: the central Droplet enables and checks its daemon and
// makes its products' copies, and a product box follows its clone and keeps itself on the release. Its pool keeps the
// trial's settings.
func TestASetUpOfAServingTrialRunsWhatTheLiveBoxDoes(t *testing.T) {
	mark := &settest.File{Data: []byte("serves\n"), Mode: 0o644}
	central := centralWorld(t, centralText())
	central.started(t)
	central.host.Files[cibox.ServingMark] = mark
	pool := central.host.Text("/etc/pod-pool/pod-pool.toml")
	if err := central.run(setup.Options{Trial: true}); err != nil {
		t.Fatal(err, central.host.Said())
	}
	ran := strings.Join(central.host.Commands(), "\n")
	for _, want := range []string{"git clone", "daemon check --file /etc/landing/daemons/factory.toml --project acme/project"} {
		if !strings.Contains(ran, want) {
			t.Errorf("a serving trial did not run %q:\n%s", want, ran)
		}
	}
	if !enabled(central.host, "factory-daemon") || central.host.Text("/etc/pod-pool/pod-pool.toml") != pool {
		t.Errorf("the daemon enabled: %v; the pool file:\n%s", enabled(central.host, "factory-daemon"), central.host.Text("/etc/pod-pool/pod-pool.toml"))
	}

	box := productBoxWorld(t)
	box.host.Users["factory"] = true
	box.host.Files[cibox.ServingMark] = mark
	box.host.Answer = func(argv []string) (int, string, bool) {
		return 1, "", strings.HasPrefix(strings.Join(argv, " "), "test -x")
	}
	if ok, err := setup.ProvisionProduct(box.host, "/root/ci-box-trial", true); err != nil || !ok {
		t.Fatal(ok, err, box.host.Said())
	}
	ran = strings.Join(box.host.Commands(), "\n")
	if !strings.Contains(ran, "git -C /srv/factory/product fetch -q origin main") || !strings.Contains(ran, "provision.sh --target main\n") {
		t.Errorf("a serving product box's provisioning:\n%s", ran)
	}
	if err := setup.RunProduct(box.box, box.host, box.fetch, setup.Options{Trial: true}); err != nil {
		t.Fatal(err, box.host.Said())
	}
	if !enabled(box.host, "factory-update.timer") {
		t.Errorf("a serving product box does not update itself:\n%s", strings.Join(box.host.Commands(), "\n"))
	}

	plain := productBoxWorld(t)
	if err := setup.RunProduct(plain.box, plain.host, plain.fetch, setup.Options{Trial: true}); err != nil {
		t.Fatal(err, plain.host.Said())
	}
	if jobs := plain.host.Text("/srv/factory/.config/efiongs-fomo-ci/job-runner.toml"); !strings.Contains(jobs, "[kinds.pr-test-example-product]") || strings.Contains(jobs, "box-update") {
		t.Errorf("a plain trial box can be asked to update:\n%s", jobs)
	}
	if sudo := plain.host.Text(plain.box.Users.Sudoers); !strings.Contains(sudo, "factory-provision.service") || strings.Contains(sudo, "factory-update.service") {
		t.Errorf("a plain trial box's sudo rules:\n%s", sudo)
	}
}

// enabled is whether a `systemctl enable` named the unit.
func enabled(h *settest.Host, unit string) bool {
	for _, c := range h.Commands() {
		if rest, ok := strings.CutPrefix(c, "systemctl enable "); ok && strings.Contains(" "+rest+" ", " "+unit+" ") {
			return true
		}
	}
	return false
}

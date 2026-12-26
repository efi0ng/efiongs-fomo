package setup_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox/setup"
)

// Provisioning a central Droplet installs the packages only when one is missing, places the Factory's release by root on a
// fresh box and by the daemon's user once it exists, then runs that release's set-up, a trial's own program when one is
// there, and gives the set-up's own answer with what it said.
func TestProvisionPlacesTheReleaseAsTheDaemonsUserOnceItExists(t *testing.T) {
	const install = "/srv/factory/app/.fomo-bin/fomo fomo-agents install /srv/factory/app"
	w := centralWorld(t, centralText())
	failing, packages, trial := false, false, false
	w.host.Answer = func(argv []string) (int, string, bool) {
		switch line := strings.Join(argv, " "); {
		case strings.HasPrefix(line, "dpkg -s"):
			return map[bool]int{true: 0, false: 1}[packages], "", true
		case strings.HasPrefix(line, "test -x"):
			return map[bool]int{true: 0, false: 1}[trial], "", true
		case slices.Contains(argv, "set-up") && failing:
			return 1, "provision failed: the daemon's check refused it\n", true
		case slices.Contains(argv, "set-up"):
			return 0, "provision ok\n", true
		}
		return 0, "", false
	}
	provision := func(isTrial bool) (bool, []string, []string) {
		t.Helper()
		before, said := len(w.host.Commands()), len(w.host.Said())
		ok, err := setup.Provision(w.box, w.host, "/root/ci-box-trial", isTrial)
		if err != nil {
			t.Fatal(err)
		}
		return ok, w.host.Commands()[before:], w.host.Said()[said:]
	}

	ok, ran, said := provision(false)
	want := []string{"dpkg -s git openssh-client sudo", "env DEBIAN_FRONTEND=noninteractive apt-get update -qq",
		"env DEBIAN_FRONTEND=noninteractive apt-get install -y -qq --no-install-recommends git openssh-client sudo", "id factory",
		"env HOME=/srv/factory " + install, "test -x /root/ci-box-trial", "/srv/factory/app/.fomo-bin/fomo ci-box set-up"}
	if !ok || !slices.Equal(ran, want) || !slices.Equal(said, []string{"provision ok"}) {
		t.Errorf("a fresh box: ok %v, said %v, ran\n%s", ok, said, strings.Join(ran, "\n"))
	}
	if w.host.Text("/srv/factory/app/factory.toml") == "" {
		t.Error("the Factory's folder has no factory.toml for the install")
	}

	w.host.Users["factory"], packages, trial, failing = true, true, true, true
	ok, ran, said = provision(true)
	want = []string{"dpkg -s git openssh-client sudo", "id factory", "runuser -u factory -- env HOME=/srv/factory " + install,
		"test -x /root/ci-box-trial", "/root/ci-box-trial set-up --trial"}
	if ok || !slices.Equal(ran, want) || !slices.Equal(said, []string{"provision failed: the daemon's check refused it"}) {
		t.Errorf("a box in use, a failing trial set-up: ok %v, said %v, ran\n%s", ok, said, strings.Join(ran, "\n"))
	}
}

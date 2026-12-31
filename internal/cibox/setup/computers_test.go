package setup_test

import (
	"crypto/sha256"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/brokerconf"
	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/boxtest"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/setup"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/setup/settest"
	"github.com/efi0ng/efiongs-fomo/internal/computers"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
)

const brokerConf = "/etc/pod-pool/nats-server.conf"

// twoComputers is a list of two computers with keys of their own.
func twoComputers(t *testing.T) computers.List {
	t.Helper()
	var list computers.List
	for _, name := range []string{"one", "two"} {
		c, err := computers.MakeKeys(t.TempDir(), name)
		if err != nil {
			t.Fatal(err)
		}
		list = append(list, c)
	}
	return list
}

// running is a started central Droplet with a broker config of its own and a landing daemon that ends when asked.
func running(t *testing.T) (w *world, secrets []string, stop string) {
	t.Helper()
	w = centralNew(t)
	w.started(t)
	dir := t.TempDir()
	if err := brokerconf.Write(dir, pool.Broker{Listen: "100.64.0.9:4222", StoreDir: "/var/lib/nats/js"}, nil, "example-product"); err != nil {
		t.Fatal(err)
	}
	conf, err := os.ReadFile(filepath.Join(dir, brokerconf.ConfigFile))
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range regexp.MustCompile(`password: "([0-9a-f]+)"`).FindAllStringSubmatch(string(conf), -1) {
		secrets = append(secrets, m[1])
	}
	w.host.Files[brokerConf] = &settest.File{Data: conf, Owner: "factory", Group: w.box.Users.Broker, Mode: 0o640}
	w.host.Files[poolFile].Owner, w.host.Files[poolFile].Group, w.host.Files[poolFile].Mode = "factory", "factory", 0o640
	unit := "/etc/systemd/system/" + w.box.Services.Daemon + ".service"
	stop = w.box.Folders.Daemon + "/daemon.stop"
	w.host.Files[unit] = &settest.File{Data: []byte("unit")}
	daemon := w.box.Services.Daemon + ".service"
	w.host.Answer = func(argv []string) (int, string, bool) {
		// The daemon ends once its stop file is there, and runs again once started.
		if strings.Join(argv[1:], " ") == "is-active --quiet "+daemon && w.host.Files[stop] != nil {
			return 3, "", true
		}
		return 0, "", false
	}
	return w, secrets, stop
}

// Claim: a list the running box takes, or fails to take at any step, ends with the broker and the landing daemon
// started; a failure leaves the old files; no password is said.
func TestAListThatFailsAtAnyStepLeavesTheOldConfigAndARunningDaemon(t *testing.T) {
	list := twoComputers(t)
	text, err := list.Text()
	if err != nil {
		t.Fatal(err)
	}
	steps := 0
	for failAt := 0; failAt <= steps; failAt++ {
		w, secrets, stop := running(t)
		files := []string{brokerConf, poolFile, cibox.ComputersCopy}
		before := w.host.Snapshot(files...)
		if err := setup.HoldDaemon(w.box, w.host); err != nil || w.host.Text(stop) == "" {
			t.Fatalf("hold: %v", err)
		}
		w.host.Events, w.host.FailAt, w.host.Counting = nil, failAt, true
		err := setup.ApplyComputers(w.box, w.host, []byte(text))
		if failAt == 0 {
			steps = w.host.Counted
			if err != nil {
				t.Fatal(err, w.host.Said())
			}
		}
		commands := strings.Join(w.host.Commands(), "\n")
		started := strings.Contains(commands, "systemctl start "+w.box.Services.Daemon+".service") && w.host.Files[stop] == nil
		said := strings.Join(w.host.Said(), "\n")
		if err != nil {
			said += "\n" + err.Error()
		}
		if !started && (err == nil || !strings.Contains(err.Error(), "NOT running")) {
			t.Errorf("step %d: the daemon was left stopped, and nothing says so: %v", failAt, err)
		}
		conf := w.host.Text(brokerConf)
		switch after := w.host.Snapshot(files...); {
		case err == nil || strings.HasPrefix(err.Error(), "the landing daemon is NOT running") || strings.Contains(err.Error(), "another stop"):
			if failAt == 0 && (!strings.Contains(conf, list[0].Agent) || !strings.Contains(conf, list[1].Driver)) {
				t.Error("the config does not hold the listed keys")
			}
		case sha256.Sum256([]byte(after)) != sha256.Sum256([]byte(before)):
			t.Errorf("step %d failed (%v) and did not leave the old files", failAt, err)
		}
		for _, p := range []string{brokerConf, poolFile} {
			if f := w.host.Files[p]; f == nil || f.Mode != 0o640 || f.Owner != "factory" {
				t.Errorf("step %d: %s has lost its owner or mode: %+v", failAt, p, f)
			}
		}
		for _, secret := range secrets {
			if strings.Contains(said, secret) {
				t.Fatalf("step %d: a password was said", failAt)
			}
		}
		if err == nil && !strings.Contains(commands, "systemctl restart "+w.box.Services.Broker) {
			t.Errorf("step %d: the broker was not restarted", failAt)
		}
	}
	if steps < 10 {
		t.Fatalf("only %d steps were failed", steps)
	}

	w, _, _ := running(t)
	before := w.host.Snapshot(brokerConf, poolFile)
	if err := setup.ApplyComputers(w.box, w.host, []byte("")); err == nil || w.host.Snapshot(brokerConf, poolFile) != before {
		t.Errorf("an empty list: %v", err)
	}
}

// Claim: the set-up that follows keeps the ssh keys of the listed computers on the pods, beside the shared one.
func TestTheNextSetUpKeepsTheComputersSSHKeys(t *testing.T) {
	list := twoComputers(t)
	text, err := list.Text()
	if err != nil {
		t.Fatal(err)
	}
	w := centralWorld(t, boxtest.CentralText)
	w.started(t)
	w.host.Files[cibox.ComputersCopy] = &settest.File{Data: []byte(text), Mode: 0o600}
	for range 2 {
		if err := w.run(setup.Options{}); err != nil {
			t.Fatal(err, w.host.Said())
		}
	}
	for _, key := range append([]string{"ssh-ed25519 AAAAagent"}, list.SSHKeys()...) {
		if !strings.Contains(w.host.Text(poolFile), key) {
			t.Errorf("the pool file lacks %s:\n%s", key, w.host.Text(poolFile))
		}
	}
}

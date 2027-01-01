package setup_test

import (
	"crypto/sha256"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/nats-io/nats.go"

	"github.com/efi0ng/efiongs-fomo/internal/brokerconf"
	"github.com/efi0ng/efiongs-fomo/internal/brokerlogin"
	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/boxtest"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/setup"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/setup/settest"
	"github.com/efi0ng/efiongs-fomo/internal/computers"
	landingfile "github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
	"github.com/efi0ng/efiongs-fomo/internal/pool/pooltest"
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
	for _, m := range regexp.MustCompile(`(?m)^# login \S+ (\S+)$`).FindAllStringSubmatch(string(conf), -1) {
		secrets = append(secrets, m[1])
	}
	w.host.Files[brokerConf] = &settest.File{Data: conf, Owner: "factory", Group: w.box.Users.Broker, Mode: 0o640}
	own, err := os.ReadFile(filepath.Join(dir, brokerconf.IdleCred))
	if err != nil {
		t.Fatal(err)
	}
	w.host.Files["/etc/pod-pool/"+brokerconf.IdleCred] = &settest.File{Data: own, Mode: 0o600}
	var idle brokerlogin.Credentials // the one seed the set-up reads
	if err := json.Unmarshal(own, &idle); err != nil || idle.Seed == "" {
		t.Fatal("the idle login has no seed", err)
	}
	secrets = append(secrets, idle.Seed)
	w.host.Files[poolFile].Owner, w.host.Files[poolFile].Group, w.host.Files[poolFile].Mode = "factory", "factory", 0o640
	unit := "/etc/systemd/system/" + w.box.Services.Daemon + ".service"
	stop = w.box.Folders.Daemon + "/daemon.stop"
	w.host.Files[unit] = &settest.File{Data: []byte("unit")}
	daemon := w.box.Services.Daemon + ".service"
	w.host.Answer = func(argv []string) (int, string, bool) {
		if argv[0] == "runuser" {
			return 0, `{"ok":true,"jobs":[]}`, true
		}
		// The daemon ends once its stop file is there, and runs again once started.
		if strings.Join(argv[1:], " ") == "is-active --quiet "+daemon && w.host.Files[stop] != nil {
			return 3, "", true
		}
		return 0, "", false
	}
	return w, secrets, stop
}

// sent is a list as a push sends it to a box that has had.
func sent(t *testing.T, list computers.List, had string) setup.Sent {
	t.Helper()
	text, err := list.Text()
	if err != nil {
		t.Fatal(err)
	}
	return setup.Sent{Text: []byte(text), Sum: cibox.Digest([]byte(text)), Had: cibox.Digest([]byte(had))}
}

// idlePool is a pool with these pods, or none.
func idlePool(pods ...pool.PodView) setup.PodLister {
	return func(string, brokerlogin.Login) (pool.ListReply, error) { return pool.ListReply{Pods: pods}, nil }
}

// Claim: a list the running box takes, or fails to take at any step, ends with the broker and the landing daemon
// started; a failure leaves the old files, with the owner and mode they had; no login of the config is said.
func TestAListThatFailsAtAnyStepLeavesTheOldConfigAndARunningDaemon(t *testing.T) {
	list := twoComputers(t)
	steps := 0
	for failAt := 0; failAt <= steps; failAt++ {
		w, secrets, stop := running(t)
		// Somebody's own owner and mode stay theirs.
		w.host.Files[brokerConf].Owner, w.host.Files[brokerConf].Mode = "root", 0o440
		files := []string{brokerConf, poolFile, cibox.ComputersCopy}
		before := w.host.Snapshot(files...)
		w.host.Events, w.host.FailAt, w.host.Counting = nil, failAt, true
		err := setup.ApplyComputers(w.box, w.host, sent(t, list, ""), idlePool())
		if failAt == 0 {
			steps = w.host.Counted
			if err != nil {
				t.Fatal(err, w.host.Said())
			}
		}
		commands := strings.Join(w.host.Commands(), "\n")
		said := strings.Join(w.host.Said(), "\n")
		if err != nil {
			said += "\n" + err.Error()
		}
		if w.host.Files[stop] != nil && (err == nil || !strings.Contains(err.Error(), "NOT running")) {
			t.Errorf("step %d: the daemon was left stopped, and nothing says so: %v", failAt, err)
		}
		conf := w.host.Text(brokerConf)
		switch after := w.host.Snapshot(files...); {
		case err == nil:
			if !strings.Contains(conf, list[0].Agent) || !strings.Contains(conf, list[1].Driver) {
				t.Errorf("step %d: the config does not hold the listed keys", failAt)
			}
		case sha256.Sum256([]byte(after)) != sha256.Sum256([]byte(before)):
			t.Errorf("step %d failed (%v) and did not leave the old files", failAt, err)
		}
		if f := w.host.Files[brokerConf]; f.Owner != "root" || f.Mode != 0o440 {
			t.Errorf("step %d: the broker's config has lost its owner or mode: %s %#o", failAt, f.Owner, f.Mode)
		}
		for _, secret := range secrets {
			if strings.Contains(said, secret) {
				t.Fatalf("step %d: a login of the broker's config was said", failAt)
			}
		}
		if err == nil && !strings.Contains(commands, "systemctl restart "+w.box.Services.Broker) {
			t.Errorf("step %d: the broker was not restarted", failAt)
		}
	}
	if steps < 10 {
		t.Fatalf("only %d steps were failed", steps)
	}

	// A daemon that never starts on the new config gets the old one back.
	w, _, _ := running(t)
	before := w.host.Snapshot(brokerConf, poolFile)
	answer := w.host.Answer
	w.host.Answer = func(argv []string) (int, string, bool) {
		if strings.Join(argv[1:], " ") == "start "+w.box.Services.Daemon+".service" && w.host.Text(brokerConf) != "" && strings.Contains(w.host.Text(brokerConf), list[0].Agent) {
			return 1, "", true
		}
		return answer(argv)
	}
	err := setup.ApplyComputers(w.box, w.host, sent(t, list, ""), idlePool())
	if err == nil || !strings.Contains(err.Error(), "NOT taken") || !strings.Contains(err.Error(), "the landing daemon runs") || w.host.Snapshot(brokerConf, poolFile) != before {
		t.Errorf("a daemon that does not start with the list: %v", err)
	}

	// Refused before anything changes: a list that is empty, cut short or meant for another, and a box with a job.
	cut := sent(t, list, "")
	cut.Text = cut.Text[:len(cut.Text)*2/3]
	for name, c := range map[string]struct {
		sent setup.Sent
		pods setup.PodLister
		note bool
		want string
	}{
		"an empty list":       {sent: sent(t, nil, ""), want: "names no computer"},
		"a list cut short":    {sent: cut, want: "did not arrive whole"},
		"another push's list": {sent: sent(t, list, "another"), want: "no longer the one the push read"},
		"a review on a pod":   {sent: sent(t, list, ""), pods: idlePool(pool.PodView{Name: "r", Leased: &pool.Leased{}}), want: "the pod r runs a job"},
		"a landing":           {sent: sent(t, list, ""), note: true, want: "a landing is under way"},
	} {
		w, _, _ := running(t)
		if c.note {
			w.host.Files[w.box.ProductFolders(w.box.Central.Products[0]).Queue+"/"+landingfile.RequestName] = &settest.File{Data: []byte("{}")}
		}
		if c.pods == nil {
			c.pods = idlePool()
		}
		before := w.host.Snapshot(brokerConf, poolFile)
		w.host.Events = nil
		err := setup.ApplyComputers(w.box, w.host, c.sent, c.pods)
		if err == nil || !strings.Contains(err.Error(), c.want) || w.host.Snapshot(brokerConf, poolFile) != before ||
			strings.Contains(strings.Join(w.host.Commands(), "\n"), "restart") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Claim: a service that ends while the broker is not ready yet, and comes back, costs neither the list nor the putting
// back of the old files; one that never stays up has them put back. The landing daemon is started last either way, and
// also when the old files' services do not settle.
func TestAListWaitsForAServiceThatComesBackAfterTheBroker(t *testing.T) {
	list := twoComputers(t)
	const never = 1 << 20
	for name, c := range map[string]struct {
		newDown, oldDown int  // looks at the pool after a broker's restart that find it down, with the new files and the old
		daemonFails      bool // the landing daemon does not start with the new files
		want             string
	}{
		"comes back":                       {newDown: 3},
		"never stays up":                   {newDown: never, oldDown: 3, want: "in time; the old files are back"},
		"the old files do not settle":      {newDown: never, oldDown: never, want: "the old files are back, but"},
		"nor after a daemon that fails":    {daemonFails: true, oldDown: never, want: "the old files are back, but"},
		"the daemon fails, the old settle": {daemonFails: true, oldDown: 3, want: "and the landing daemon runs"},
	} {
		w, _, _ := running(t)
		before := w.host.Snapshot(brokerConf, poolFile, cibox.ComputersCopy)
		start := "start " + w.box.Services.Daemon + ".service"
		answer, restarted, looks, daemon := w.host.Answer, false, 0, ""
		w.host.Answer = func(argv []string) (int, string, bool) {
			isNew := strings.Contains(w.host.Text(brokerConf), list[0].Agent)
			down := c.oldDown
			if isNew {
				down = c.newDown
			}
			switch strings.Join(argv[1:], " ") {
			case "restart " + w.box.Services.Broker + ".service":
				restarted, looks = true, 0
			case "start " + w.box.Services.Pool + ".service":
				if down > 0 {
					return 1, "", true // it ends at once: systemd starts it again later
				}
			case "is-active --quiet " + w.box.Services.Pool + ".service":
				if looks++; restarted && looks <= down {
					return 3, "", true
				}
			case start:
				if daemon = "old"; isNew {
					daemon = "new"
					if c.daemonFails {
						return 1, "", true
					}
				}
			}
			return answer(argv)
		}
		err := setup.ApplyComputers(w.box, w.host, sent(t, list, ""), idlePool())
		same := w.host.Snapshot(brokerConf, poolFile, cibox.ComputersCopy) == before
		if c.want == "" {
			if err != nil || same || daemon != "new" {
				t.Errorf("%s: %v; the old files: %v; the daemon started with: %q", name, err, same, daemon)
			}
		} else if err == nil || !strings.Contains(err.Error(), c.want) || !same || daemon != "old" {
			t.Errorf("%s: %v; the old files: %v; the daemon started with: %q", name, err, same, daemon)
		}
	}
}

// Claim: the box asks its pool with a login that may, on the config a start writes. The agents' login may not.
func TestTheBoxAsksItsPoolWithALoginThatMayOnTheConfigAStartWrites(t *testing.T) {
	dir := t.TempDir()
	if err := brokerconf.Write(dir, pool.Broker{Listen: "127.0.0.1:-1", StoreDir: t.TempDir()}, nil, "example-product"); err != nil {
		t.Fatal(err)
	}
	broker := pooltest.Server(t, filepath.Join(dir, brokerconf.ConfigFile))
	load := func(file string) brokerlogin.Login {
		login, err := brokerlogin.Load(filepath.Join(dir, file))
		if err != nil {
			t.Fatal(err)
		}
		return login
	}
	nc, err := load(brokerconf.PoolCred).Connect(broker.ClientURL())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(nc.Close)
	var refuse atomic.Bool
	if _, err := nc.Subscribe(pool.SubjectList, func(m *nats.Msg) {
		var in pool.ListIn
		if json.Unmarshal(m.Data, &in) != nil || in.V != pool.ProtocolVersion || refuse.Load() { // as the pool does
			_ = m.Respond([]byte(`{"error":"refused","pods":[]}`))
			return
		}
		_ = m.Respond([]byte(`{"pods":[{"name":"r","leased":{}}]}`))
	}); err != nil {
		t.Fatal(err)
	}
	if err := nc.Flush(); err != nil {
		t.Fatal(err)
	}
	if _, err := setup.ListPods(broker.ClientURL(), load(brokerconf.AgentCred)); err == nil {
		t.Error("the agents' login lists the pool: the box need not use another")
	}

	w, _, _ := running(t)
	conf, err := os.ReadFile(filepath.Join(dir, brokerconf.ConfigFile))
	if err != nil {
		t.Fatal(err)
	}
	w.host.Files[brokerConf].Data = conf
	own, err := os.ReadFile(filepath.Join(dir, brokerconf.IdleCred))
	if err != nil {
		t.Fatal(err)
	}
	w.host.Files["/etc/pod-pool/"+brokerconf.IdleCred] = &settest.File{Data: own, Mode: 0o600}
	settings := regexp.MustCompile(`nats://[^"]+`).ReplaceAllString(w.host.Text(poolFile), broker.ClientURL())
	w.host.Files[poolFile].Data = []byte(settings)
	refuse.Store(false)
	err = setup.ApplyComputers(w.box, w.host, sent(t, twoComputers(t), ""), setup.ListPods)
	if err == nil || !strings.Contains(err.Error(), "the pod r runs a job") {
		t.Errorf("the box could not ask its pool: %v", err)
	}
	refuse.Store(true)
	err = setup.ApplyComputers(w.box, w.host, sent(t, twoComputers(t), ""), setup.ListPods)
	if err == nil || !strings.Contains(err.Error(), "cannot tell whether a job runs: the pool") {
		t.Errorf("a pool that refuses to list: %v", err)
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
	// A key no list put there is kept too.
	w.host.Files[poolFile].Data = []byte(strings.Replace(w.host.Text(poolFile), `public_keys = [`, `public_keys = ["ssh-ed25519 AAAAsomebody", `, 1))
	if err := w.run(setup.Options{}); err != nil {
		t.Fatal(err, w.host.Said())
	}
	for _, key := range append([]string{"ssh-ed25519 AAAAagent", "ssh-ed25519 AAAAsomebody"}, list.SSHKeys()...) {
		if !strings.Contains(w.host.Text(poolFile), key) {
			t.Errorf("the pool file lacks %s:\n%s", key, w.host.Text(poolFile))
		}
	}
}

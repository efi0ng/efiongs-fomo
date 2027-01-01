package start_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go"

	"github.com/efi0ng/efiongs-fomo/internal/boxreading"
	"github.com/efi0ng/efiongs-fomo/internal/brokerconf"
	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/boxtest"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/cloud"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/memory"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/start"
	"github.com/efi0ng/efiongs-fomo/internal/jobs"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
	"github.com/efi0ng/efiongs-fomo/internal/pool/pooltest"
)

const (
	madeLogins    = "/etc/efiongs-fomo/product-logins/example-product/"
	productCreds  = "/srv/factory/.config/efiongs-fomo-ci/"
	provisionIt   = "/usr/bin/systemctl start factory-provision.service"
	oldBroker     = "nats://100.64.0.1:4222"
	newBroker     = "nats://example-factory.tail.test:4222"
	productBranch = "release-line"
)

// boxLogins are the login files on a product box, by name, and where the central Droplet holds each.
var boxLogins = map[string][2]string{
	brokerconf.JobsCred:   {"/etc/pod-pool/jobs.json", madeLogins + brokerconf.JobsCred},
	brokerconf.DriverCred: {"/etc/pod-pool/driver.json", madeLogins + brokerconf.DriverCred},
	brokerconf.CallerCred: {productCreds + "jobcaller.json", madeLogins + brokerconf.CallerCred},
	brokerconf.AgentCred:  {productCreds + "agent.json", madeLogins + brokerconf.AgentCred},
	cibox.PoolConfigName:  {productCreds + "pod-pool.toml", productCreds + "pod-pool.toml"},
	cibox.AgentKeyName:    {productCreds + "agent_ssh_key", productCreds + "agent_ssh_key"},
}

// upBox is a product box that has been up since before the central Droplet started again: it has the old logins and
// broker address. Its job service answers when the one now running was started on files its user can read (they are
// root's until the set-up) that hold the central Droplet's logins and address.
type upBox struct {
	w         *world
	d         start.Deps
	roots     map[string]bool // files written and not yet given to their user
	jobURL    string          // the broker in the job service's config, which the set-up writes from the note
	answering bool
}

func oldNote(t *testing.T) []byte {
	t.Helper()
	text, err := cibox.ProductNote{Repo: "acme/project", Box: productBox, Settings: "tools/box/product.toml", Branch: productBranch,
		Broker: oldBroker, DeployKey: "/srv/box/.ssh/deploy", DeployKeyProof: "/etc/box-deploy.sha256"}.Text()
	if err != nil {
		t.Fatal(err)
	}
	return []byte(text)
}

func upProductBox(t *testing.T) *upBox {
	t.Helper()
	w, d, _, _ := productWorld(t, productSource("unused: a box that is up is not built"))
	d.Product = func(context.Context, start.ProductQuery) (start.ProductSource, error) {
		t.Error("the product's repository was read for a box that is up")
		return start.ProductSource{}, nil
	}
	return lockedOut(t, w, d)
}

// lockedOut puts the product box at boxIP in w, up and with the logins of an earlier central Droplet.
func lockedOut(t *testing.T, w *world, d start.Deps) *upBox {
	t.Helper()
	w.droplets = append(w.droplets, cloud.Droplet{ID: 88, Name: productBox, Status: "active"})
	b := &upBox{w: w, d: d, roots: map[string]bool{}, jobURL: oldBroker}
	for _, at := range boxLogins {
		w.put(boxIP, at[0], []byte("old"))
	}
	w.put(boxIP, cibox.ProductCopy, oldNote(t))
	w.onSSH = func(ip, command string) error {
		switch {
		case ip != boxIP:
		case strings.Contains(command, "mv -f"):
			b.roots[strings.Trim(targetOf.FindStringSubmatch(command)[1], "'")] = true
		case command == provisionIt: // it stops the job service and starts it again, over the files as they then are
			clear(b.roots)
			note, err := cibox.ParseProductNote(string(w.files[boxIP][cibox.ProductCopy]))
			if err != nil {
				return err
			}
			b.jobURL = note.Broker
			b.answering = b.current()
		case command == "systemctl start factory-jobs": // leaves a running one as it is
			b.answering = b.answering || b.current()
		}
		return nil
	}
	w.answers = func(ip string) bool { return ip != boxIP || b.answering }
	return b
}

// current is whether every login on the box is the central Droplet's of now, readable, with its address.
func (b *upBox) current() bool {
	for _, at := range boxLogins {
		want, written := b.w.files[otherIP][at[1]] // what the central Droplet's start wrote there, else what `cat` makes up
		if !written {
			want = []byte("login of " + at[1])
		}
		if b.roots[at[0]] || string(b.w.files[boxIP][at[0]]) != string(want) {
			return false
		}
	}
	return b.jobURL == newBroker
}

func (b *upBox) start() error { return b.w.run(b.d, start.Options{Product: productBox}) }

// writes are the files put on the product box, in order.
func (b *upBox) writes() []string {
	var out []string
	for _, c := range b.w.commands {
		if m := targetOf.FindStringSubmatch(c); m != nil {
			out = append(out, strings.Trim(m[1], "'"))
		}
	}
	return out
}

// An up box that is locked out is given the central Droplet's logins and, last, its address in the note, which keeps
// the branch; its own set-up then applies them, under the folders whose files that set-up gives to the daemon's user.
// Nothing is created or destroyed, and a self-update that does not start does not fail it.
func TestAnUpProductBoxThatIsLockedOutIsGivenTheNewLoginsWithoutARebuild(t *testing.T) {
	b := upProductBox(t)
	b.w.failCommand["factory-update"] = remote.Result{Code: 1}
	if err := b.start(); err != nil {
		t.Fatal(err, b.w.said())
	}
	if !b.answering || len(b.w.mutations()) != 0 {
		t.Errorf("answering %v, calls %v\n%s", b.answering, b.w.mutations(), b.w.said())
	}
	writes := b.writes()
	want := []string{"/etc/pod-pool/cistore.toml", cibox.ProductCopy}
	for _, at := range boxLogins {
		want = append(want, at[0])
		if !strings.HasPrefix(at[0], b.d.Box.Folders.Config+"/") && !strings.HasPrefix(at[0], "/etc/pod-pool/") {
			t.Errorf("%s is in no folder the set-up gives to the daemon's user", at[0])
		}
	}
	slices.Sort(want)
	if got := slices.Sorted(slices.Values(writes)); !slices.Equal(got, want) || writes[len(writes)-1] != cibox.ProductCopy {
		t.Errorf("written: %v", writes)
	}
	note, err := cibox.ParseProductNote(string(b.w.files[boxIP][cibox.ProductCopy]))
	if err != nil || note.Broker != newBroker || note.Branch != productBranch || note.DeployKey != "/srv/box/.ssh/deploy" {
		t.Errorf("the note: %+v (%v)", note, err)
	}
	var after []string
	for _, c := range b.w.commands {
		_, command, _ := strings.Cut(c, " ")
		if strings.Contains(command, "systemctl") {
			after = append(after, command)
		}
	}
	if !slices.Equal(after, []string{provisionIt, "systemctl start factory-jobs", "systemctl start --no-block factory-update.service"}) {
		t.Errorf("the box was told: %q", after)
	}
	if said := b.w.said(); !strings.Contains(said, "new logins and its job service answers") || !strings.Contains(said, "its timer runs it within 20 minutes") {
		t.Errorf("said: %s", said)
	}
}

// However far a refresh gets before its ssh dies or it is interrupted, the Droplet stays and the same command then
// ends with a box that answers.
func TestARefreshCutOffAnywhereDestroysNothingAndTheSameCommandFinishesIt(t *testing.T) {
	calls := 0
	clean := upProductBox(t)
	then := clean.w.onSSH
	clean.w.onSSH = func(ip, command string) error { calls++; return then(ip, command) }
	if err := clean.start(); err != nil {
		t.Fatal(err, clean.w.said())
	}
	if calls < 20 {
		t.Fatalf("only %d calls to cut at", calls)
	}
	for _, interrupt := range []bool{false, true} {
		for at := 1; at <= calls; at++ {
			b := upProductBox(t)
			model, n := b.w.onSSH, 0
			b.w.onSSH = func(ip, command string) error {
				if n++; n < at {
					return model(ip, command)
				}
				if interrupt {
					b.w.cancel()
					return context.Canceled
				}
				return errors.New("ssh could not be run")
			}
			err := b.start()
			name := fmt.Sprintf("cut before call %d (interrupt %v): %v", at, interrupt, err)
			if len(b.w.mutations()) != 0 {
				t.Fatalf("%s: %v", name, b.w.mutations())
			}
			if at < calls { // the last call starts the self-update, whose result does not count
				if err == nil || !strings.Contains(err.Error(), "the product box example-product") || !strings.Contains(err.Error(), "ci-box start --product example-product") {
					t.Fatalf("%s: the failure does not name the box and the command", name)
				}
				if interrupt && !errors.Is(err, context.Canceled) {
					t.Fatalf("%s: not said as an interrupt", name)
				}
			}
			b.w.onSSH = model
			if err := b.start(); err != nil || !b.answering || len(b.w.mutations()) != 0 {
				t.Fatalf("%s; again: %v, answering %v, calls %v\n%s", name, err, b.answering, b.w.mutations(), b.w.said())
			}
		}
	}
}

// A job service that answers, at once or on a later ask, keeps running: nothing is written or restarted. Nor is it on a
// box ssh does not reach, which may be working.
func TestAJobServiceThatMayBeWorkingIsNeverStopped(t *testing.T) {
	for name, c := range map[string]struct {
		silent      int // asks that get no answer first
		unreachable int // the exit code ssh ends with where it gets no result from the box
		fails       string
	}{
		"answers":                {},
		"answers the third time": {silent: 2},
		"ssh cannot ask":         {unreachable: 255, fails: "could not be reached over ssh"},
		"ssh is killed":          {unreachable: -1, fails: "could not be reached over ssh"},
	} {
		b := upProductBox(t)
		asked := 0
		b.w.answers = func(string) bool { asked++; return asked > c.silent }
		if c.unreachable != 0 {
			b.w.failCommand["job-runner"] = remote.Result{Code: c.unreachable}
		}
		began := b.w.now
		err := b.start()
		if c.fails == "" && (err != nil || !strings.Contains(b.w.said(), "nothing was changed")) || c.fails != "" && (err == nil || !strings.Contains(err.Error(), c.fails)) {
			t.Errorf("%s: %v, said %s", name, err, b.w.said())
		}
		if c.unreachable != 0 && b.w.now.Sub(began) < time.Minute {
			t.Errorf("%s: asked for %s only", name, b.w.now.Sub(began))
		}
		all := strings.Join(b.w.commands, "\n")
		if len(b.writes()) != 0 || len(b.w.mutations()) != 0 || strings.Contains(all, "systemctl") {
			t.Errorf("%s: the box was changed:\n%s", name, all)
		}
	}
}

// A Droplet that exists is never built a second time: one that is off, off the tailnet or never finished, and one whose
// central Droplet holds no logins for it, fails by name with nothing changed, as does a trial box that exists. Only a
// box with no Droplet is for a start to build.
func TestAProductBoxThatExistsAndCannotBeRefreshedIsNamedAndNotBuilt(t *testing.T) {
	for name, c := range map[string]struct {
		arrange func(*upBox)
		want    string
	}{
		"off":            {func(b *upBox) { b.w.droplets[1].Status = "off" }, "its Droplet exists and is off, not running: power it on in DigitalOcean first"},
		"not on tailnet": {func(b *upBox) { b.w.peerAfter = 1000 }, "exists and is not on the tailnet"},
		"never finished": {func(b *upBox) { b.w.failCommand["factory-jobs.service"] = remote.Result{Code: 1} },
			"run `ci-box stop --product example-product` and then `ci-box start --product example-product`"},
		"central down": {func(b *upBox) { b.w.extraPeers = nil }, "the central Droplet example-factory is not on the tailnet"},
		"no logins":    {func(b *upBox) { b.w.failCommand["product-logins"] = remote.Result{Code: 1} }, "gave no logins for the product box"},
		"a release that cannot read the new keys": {func(b *upBox) {
			for _, at := range boxLogins {
				b.w.put(otherIP, at[1], []byte(`{"user":"u","seed":"s"}`))
			}
			b.w.failCommand["grep -q -F"] = remote.Result{Code: 1}
		}, "run `ci-box stop --product example-product` and then `ci-box start --product example-product`"},
		"set-up refused": {func(b *upBox) { b.w.failCommand[provisionIt] = remote.Result{Code: 1} }, "the set-up under its service failed"},
	} {
		b := upProductBox(t)
		c.arrange(b)
		err := b.start()
		if err == nil || errors.Is(err, start.ErrNoBox) || !strings.Contains(err.Error(), "the product box example-product: ") || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", name, err)
		}
		if err != nil && strings.Contains(err.Error(), "run `ci-box start --product example-product` again") && strings.Contains(c.want, "stop --product") {
			t.Errorf("%s: also told to do what cannot work: %v", name, err)
		}
		if len(b.w.mutations()) != 0 || name != "set-up refused" && len(b.writes()) != 0 {
			t.Errorf("%s: calls %v, written %v", name, b.w.mutations(), b.writes())
		}
	}

	absent := upProductBox(t)
	absent.w.droplets = absent.w.droplets[:1]
	if err := start.Refresh(context.Background(), absent.d, "acme/project"); !errors.Is(err, start.ErrNoBox) || len(absent.w.commands) != 0 {
		t.Errorf("a box with no Droplet: %v", err)
	}

	trial := upProductBox(t)
	trial.w.droplets[1].Name = "factory-trial-p1"
	trial.w.extraPeers = append(trial.w.extraPeers, peerAt("factory-trial-c1", "100.64.0.55"))
	trial.d.Product = func(context.Context, start.ProductQuery) (start.ProductSource, error) {
		return productSource(boxtest.ProductSettings), nil
	}
	err := trial.w.run(trial.d, start.Options{Product: productBox, Name: "factory-trial-p1", Central: "factory-trial-c1"})
	if err != start.ErrRefused || !strings.Contains(trial.w.said(), "A box already exists (factory-trial-p1)") || len(trial.writes()) != 0 {
		t.Errorf("a trial's box that exists: %v, said %s", err, trial.w.said())
	}
}

// With the logins a second broker-config made, on a real broker on its config: the files the refresh puts on the box
// open it (the job service answers its caller, the reading is taken on the box's own subject), and the old ones do not.
func TestTheRefreshedFilesOpenTheBrokerMadeAnew(t *testing.T) {
	made := func() string {
		dir := t.TempDir()
		if err := brokerconf.Write(dir, pool.Broker{Listen: "127.0.0.1:-1", StoreDir: filepath.Join(dir, "js")}, nil, productBox); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	old, anew := made(), made()
	srv := pooltest.Server(t, filepath.Join(anew, brokerconf.ConfigFile))
	b := upProductBox(t)
	for _, name := range brokerconf.BoxFiles {
		for dir, at := range map[string][2]string{old: {boxIP, boxLogins[name][0]}, anew: {otherIP, boxLogins[name][1]}} {
			data, err := os.ReadFile(filepath.Join(dir, brokerconf.BoxDir, productBox, name))
			if err != nil {
				t.Fatal(err)
			}
			b.w.put(at[0], at[1], data)
		}
	}
	connect := func(name string) (*nats.Conn, error) {
		var c brokerconf.Credentials
		file := filepath.Join(t.TempDir(), name)
		b.w.write(file, string(b.w.files[boxIP][boxLogins[name][0]]))
		c, err := brokerconf.LoadCredentials(file)
		if err != nil {
			return nil, err
		}
		nc, err := nats.Connect(srv.ClientURL(), nats.UserInfo(c.User, c.Password))
		if err == nil {
			t.Cleanup(nc.Close)
		}
		return nc, err
	}
	serveJobs := func() {
		nc, err := connect(brokerconf.JobsCred)
		if err != nil {
			return
		}
		if _, err := nc.Subscribe(jobs.SubjectOn(productBox, jobs.SubjectList), func(m *nats.Msg) { _ = m.Respond([]byte("{}")) }); err != nil {
			t.Fatal(err)
		}
		_ = nc.Flush()
	}
	answers := func() bool {
		nc, err := connect(brokerconf.CallerCred)
		if err != nil {
			return false
		}
		_, err = nc.Request(jobs.SubjectOn(productBox, jobs.SubjectList), []byte("{}"), time.Second)
		return err == nil
	}
	model := b.w.onSSH
	b.w.onSSH = func(ip, command string) error {
		if command == "systemctl start factory-jobs" {
			serveJobs()
		}
		return model(ip, command)
	}
	b.w.answers = func(string) bool { return answers() }
	if answers() {
		t.Fatal("the old logins open the new broker")
	}
	if err := b.start(); err != nil || !answers() {
		t.Fatal(err, b.w.said())
	}
	if _, err := connect(brokerconf.AgentCred); err != nil {
		t.Errorf("the agent's login: %v", err)
	}

	serve, err := brokerconf.LoadCredentials(filepath.Join(anew, brokerconf.ServeCred))
	if err != nil {
		t.Fatal(err)
	}
	hears := pooltest.Connect(t, srv, nats.UserInfo(serve.User, serve.Password))
	if _, err := hears.Subscribe(boxreading.SubjectProducts, func(m *nats.Msg) { _ = m.Respond([]byte(`{"ok":true}`)) }); err != nil {
		t.Fatal(err)
	}
	_ = hears.Flush()
	// `ci-box memory` reads the box's cistore.toml and driver login at each run; only the broker's address is this test's.
	store := string(b.w.files[boxIP][path.Join("/etc/pod-pool", "cistore.toml")])
	if !strings.Contains(store, `url = "`+newBroker+`"`) {
		t.Fatalf("cistore.toml: %s", store)
	}
	dir := t.TempDir()
	login := filepath.Join(dir, brokerconf.DriverCred)
	b.w.write(login, string(b.w.files[boxIP]["/etc/pod-pool/driver.json"]))
	b.w.write(filepath.Join(dir, "cistore.toml"), strings.NewReplacer(newBroker, srv.ClientURL(), "/etc/pod-pool/driver.json", filepath.ToSlash(login)).Replace(store))
	mark := filepath.Join(dir, "mark")
	b.w.write(mark, "")
	sender := memory.Sender{CentralCopy: filepath.Join(dir, "none"), ProductCopy: mark, Store: filepath.Join(dir, "cistore.toml")}
	if err := sender.Send(`{"t": 5}`); err != nil {
		t.Errorf("the reading with the new driver login: %v", err)
	}
}

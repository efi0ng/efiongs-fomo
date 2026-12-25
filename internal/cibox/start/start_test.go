package start_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox/cloud"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/start"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/tailnet"
)

// A refused start says today's words, exits as a refusal, and makes no call that creates or deletes.
func TestARefusedStartSaysTodaysWordsAndCreatesAndDeletesNothing(t *testing.T) {
	cases := map[string]struct {
		change func(w *world, o *start.Options)
		want   string
	}{
		"not a trial name":     {func(w *world, o *start.Options) { o.Name = "example-trial-UPPER" }, "'example-trial-UPPER' is not a trial name: use example-trial- and up to 12 letters or digits"},
		"a name that is a box": {func(w *world, o *start.Options) { o.Name = "something" }, "'something' is not a trial name"},
		"missing secret":       {func(w *world, o *start.Options) { delete(w.values, "POOL_KEY") }, "missing: POOL_KEY"},
		"missing key file":     {func(w *world, o *start.Options) { os.Remove(filepath.Join(w.home, "deploy")) }, "missing: %deploy%"},
		"another App":          {func(w *world, o *start.Options) { w.appLogin = "someone[bot]" }, "the GitHub App in .env signs in as someone[bot]; the box's daemon must be example-bot[bot]"},
		"another box's logins": {func(w *world, o *start.Options) {
			w.liveLogin = otherIP
			w.extraPeers = append(w.extraPeers, peerAt("example-ci-1", otherIP))
		}, "this PC's pool logins are for the box example-ci-1 (" + otherIP + "), which is still on the tailnet; starting another box would replace them: stop that one first (ci-box stop --name example-ci-1)"},
		"a box exists": {func(w *world, o *start.Options) {
			w.droplets = []cloud.Droplet{{ID: 1, Name: liveName}}
		}, "A box already exists (example-ci); run `status`, or `stop` it first."},
		"no default branch":          {func(w *world, o *start.Options) { w.originHead = "" }, "No --target given, and the default branch of " + originURL + " cannot be read: origin reports no default branch; give --target."},
		"a program for the live box": {func(w *world, o *start.Options) { o.ProgramFile = "x" }, "a program file is only for a trial box"},
		"no pool settings":           {func(w *world, o *start.Options) { os.Remove(filepath.Join(w.root, "tools/box/pod-pool.toml")) }, "tools/box/pod-pool.toml cannot be read"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			o := start.Options{Ref: ""}
			c.change(w, &o)
			err := w.run(w.deps(), o)
			if !errors.Is(err, start.ErrRefused) {
				t.Fatalf("error %v, want a refusal", err)
			}
			want := strings.ReplaceAll(c.want, "%deploy%", filepath.Join(w.home, "deploy"))
			if !strings.Contains(w.said(), want) {
				t.Errorf("said %q, want %q", w.said(), want)
			}
			if m := w.mutations(); len(m) > 0 {
				t.Errorf("a refused start made %v", m)
			}
		})
	}
}

// The live box's start puts the files the Python's did, in its order, and says its lines word for word.
func TestALiveStartBuildsTheBoxAndSaysItsLines(t *testing.T) {
	w := newWorld(t)
	w.peerAfter = 1
	w.originHead = "main" // no --target: the origin's default branch is taken, and said
	if err := w.run(w.deps(), start.Options{}); err != nil {
		t.Fatal(err, w.said())
	}
	wantLines := []string{"no --target given: using main, the default branch of " + originURL, "round trip to each region (ms): fra1 25, ams3 40, nyc1 90", "creating s-1vcpu-1gb in fra1", "on Tailscale as example-ci (" + boxIP + ")",
		"box cloned: abc1234 on main", "pool installed on the box; this PC's logins are in " + w.liveDir, "dev-pod machine file: dev.toml",
		"box ready on main: ssh root@" + boxIP + "  (Droplet 4001, $0.00893 an hour)"}
	pos := 0
	for _, line := range wantLines {
		i := strings.Index(w.said()[pos:], line+"\n")
		if i < 0 {
			t.Fatalf("no %q after %q in\n%s", line, w.said()[:pos], w.said())
		}
		pos += i
	}
	if !strings.Contains(strings.Join(w.commands, "\n"), "REPO_URL="+w.box.Droplet.Repo+" ") {
		t.Errorf("the box is not cloned from the settings' address %s: %q", w.box.Droplet.Repo, w.commands)
	}
	sum := sha256.Sum256([]byte(deployText))
	files := map[string]string{
		"/srv/box/.ssh/deploy":                      deployText,
		"/etc/box-deploy.sha256":                    hex.EncodeToString(sum[:]) + "\n",
		"/srv/box/project/.env":                     "SECRETS_FILES=/srv/box/secrets.env\nSETTINGS_FILE=/srv/box/settings.env\n",
		"/srv/box/secrets.env":                      "POOL_KEY=" + poolSecret + "\nLOG_KEY=" + logSecret + "\nAPP_KEY_FILE=/srv/box/github-app.pem\n",
		"/srv/box/settings.env":                     "OWNER=owner-1\n",
		"/srv/box/github-app.pem":                   appKeyText,
		"/etc/pod-pool/pool.env":                    "POOL_KEY=" + poolSecret + "\n",
		"/srv/box/.config/example-ci/pod-pool.toml": "",
	}
	for path, want := range files {
		got, ok := w.boxFiles[path]
		if !ok {
			t.Errorf("%s was not put on the box", path)
		} else if want != "" && string(got) != want {
			t.Errorf("%s = %q, want %q", path, got, want)
		}
	}
	if got := w.boxModes["/etc/pod-pool/pod-pool.toml"]; got != "640" {
		t.Errorf("the pool file's mode is %s", got)
	}
	wantStore := "[keys]\nbucket = \"BUCKET_NAME\"\n\n[broker]\nurl = \"nats://" + boxIP + ":4222\"\ndriver_credentials = \"/etc/pod-pool/driver.json\"\nserve_credentials = \"/etc/pod-pool/serve.json\"\n\n[serve]\n" +
		"issuer_seed_file = \"/etc/pod-pool/cistore-issuer.seed\"\ntoken_key_file = \"/etc/pod-pool/cistore-token.key\"\nfolder_prefix = \"ci-logs\"\npod_tag = \"tag:example-pod\"\nclient_id = \"POD_OAUTH_ID\"\nclient_secret = \"POD_OAUTH_SECRET\"\nkinds = [\"runs\", \"scheduled\"]\nreport_kinds = [\"dev\"]\nprogress = true\n"
	if got := string(w.boxFiles["/etc/pod-pool/cistore.toml"]); got != wantStore {
		t.Errorf("the log store's config is\n%s\nwant\n%s", got, wantStore)
	}
	for _, name := range []string{"agent.json", "monitor.json", "agent_ssh_key", "pod-pool.toml", "driver.json", "cistore.toml", "owner.json"} {
		if _, err := os.Stat(filepath.Join(w.liveDir, name)); err != nil {
			t.Errorf("%s is not in this computer's folder", name)
		}
	}
	if _, err := os.Stat(filepath.Join(w.liveDir, "pod-pool.exe")); err == nil {
		t.Error("a copy of the pool program was kept")
	}
	if w.devPodCalls != 1 {
		t.Errorf("the dev-pod file was asked for %d times", w.devPodCalls)
	}
}

// No secret is ever in a command line: it goes through ssh's input. The one exception is Tailscale's single-use key in the boot script.
func TestNoSecretIsInACommandLineExceptTheBootKey(t *testing.T) {
	w := newWorld(t)
	if err := w.run(w.deps(), start.Options{}); err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{poolSecret, logSecret, "sentinel-app-key", "sentinel-deploy-key"} {
		for _, c := range w.commands {
			if strings.Contains(c, secret) {
				t.Errorf("%q is in a command line: %s", secret, c)
			}
		}
		if strings.Contains(w.said(), secret) {
			t.Errorf("%q was said", secret)
		}
	}
	if !strings.Contains(strings.Join(w.inputs, "\n"), "--authkey="+tsAuthKey) {
		t.Error("the boot script has no Tailscale key")
	}
}

// A failure at each stage ends the start with today's words, and the box is taken off the tailnet and destroyed.
func TestAFailureAtEachStageGivesTodaysWordsAndDestroysTheBox(t *testing.T) {
	cases := map[string]struct {
		change func(w *world)
		want   string
	}{
		"never active":         {func(w *world) { w.neverActive = true }, "the Droplet becoming active did not happen within 5 minutes"},
		"never on the tailnet": {func(w *world) { w.peerAfter = 1 << 30 }, "the box joining Tailscale did not happen within 8 minutes"},
		"set-up fails": {func(w *world) {
			w.failCommand["--target"] = remote.Result{Code: 1, Output: "provision failed: nothing"}
		}, "set-up failed on the box (exit 1)"},
		"clone fails": {func(w *world) {
			w.failCommand["REF="] = remote.Result{Code: 128, Output: "fatal: no such ref"}
		}, "box setup failed (128)"},
		"broker unreachable": {func(w *world) { w.tcpOpen = false }, "this PC does not reach the broker at " + boxIP + ":4222 over the tailnet: the tailnet policy needs a grant from this PC's user to the box's tag on tcp:4222"},
		"pool silent":        {func(w *world) { w.listErr = errors.New("no") }, "the broker answers but the pool does not; see `journalctl -u example-pool` on the box"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			c.change(w)
			err := w.run(w.deps(), start.Options{})
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("error %v, want %q", err, c.want)
			}
			if len(w.droplets) != 0 || len(w.fws) != 0 {
				t.Errorf("left %v and %v", w.droplets, w.fws)
			}
			if !strings.Contains(w.said(), "start failed; destroying the box") {
				t.Errorf("said %q", w.said())
			}
			if name != "never active" && name != "never on the tailnet" && !strings.Contains(strings.Join(w.commands, "\n"), "tailscale logout") {
				t.Error("the box did not leave the tailnet")
			}
		})
	}
}

// An interrupt still completes the clean-up calls, on a context of their own.
func TestAnInterruptedStartStillTakesTheBoxBack(t *testing.T) {
	w := newWorld(t)
	w.cancelOn = "--target"
	err := w.run(w.deps(), start.Options{})
	if err == nil || err.Error() != "interrupted" {
		t.Fatalf("error %v", err)
	}
	if got := w.callsOf("DeleteDroplet"); len(got) != 1 {
		t.Fatalf("deleted %v", got)
	}
	if len(w.droplets) != 0 || len(w.fws) != 0 {
		t.Errorf("left %v and %v", w.droplets, w.fws)
	}
	if !strings.Contains(strings.Join(w.commands, "\n"), "tailscale logout") {
		t.Error("the box did not leave the tailnet")
	}
}

// A failed start destroys only the Droplet it made: another of the same name stays, and so does the firewall it needs.
func TestAFailedStartDestroysOnlyItsOwnDroplet(t *testing.T) {
	w := newWorld(t)
	w.failCommand["--target"] = remote.Result{Code: 1}
	other := cloud.Droplet{ID: 77, Name: liveName}
	w.createErr = nil
	d := w.deps()
	// The start's own list shows none (a box made meanwhile is not seen); the clean-up's list shows both.
	listed := 0
	d.Cloud = onlyFirstListEmpty{(*fakeCloud)(w), &listed, other, w}
	err := w.run(d, start.Options{})
	if err == nil {
		t.Fatal("no error")
	}
	if got := w.callsOf("DeleteDroplet"); len(got) != 1 || got[0] != "4001" {
		t.Errorf("deleted %v, want only 4001", got)
	}
	if got := w.callsOf("DeleteFirewall"); len(got) != 0 {
		t.Errorf("firewalls deleted: %v", got)
	}
	if len(w.fws) != 1 {
		t.Errorf("the firewall the other box needs is gone: %v", w.fws)
	}
}

// A failed start deletes the firewall it made by its id: another start of the same name made one of its own, and it is not this start's to delete.
func TestAFailedStartKeepsAnotherStartsFirewall(t *testing.T) {
	w := newWorld(t)
	w.failCommand["--target"] = remote.Result{Code: 1}
	d := w.deps()
	d.Cloud = &sameNameFirewalls{fakeCloud: (*fakeCloud)(w)}
	if err := w.run(d, start.Options{}); err == nil {
		t.Fatal("no error")
	}
	if got := w.callsOf("DeleteFirewall"); len(got) != 1 || got[0] != "fw-"+liveName {
		t.Errorf("deleted firewalls %v, want only this start's", got)
	}
}

// sameNameFirewalls lists a second firewall of the name from the clean-up on: the start's own look at the start finds none.
type sameNameFirewalls struct {
	*fakeCloud
	listed int
}

func (s *sameNameFirewalls) Firewalls(ctx context.Context, name string) ([]cloud.Firewall, error) {
	found, err := s.fakeCloud.Firewalls(ctx, name)
	if s.listed++; s.listed > 1 {
		found = append(found, cloud.Firewall{ID: "another-start", Name: name})
	}
	return found, err
}

type onlyFirstListEmpty struct {
	*fakeCloud
	listed *int
	other  cloud.Droplet
	w      *world
}

func (o onlyFirstListEmpty) Droplets(ctx context.Context, tag string) ([]cloud.Droplet, error) {
	*o.listed++
	if *o.listed == 1 {
		o.w.record("Droplets", tag)
		return nil, nil
	}
	if *o.listed == 2 {
		o.w.droplets = append(o.w.droplets, o.other)
	}
	return o.fakeCloud.Droplets(ctx, tag)
}

// When the Droplet cannot be deleted, or the create call's answer is lost, one added line says it may still be running and gives the stop command; the
// first error is still the one returned.
func TestAStartThatMayLeaveADropletSaysSo(t *testing.T) {
	t.Run("delete refused", func(t *testing.T) {
		w := newWorld(t)
		w.failCommand["--target"] = remote.Result{Code: 1}
		w.deleteDropletErr = &cloud.Error{Op: "DELETE /droplets/4001", Status: 500}
		err := w.run(w.deps(), start.Options{})
		if err == nil || !strings.Contains(err.Error(), "set-up failed") {
			t.Fatalf("error %v", err)
		}
		if !strings.Contains(w.said(), "may still be running: stop it with `ci-box stop`") {
			t.Errorf("said %q", w.said())
		}
		if len(w.fws) != 1 {
			t.Error("the firewall of a Droplet that is still up was deleted")
		}
	})
	t.Run("create answer lost", func(t *testing.T) {
		w := newWorld(t)
		w.createErr, w.createAlsoMakes = &cloud.Error{Op: "POST /droplets"}, true
		d, o := w.trial()
		err := w.run(d, o)
		if err == nil || !strings.Contains(err.Error(), "no answer") {
			t.Fatalf("error %v", err)
		}
		if !strings.Contains(w.said(), "answer to the create call was lost, so a Droplet may be running: stop it with `ci-box stop --name "+trialName+"`") {
			t.Errorf("said %q", w.said())
		}
		if len(w.callsOf("DeleteDroplet")) != 0 {
			t.Error("a Droplet this start never saw was deleted")
		}
	})
	t.Run("create refused: nothing may be running", func(t *testing.T) {
		w := newWorld(t)
		w.createErr = &cloud.Error{Op: "POST /droplets", Status: 422}
		if err := w.run(w.deps(), start.Options{}); err == nil {
			t.Fatal("no error")
		}
		if strings.Contains(w.said(), "may still be running") || strings.Contains(w.said(), "may be running") {
			t.Errorf("said %q", w.said())
		}
	})
}

// A trial start sends no deploy, GitHub or pages key and writes no dev-pod settings; it has its own folder; it sends the tree of its ref; and with a live
// Droplet there, it reaches none of its Droplet, firewall, address or logins.
func TestATrialStartReachesNothingOfTheLiveBoxAndSendsNoLiveKey(t *testing.T) {
	w := newWorld(t)
	w.values["PAGES_KEY_FILE"] = filepath.Join(w.home, "pages")
	w.values["CARETAKER_KEY"] = filepath.Join(w.home, "app.pem")
	w.write(filepath.Join(w.home, "pages"), "sentinel-pages-key")
	w.droplets = []cloud.Droplet{{ID: 9, Name: liveName}}
	w.fws = []cloud.Firewall{{ID: "fw-live", Name: liveName}}
	w.liveLogin = otherIP
	w.write(filepath.Join(w.liveDir, "pod-pool.toml"), "live login")
	w.write(filepath.Join(w.liveDir, "agent.json"), "live agent")
	w.extraPeers = []tailnet.Peer{peerAt(liveName, otherIP)}
	d, o := w.trial()
	if err := w.run(d, o); err != nil {
		t.Fatal(err, w.said())
	}
	for _, c := range w.calls {
		if strings.Contains(c.arg, liveName) && !strings.Contains(c.arg, "trial") && c.kind != "ssh" || c.arg == "9" || c.arg == "fw-live" || c.arg == otherIP {
			t.Errorf("the trial reached the live box: %v", c)
		}
	}
	for _, c := range w.commands {
		if strings.Contains(c, otherIP) {
			t.Errorf("a command reached the live address: %s", c)
		}
	}
	for path := range w.boxFiles {
		switch path {
		case "/srv/box/.ssh/deploy", "/etc/box-deploy.sha256", "/srv/box/github-app.pem", "/srv/box/project/.env", "/srv/box/settings.env", "/var/lib/pages/.ssh/pages_read", "/srv/box/github-app-caretaker.pem":
			t.Errorf("a trial box was given %s", path)
		}
	}
	for _, secret := range []string{"sentinel-app-key", "sentinel-deploy-key", "sentinel-pages-key"} {
		for _, in := range append(w.inputs, w.commands...) {
			if strings.Contains(in, secret) {
				t.Errorf("%q was sent to a trial box", secret)
			}
		}
	}
	if got, _ := os.ReadFile(filepath.Join(w.liveDir, "agent.json")); string(got) != "live agent" {
		t.Errorf("the live login changed: %q", got)
	}
	if _, err := os.Stat(filepath.Join(w.trialDir, "agent.json")); err != nil {
		t.Error("the trial has no folder of its own")
	}
	if w.devPodCalls != 0 {
		t.Error("the dev-pod settings were written for a trial")
	}
	if got := w.callsOf("Archive"); len(got) != 1 || got[0] != "feature" {
		t.Errorf("archived %v", got)
	}
	pool := string(w.boxFiles["/etc/pod-pool/pod-pool.toml"])
	for _, want := range []string{`prefix = "example-trialpods-t1-"`, `name_prefix = "example-trialdev-t1-"`, `name_prefix = "example-trialci-t1-"`, "lease_minutes = 15", "idle_minutes = 2", "backstop_minutes = 3"} {
		if !strings.Contains(pool, want) {
			t.Errorf("the trial's pool settings lack %q:\n%s", want, pool)
		}
	}
	if got := string(w.boxFiles["/srv/box/secrets.env"]); got != "POOL_KEY="+poolSecret+"\n" {
		t.Errorf("the trial's secrets are %q", got)
	}
	if !strings.Contains(w.said(), "box ready: ssh root@"+boxIP) {
		t.Errorf("said %q", w.said())
	}
}

// A trial's own set-up program is only put on the box: the project's script (which runs it when it is there) is what every set-up runs.
func TestATrialsProgramIsPutOnTheBoxNeverRunDirectly(t *testing.T) {
	w := newWorld(t)
	w.write(filepath.Join(w.home, "ci-box-linux"), "PROGRAM")
	d, o := w.trial()
	o.ProgramFile = filepath.Join(w.home, "ci-box-linux")
	if err := w.run(d, o); err != nil {
		t.Fatal(err, w.said())
	}
	if got := string(w.boxFiles["/root/ci-box-trial"]); got != "PROGRAM" || w.boxModes["/root/ci-box-trial"] != "755" {
		t.Errorf("the program is %q (mode %s)", got, w.boxModes["/root/ci-box-trial"])
	}
	script, service := 0, 0
	for _, c := range w.commands {
		if strings.Contains(c, "ci-box-trial set-up") {
			t.Errorf("the program was run directly: %s", c)
		}
		if strings.Contains(c, "provision.sh --target master --trial") {
			script++
		}
		if strings.Contains(c, "systemctl start example-provision") {
			service++
		}
	}
	if script != 1 || service != 1 {
		t.Errorf("the project's script ran %d times and its service %d times, want once each (the set-up, then the pool's files)", script, service)
	}
}

// A set-up under its service that fails says its own words and the end of its journal, and the box is still taken back.
func TestAFailedSetUpUnderItsServiceSaysItsJournal(t *testing.T) {
	w := newWorld(t)
	w.failCommand["systemctl start example-provision.service"] = remote.Result{Code: 3}
	w.failCommand["journalctl -u example-provision.service -n 30"] = remote.Result{Output: "fomo-agents install: fatal: detected dubious ownership\n"}
	d, o := w.trial() // a live box's daemon start runs the same service first
	err := w.run(d, o)
	if err == nil || !strings.Contains(err.Error(), "the set-up under its service failed on the box (exit 3)") {
		t.Fatalf("error %v", err)
	}
	if !strings.Contains(w.said(), "the box said: fomo-agents install: fatal: detected dubious ownership") {
		t.Errorf("said %q", w.said())
	}
	if len(w.droplets) != 0 || len(w.fws) != 0 {
		t.Errorf("left %v and %v", w.droplets, w.fws)
	}
}

// A failed start of the pool's services names each unit that is not active, with its state and journal, and not the active ones.
func TestAFailedServiceStartNamesTheUnitThatIsNotActive(t *testing.T) {
	w := newWorld(t)
	w.failCommand["systemctl start example-nats "] = remote.Result{Code: 1}
	w.failCommand["systemctl show -p ActiveState -p Result -p ExecMainStatus example-pool"] = remote.Result{Output: "ActiveState=failed\nResult=exit-code\nExecMainStatus=2\n"}
	for _, unit := range []string{"example-nats", "example-cistore", "example-jobs", "example-needs-you"} {
		w.failCommand["systemctl show -p ActiveState -p Result -p ExecMainStatus "+unit] = remote.Result{Output: "ActiveState=active\nResult=success\nExecMainStatus=0\n"}
	}
	w.failCommand["journalctl -u example-pool -n 15"] = remote.Result{Output: "pool: no credentials\n"}
	err := w.run(w.deps(), start.Options{})
	if err == nil || !strings.Contains(err.Error(), "start the pool's services failed on the box (exit 1)") {
		t.Fatalf("error %v", err)
	}
	said := w.said()
	if !strings.Contains(said, "example-pool: failed/exit-code (exit 2)\nthe box said: pool: no credentials") {
		t.Errorf("said %q", said)
	}
	if strings.Contains(said, "example-nats:") || strings.Contains(strings.Join(w.commands, "\n"), "journalctl -u example-nats") {
		t.Errorf("an active unit was said: %q", said)
	}
	if len(w.droplets) != 0 || len(w.fws) != 0 {
		t.Errorf("left %v and %v", w.droplets, w.fws)
	}
}

// A live box's daemon that does not become active is named with its state and journal, and the box is still taken back.
func TestAFailedDaemonStartNamesTheUnitWithItsJournal(t *testing.T) {
	w := newWorld(t)
	w.failCommand["systemctl start example-daemon"] = remote.Result{Code: 1}
	w.failCommand["systemctl show -p ActiveState -p Result -p ExecMainStatus example-daemon"] = remote.Result{Output: "ActiveState=failed\nResult=exit-code\nExecMainStatus=1\n"}
	w.failCommand["journalctl -u example-daemon -n 15"] = remote.Result{Output: "daemon: no settings file\n"}
	err := w.run(w.deps(), start.Options{})
	if err == nil || !strings.Contains(err.Error(), "start the daemon failed on the box (exit 1)") {
		t.Fatalf("error %v", err)
	}
	if !strings.Contains(w.said(), "example-daemon: failed/exit-code (exit 1)\nthe box said: daemon: no settings file") {
		t.Errorf("said %q", w.said())
	}
	if len(w.droplets) != 0 || len(w.fws) != 0 {
		t.Errorf("left %v and %v", w.droplets, w.fws)
	}
}

package start_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/boxtest"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/cloud"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/start"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/tailnet"
	"github.com/efi0ng/efiongs-fomo/internal/tsauth"
)

// taggedTailscale records the tags keys are made with; its client may give two.
type taggedTailscale struct{ tags *[]string }

func (taggedTailscale) Token(context.Context) (tsauth.Token, error) {
	return tsauth.Token{Access: "access", Tags: []string{"tag:example-factory", "tag:example-product"}}, nil
}

func (f taggedTailscale) NewKeyWith(_ context.Context, _ tsauth.Token, tag, _ string, _ time.Duration) (string, error) {
	*f.tags = append(*f.tags, tag)
	return tsAuthKey, nil
}

// centralWorld is a computer with a box file and no project: not one file of a product's, and no default branch to ask for.
func centralWorld(t *testing.T) *world {
	t.Helper()
	w := newWorld(t)
	w.box = boxtest.Central(t)
	w.root, w.originHead = w.box.Root, ""
	w.values["RUNPOD_API_KEY_FOR_POOL"] = poolSecret
	w.write(w.deployKey(), deployText)
	return w
}

// boxCopyIsRootsAlone checks the box's copy of the box file: its text, root's, mode 600, in no folder of the daemon's user.
func boxCopyIsRootsAlone(t *testing.T, w *world) {
	t.Helper()
	if string(w.boxFiles[cibox.BoxCopy]) != boxtest.CentralText || w.boxModes[cibox.BoxCopy] != "600" {
		t.Errorf("the box's copy: mode %q, text %q", w.boxModes[cibox.BoxCopy], w.boxFiles[cibox.BoxCopy])
	}
	for _, folder := range []string{w.box.Folders.Home, w.box.Folders.App, w.box.Folders.Config, w.box.Pool.Dir} {
		if strings.HasPrefix(cibox.BoxCopy, folder+"/") {
			t.Errorf("the box's copy %s is in %s", cibox.BoxCopy, folder)
		}
	}
	for _, c := range w.commands {
		if strings.Contains(c, cibox.BoxCopy) && !strings.Contains(c, "chown root:root") {
			t.Errorf("the box's copy is not root's: %s", c)
		}
	}
}

func TestACentralTrialStartNeedsOnlyItsBoxFile(t *testing.T) {
	w := centralWorld(t)
	var tags []string
	d := w.deps()
	d.Folder, d.Tailscale = w.trialDir, taggedTailscale{&tags}
	if err := w.run(d, start.Options{Name: "factory-trial-t1"}); err != nil {
		t.Fatal(err, w.said())
	}
	boxCopyIsRootsAlone(t, w)
	all := strings.Join(w.commands, "\n")
	if len(w.callsOf("Archive")) != 0 || strings.Contains(all, "git clone") || strings.Contains(all, "REF=") {
		t.Errorf("the commands:\n%s", all)
	}
	// The fresh box has no Factory release: the pinned launcher is fetched, checked before it runs, and places the release,
	// whose provision (or the trial's own program) does the rest.
	script := provisioning(t, w)
	for _, want := range []string{`curl -fsSL -o "$app/.fomo-bin/fomo.new" https://example.test/fomo-linux-amd64`, `echo 0123abc"  $app/.fomo-bin/fomo.new" | sha256sum -c -`,
		`HOME=/srv/factory "$app/.fomo-bin/fomo" fomo-agents install "$app"`, "exec /root/ci-box-trial provision --trial; fi", `exec "$app/.fomo-bin/fomo" ci-box provision --trial`} {
		if !strings.Contains(script, want) {
			t.Errorf("the script lacks %s:\n%s", want, script)
		}
	}
	if string(w.boxFiles["/srv/factory/app/factory.toml"]) != cibox.CentralFactoryToml {
		t.Errorf("the app folder's factory.toml: %q", w.boxFiles["/srv/factory/app/factory.toml"])
	}
	if strings.Join(tags, ",") != "tag:example-factory" {
		t.Errorf("the key's tags %v", tags)
	}
	// Each product box's logins are made with the broker's and leave the pool's folder, the daemon user's, for root's.
	if inputs := strings.Join(w.inputs, "\n"); !strings.Contains(inputs, "broker-config --config /etc/pod-pool/pod-pool.toml --out /etc/pod-pool --product-box example-product\n"+
		"rm -rf /etc/efiongs-fomo/product-logins\nmkdir -p /etc/efiongs-fomo\nmv /etc/pod-pool/products /etc/efiongs-fomo/product-logins\n") {
		t.Errorf("the broker's script:\n%s", inputs)
	}
	if pool := string(w.boxFiles["/etc/pod-pool/pod-pool.toml"]); !strings.Contains(pool, `prefix = "factory-trialpods-t1-"`) {
		t.Errorf("the pool file:\n%s", pool)
	}
	if !strings.Contains(w.said(), "box ready: ssh root@"+boxIP) {
		t.Errorf("said:\n%s", w.said())
	}
}

// provisioning is the script that was sent to `bash -s` to provision the box.
func provisioning(t *testing.T, w *world) string {
	t.Helper()
	for _, in := range w.inputs {
		if strings.Contains(in, "ci-box provision") {
			return in
		}
	}
	t.Fatal("no provisioning script was sent")
	return ""
}

// A central Droplet's live start gives it the box file in place of a clone, and refuses a branch: there is no product's code to take.
func TestACentralLiveStartClonesNothingAndTakesNoBranch(t *testing.T) {
	w := centralWorld(t)
	if err := w.run(w.deps(), start.Options{Target: "main"}); err != start.ErrRefused || len(w.mutations()) != 0 {
		t.Fatalf("with --target: %v, said %q", err, w.said())
	}
	var tags []string
	d := w.deps()
	d.Tailscale = taggedTailscale{&tags}
	w.box = caretakerBox(t)
	w.root, d.Box = w.box.Root, w.box
	d.Home = w.home
	w.droplets = []cloud.Droplet{{ID: 5, Name: productBox, Status: "active"}} // up and answering: the start leaves it as it is
	w.values["CARETAKER_KEY_FILE"] = filepath.Join(w.home, "app.pem")
	w.write(filepath.Join(w.home, ".ssh", "example-private-deploy"), "private repository's key\n")
	if err := w.run(d, start.Options{}); err != nil {
		t.Fatal(err, w.said())
	}
	if strings.Contains(provisioning(t, w), "--trial\n") {
		t.Errorf("a live start provisions as a trial:\n%s", provisioning(t, w))
	}
	// Each product's caretaker App key has its own place on the box, and the secrets file names that place.
	if key := "/srv/factory/github-app-caretaker-example-product.pem"; string(w.boxFiles[key]) != appKeyText || !strings.Contains(string(w.boxFiles["/srv/factory/secrets.env"]), "CARETAKER_KEY_FILE="+key+"\n") {
		t.Errorf("the caretaker's key %q, the secrets file:\n%s", w.boxFiles[key], w.boxFiles["/srv/factory/secrets.env"])
	}
	// A private repository of the review desk's has its key sent like a product's.
	if key := string(w.boxFiles["/srv/factory/.ssh/repos/acme/private"]); key != "private repository's key\n" {
		t.Errorf("the review repository's key on the box: %q", key)
	}
	all := strings.Join(w.commands, "\n")
	if strings.Contains(all, "git clone") || !strings.Contains(all, "systemctl start factory-daemon") || string(w.boxFiles["/srv/factory/.ssh/repos/acme/project"]) != deployText {
		t.Errorf("the commands:\n%s", all)
	}
}

// caretakerBox is the box of a box file whose product has a map caretaker.
func caretakerBox(t *testing.T) *cibox.Box {
	t.Helper()
	private := "[[review.repo]]\nname = \"acme/private\"\nconfig = \"review.toml\"\ntemplate = \"docs/p.md\"\ndeploy_key = \".ssh/example-private-deploy\"\n\n[secrets]"
	b, err := cibox.CentralBox(strings.Replace(boxtest.CentralCaretakerText(), "[secrets]", private, 1), "central.toml", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// A box file refuses `stop --name` for a project's old box, so a central start that finds one says the command that
// ends it.
func TestARefusedCentralStartSaysHowToStopAProjectsOldBox(t *testing.T) {
	w := centralWorld(t)
	w.liveLogin, w.extraPeers = otherIP, []tailnet.Peer{peerAt("example-ci", otherIP)}
	want := "stop that one first (ci-box stop --config <its project's factory.toml> --name example-ci)"
	if err := w.run(w.deps(), start.Options{}); err != start.ErrRefused || !strings.Contains(w.said(), want) {
		t.Errorf("%v, %s", err, w.said())
	}
}

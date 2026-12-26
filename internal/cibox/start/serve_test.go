package start_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/boxtest"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/cloud"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/start"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/tailnet"
)

// A trial that serves is given the live box's keys and runs as the live one, under its own names; it starts only while
// no daemon this computer knows of serves the same repositories, and no live start goes on while it is up.
func TestATrialThatServesIsGivenTheKeysOnlyWhileNoOtherDaemonServes(t *testing.T) {
	const trial = "factory-trial-t1"
	servingWorld := func(t *testing.T) (*world, start.Deps, start.Options) {
		t.Helper()
		w := centralWorld(t)
		w.values["APP_CLIENT_ID"], w.values["RUNPOD_API_KEY_FOR_POOL"] = "id-1", poolSecret
		var tags []string
		d := w.deps()
		d.Folder, d.Tailscale = filepath.Join(w.liveDir, "trials", trial), taggedTailscale{&tags}
		return w, d, start.Options{Name: trial, Serve: true}
	}

	w, d, o := servingWorld(t)
	if err := w.run(d, o); err != nil {
		t.Fatal(err, w.said())
	}
	key := w.box.RepoKeys()[0]
	all := strings.Join(w.commands, "\n")
	for _, path := range []string{w.box.AppKey(), key.Key, key.Proof, cibox.ServingMark, w.box.SettingsFile()} {
		if _, ok := w.boxFiles[path]; !ok {
			t.Errorf("a serving trial was not given %s", path)
		}
	}
	if !strings.Contains(all, "systemctl start factory-daemon") || !strings.Contains(string(w.boxFiles[w.box.SecretsFile()]), "APP_KEY_FILE="+w.box.AppKey()) ||
		!strings.Contains(string(w.boxFiles["/etc/pod-pool/pod-pool.toml"]), `prefix = "factory-trialpods-t1-"`) || w.devPodCalls != 0 || !cibox.Serves(d.Folder) {
		t.Errorf("secrets %q, commands:\n%s", w.boxFiles[w.box.SecretsFile()], all)
	}
	for _, want := range []string{"lands pull requests of acme/project", "answers reviews for acme/factory", "No other daemon may serve them"} {
		if !strings.Contains(w.said(), want) {
			t.Errorf("not said: %q in\n%s", want, w.said())
		}
	}
	// The trial is up: the live start would be a second daemon of the same repositories.
	w.calls = nil
	live := w.deps()
	live.Tailscale = d.Tailscale
	if err := w.run(live, start.Options{}); err != start.ErrRefused || !strings.Contains(w.said(), "the serving trial "+trial+" is up") || len(w.mutations()) != 0 {
		t.Errorf("a live start beside it: %v, %s", err, w.said())
	}

	for name, c := range map[string]struct {
		change func(*world, *start.Options)
		want   string
	}{
		"a project's box up": {func(w *world, _ *start.Options) {
			w.liveLogin, w.extraPeers = otherIP, []tailnet.Peer{peerAt("example-ci", otherIP)}
		}, "ci-box stop --config <its project's factory.toml> --name example-ci"},
		"the live central up":  {func(w *world, _ *start.Options) { w.droplets = []cloud.Droplet{{ID: 1, Name: "example-factory"}} }, "example-factory is up"},
		"the live name":        {func(_ *world, o *start.Options) { o.Name = "" }, "--serve is for a box file's trial"},
		"a project's one box":  {func(w *world, o *start.Options) { w.box, o.Name = boxtest.Box(w.t), "example-trial-t1" }, "--serve takes a box file"},
		"no App key to be had": {func(w *world, _ *start.Options) { delete(w.values, "APP_CLIENT_ID"); w.appLogin = "other" }, "the GitHub App"},
	} {
		w, _, o := servingWorld(t)
		c.change(w, &o)
		d := w.deps()
		d.Folder = filepath.Join(w.liveDir, "trials", trial)
		if err := w.run(d, o); err != start.ErrRefused || !strings.Contains(w.said(), c.want) || len(w.mutations()) != 0 {
			t.Errorf("%s: %v, said %q, calls %v", name, err, w.said(), w.mutations())
		}
	}

	// A serving trial product box gets the deploy key and a real clone; its trial central Droplet must serve too.
	product := func(t *testing.T, serves, serve bool) (*world, error) {
		t.Helper()
		w, d, _, asked := productWorld(t, productSource(boxtest.ProductSettings))
		w.extraPeers = append(w.extraPeers, peerAt("factory-trial-c1", "100.64.0.55"))
		w.centralServes = serves
		err := w.run(d, start.Options{Product: productBox, Name: "factory-trial-p1", Central: "factory-trial-c1", Serve: serve})
		if err == nil && asked.Tree == serve {
			t.Errorf("serve %v: the tree asked for: %v", serve, asked.Tree)
		}
		return w, err
	}
	w, err := product(t, true, true)
	all = strings.Join(append(w.commands, w.inputs...), "\n")
	if _, keyed := w.boxFiles["/srv/box/.ssh/deploy"]; err != nil || !keyed || w.boxFiles[cibox.ServingMark] == nil || !strings.Contains(all, "git clone") || strings.Contains(all, "TAR:product") {
		t.Errorf("a serving product box: %v, %v\n%s", err, putPaths(w), w.said())
	}
	for serves, want := range map[bool]string{true: "give --serve", false: "was not started with --serve"} {
		if w, err := product(t, serves, !serves); err != start.ErrRefused || !strings.Contains(w.said(), want) || len(w.mutations()) != 0 {
			t.Errorf("central serves %v: %v, said %q", serves, err, w.said())
		}
	}
}

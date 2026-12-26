package start_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/boxtest"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/cloud"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/start"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/tailnet"
)

const productBox = "example-product"

// productWorld is a computer with a box file whose central Droplet is up, and the deps of a start of its product box.
func productWorld(t *testing.T, source start.ProductSource) (w *world, d start.Deps, tags *[]string, asked *start.ProductQuery) {
	t.Helper()
	w = centralWorld(t)
	w.droplets = []cloud.Droplet{{ID: 77, Name: "example-unrelated"}}
	w.extraPeers = []tailnet.Peer{peerAt("example-factory", otherIP)}
	tags, asked = &[]string{}, &start.ProductQuery{}
	d = w.deps()
	d.Folder, d.Tailscale = "", taggedTailscale{tags}
	d.Product = func(_ context.Context, q start.ProductQuery) (start.ProductSource, error) {
		*asked = q
		return source, nil
	}
	return w, d, tags, asked
}

func productSource(settings string) start.ProductSource {
	return start.ProductSource{Ref: "main", FactoryToml: boxtest.ProductFactoryToml, Settings: settings, Tree: []byte("TAR:product")}
}

func putPaths(w *world) []string {
	var paths []string
	for p := range w.boxFiles {
		paths = append(paths, p)
	}
	slices.Sort(paths)
	return paths
}

// A live product box is a Droplet of the product's size with the product's own tag, set up from the product's clone and
// the Factory's release. The secrets it is given are its deploy key, its own logins from the central Droplet and the
// pods' key, never the bucket's or a provider's; it gets no service of the central Droplet's, this computer keeps no
// login of it, and a start that fails destroys only the Droplet it made.
func TestAProductBoxStartsWithItsOwnTagAndOnlyItsOwnSecrets(t *testing.T) {
	// The product's factory.toml names a secret as its ready_key, which a box file's list may hold by mistake.
	source := productSource(boxtest.ProductSettings)
	source.FactoryToml = strings.Replace(source.FactoryToml, "spend_default", "ready_key = \"RUNPOD_API_KEY_FOR_POOL\"\nspend_default", 1)
	w, d, tags, asked := productWorld(t, source)
	w.box.Names.Box = append(w.box.Names.Box, "SPEND_CAP", "RUNPOD_API_KEY_FOR_POOL")
	w.values["SPEND_CAP"], w.values["PAGES_READER"] = "1.2", "reader@example.test"
	if err := w.run(d, start.Options{Product: "acme/project"}); err != nil {
		t.Fatal(err, w.said())
	}
	if strings.Join(*tags, ",") != "tag:example-product" || !slices.Equal(w.callsOf("CreateDroplet"), []string{productBox}) || w.droplets[1].SizeSlug != "s-2vcpu-4gb" {
		t.Errorf("tags %v, made %v", *tags, w.droplets)
	}
	if asked.KeyFile != w.deployKey() || asked.URL != "git@github.com:acme/project.git" || asked.Settings != "tools/box/product.toml" || asked.Tree {
		t.Errorf("the product was read with %+v", *asked)
	}
	creds, made := "/srv/factory/.config/efiongs-fomo-ci/", "/etc/efiongs-fomo/product-logins/example-product/"
	logins := map[string]string{
		"/etc/pod-pool/jobs.json": made + "jobs.json", "/etc/pod-pool/driver.json": made + "driver.json",
		creds + "jobcaller.json": made + "jobcaller.json", creds + "agent.json": made + "agent.json",
		creds + "pod-pool.toml": creds + "pod-pool.toml", creds + "agent_ssh_key": creds + "agent_ssh_key",
	}
	want := []string{"/etc/box-deploy.sha256", cibox.ProductCopy, "/srv/box/.ssh/deploy", "/srv/factory/.config/efiongs-fomo/host.toml",
		"/srv/factory/.ssh/known_hosts", "/srv/factory/app/factory.toml", "/etc/pod-pool/cistore.toml", "/srv/factory/settings.env"}
	for to, from := range logins {
		want = append(want, to)
		if got := string(w.boxFiles[to]); got != "login of "+from || w.boxModes[to] != "600" || !slices.Contains(w.commands, otherIP+" cat "+from) {
			t.Errorf("%s (mode %s): %q, want the central Droplet's %s", to, w.boxModes[to], got, from)
		}
	}
	slices.Sort(want)
	if got := putPaths(w); !slices.Equal(got, want) {
		t.Errorf("put on the box: %v, want %v", got, want)
	}
	if store := string(w.boxFiles["/etc/pod-pool/cistore.toml"]); store != "[broker]\nurl = \"nats://"+otherIP+":4222\"\ndriver_credentials = \"/etc/pod-pool/driver.json\"\n" {
		t.Errorf("the log store's settings, with no bucket key: %q", store)
	}
	// Of this computer's settings, only the one a job on this box reads and the box file lists.
	if got := string(w.boxFiles["/srv/factory/settings.env"]); got != "SPEND_CAP=1.2\n" || w.boxModes["/srv/factory/settings.env"] != "600" {
		t.Errorf("the box's settings: %q", got)
	}
	if note := string(w.boxFiles[cibox.ProductCopy]); !strings.Contains(note, `broker = "nats://`+otherIP+`:4222"`) || w.boxModes[cibox.ProductCopy] != "600" {
		t.Errorf("the box's note (mode %s):\n%s", w.boxModes[cibox.ProductCopy], note)
	}
	all := strings.Join(append(w.commands, w.inputs...), "\n")
	if !strings.Contains(all, "APP=/srv/factory/product") || !strings.Contains(all, "ci-box provision") || !strings.Contains(all, "systemctl start factory-jobs") {
		t.Errorf("the commands:\n%s", all)
	}
	for _, never := range []string{"broker-config", "ssh-keygen", "factory-daemon", "factory-pool", "factory-nats", poolSecret, logSecret, appKeyText} {
		if strings.Contains(all, never) {
			t.Errorf("a product box's start ran or sent %q", never)
		}
	}

	failed, d, _, _ := productWorld(t, productSource(boxtest.ProductSettings))
	failed.failCommand["systemctl start factory-jobs"] = remote.Result{Code: 1}
	if err := failed.run(d, start.Options{Product: productBox}); err == nil || !slices.Equal(failed.callsOf("DeleteDroplet"), []string{"4001"}) {
		t.Errorf("a failed start: %v, destroyed %v", err, failed.callsOf("DeleteDroplet"))
	}
}

// A trial product box takes a trial's names only, is sent the product's tree and no deploy key, takes its logins from
// its trial central Droplet and never belongs to the live one. A start that cannot be, a setting the product box's file
// may not hold or a central Droplet with no logins for the box among them, makes nothing.
func TestATrialProductBoxUsesOnlyTrialNamesAndARefusedStartMakesNothing(t *testing.T) {
	w, d, _, asked := productWorld(t, productSource(boxtest.ProductSettings))
	w.extraPeers = append(w.extraPeers, peerAt("factory-trial-c1", "100.64.0.55"))
	if err := w.run(d, start.Options{Product: productBox, Name: "factory-trial-p1", Central: "factory-trial-c1"}); err != nil {
		t.Fatal(err, w.said())
	}
	for _, kind := range []string{"EnsureTag", "CreateFirewall", "CreateDroplet"} {
		if !slices.Equal(w.callsOf(kind), []string{"factory-trial-p1"}) {
			t.Errorf("%s: %v", kind, w.callsOf(kind))
		}
	}
	if _, keyed := w.boxFiles["/srv/box/.ssh/deploy"]; keyed || !asked.Tree || !strings.Contains(string(w.boxFiles[cibox.ProductCopy]), "nats://100.64.0.55:4222") {
		t.Errorf("a trial's files: %v", putPaths(w))
	}
	if !slices.Contains(w.commands, "100.64.0.55 cat /etc/efiongs-fomo/product-logins/example-product/jobs.json") {
		t.Errorf("a trial's logins are not the trial central Droplet's:\n%s", strings.Join(w.commands, "\n"))
	}
	if all := strings.Join(append(w.commands, w.inputs...), "\n"); !strings.Contains(all, "TAR:product") || !strings.Contains(all, "ci-box provision --trial") || strings.Contains(all, "git clone") {
		t.Errorf("the commands:\n%s", all)
	}

	for name, c := range map[string]struct {
		o        start.Options
		settings string
		want     string
		noLogins bool
	}{
		"no such product":   {o: start.Options{Product: "other"}, want: `lists no product "other": its product boxes are example-product`},
		"the live central":  {o: start.Options{Product: productBox, Name: "factory-trial-p1", Central: "example-factory"}, want: "is not a trial name"},
		"no trial central":  {o: start.Options{Product: productBox, Name: "factory-trial-p1"}, want: "give --central"},
		"a target":          {o: start.Options{Product: productBox, Target: "main"}, want: "--target"},
		"central is down":   {o: start.Options{Product: productBox, Name: "factory-trial-p1", Central: "factory-trial-c9"}, want: "factory-trial-c9 is not on the tailnet"},
		"no logins":         {o: start.Options{Product: productBox}, want: "gave no logins for the product box example-product", noLogins: true},
		"a Factory setting": {o: start.Options{Product: productBox}, settings: boxtest.ProductSettings + "[users]\ndaemon = \"root\"\n", want: "unknown key users"},
	} {
		if c.settings == "" {
			c.settings = boxtest.ProductSettings
		}
		w, d, _, _ := productWorld(t, productSource(c.settings))
		if c.noLogins {
			w.failCommand["product-logins/example-product/jobs.json"] = remote.Result{Code: 1}
		}
		if err := w.run(d, c.o); err != start.ErrRefused || !strings.Contains(w.said(), c.want) || len(w.mutations()) != 0 {
			t.Errorf("%s: %v, said %q, calls %v", name, err, w.said(), w.mutations())
		}
	}
}

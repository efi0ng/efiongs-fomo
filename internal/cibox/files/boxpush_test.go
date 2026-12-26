package files_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/boxtest"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/files"
)

const (
	productKey = "/srv/factory/.ssh/repos/acme/project"
	keyProof   = "/etc/efiongs-fomo/deploy/acme/project.sha256"
	boxNote    = `repo = "acme/project"
box = "example-product"
settings = "tools/box/product.toml"
branch = "main"
broker = "nats://100.64.0.7:4222"
deploy_key = "/srv/product/deploy"
deploy_key_proof = "/etc/product-deploy.sha256"
`
)

// A changed box file goes to the box root's and mode 600; a copy that changed since it was read is left alone, and a box
// with no copy is given none. A central Droplet is first sent each product's deploy key and proof, and a product box that
// is up its own, at the places it says it keeps them.
func TestABoxPushWritesOnlyOverTheCopyItRead(t *testing.T) {
	for name, c := range map[string]struct {
		onBox, meanwhile, note string
		peers                  []string
		refused                bool
		want                   string
		writes                 []string
	}{
		"changed":            {onBox: "old\n", want: "rewritten; its next set-up reads it", writes: []string{productKey, keyProof, cibox.BoxCopy}},
		"the same":           {onBox: boxtest.CentralText, want: "unchanged", writes: []string{productKey, keyProof}},
		"changed since read": {onBox: "old\n", meanwhile: "another push\n", refused: true, want: "changed meanwhile; nothing was written", writes: []string{productKey, keyProof}},
		"not a central box":  {refused: true, want: "has no box file, so it is not a central Droplet"},
		"a product box up": {onBox: boxtest.CentralText, note: boxNote, peers: []string{"example-product"}, want: "deploy key sent to example-product",
			writes: []string{productKey, keyProof, "/srv/product/deploy", "/etc/product-deploy.sha256"}},
		"a box that is not the product's": {onBox: boxtest.CentralText, peers: []string{"example-product"}, want: "is not acme/project's product box: no key was sent to it", writes: []string{productKey, keyProof}},
	} {
		r := newRig(t)
		r.cibox = boxtest.Central(t)
		r.box.files = map[string]string{}
		if c.onBox != "" {
			r.box.files[cibox.BoxCopy] = c.onBox
		}
		if c.note != "" {
			r.box.files[cibox.ProductCopy] = c.note
		}
		d := r.deps()
		d.Home, d.Tailnet = r.home, onlineBox{append([]string{"example-factory"}, c.peers...)}
		if err := os.MkdirAll(filepath.Join(r.home, ".ssh"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(r.home, filepath.FromSlash(cibox.DefaultDeployKeyFile)), []byte("sentinel-deploy\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if c.meanwhile != "" { // the other push comes as this one writes the box file
			r.box.beforeFile = func(path string) {
				if path == cibox.BoxCopy {
					r.box.files[cibox.BoxCopy] = c.meanwhile
				}
			}
		}
		err := files.PushBox(context.Background(), d, "example-factory")
		var wrote []string
		for _, w := range r.box.writes {
			wrote = append(wrote, w.path)
			want := map[string][2]string{cibox.BoxCopy: {"root", "600"}, productKey: {"factory", "600"}, keyProof: {"root", "644"},
				"/srv/product/deploy": {"factory", "600"}, "/etc/product-deploy.sha256": {"root", "644"}}[w.path]
			if w.owner != want[0] || w.mode != want[1] {
				t.Errorf("%s: wrote %s as %s %s", name, w.path, w.owner, w.mode)
			}
		}
		if errors.Is(err, files.ErrRefused) != c.refused || !strings.Contains(r.said(), c.want) || strings.Join(wrote, " ") != strings.Join(c.writes, " ") {
			t.Errorf("%s: %v, said %q, writes %v", name, err, r.said(), wrote)
		}
		if strings.Contains(r.said(), "sentinel") {
			t.Errorf("%s: a key was said: %s", name, r.said())
		}
		if c.meanwhile != "" && r.box.files[cibox.BoxCopy] != c.meanwhile {
			t.Errorf("%s: the other push's file was written over", name)
		}
	}
}

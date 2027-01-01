package start_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/start"
	"github.com/efi0ng/efiongs-fomo/internal/computers"
)

// Claim: a start with a list gives the new server every listed key: the list is there for the broker's config, which is
// asked to take it, and the pool puts each ssh key on its pods. A list that cannot be read stops the start first.
func TestAStartGivesTheNewServerEveryListedKey(t *testing.T) {
	var list computers.List
	for _, name := range []string{"one", "two"} {
		c, err := computers.MakeKeys(t.TempDir(), name)
		if err != nil {
			t.Fatal(err)
		}
		list = append(list, c)
	}
	text, err := list.Text()
	if err != nil {
		t.Fatal(err)
	}
	w := newWorld(t)
	w.write(filepath.Join(w.root, computers.FileName), text)
	d := w.deps()
	d.Folder = w.trialDir
	if err := w.run(d, start.Options{Name: "factory-trial-t1"}); err != nil {
		t.Fatal(err, w.said())
	}
	if string(w.boxFiles[cibox.ComputersCopy]) != text {
		t.Errorf("the box's list:\n%s", w.boxFiles[cibox.ComputersCopy])
	}
	if inputs := strings.Join(w.inputs, "\n"); !strings.Contains(inputs, "--product-box example-product --computers /etc/efiongs-fomo/computers.toml\n") {
		t.Errorf("the broker's script:\n%s", inputs)
	}
	pool := string(w.boxFiles["/etc/pod-pool/pod-pool.toml"])
	for _, key := range list.SSHKeys() {
		if !strings.Contains(pool, key) {
			t.Errorf("the pool file lacks %s:\n%s", key, pool)
		}
	}

	w = newWorld(t)
	w.write(filepath.Join(w.root, computers.FileName), "[[computer]]\nname = \"one\"\n")
	d = w.deps()
	d.Folder = w.trialDir
	if err := w.run(d, start.Options{Name: "factory-trial-t1"}); err == nil || len(w.mutations()) != 0 {
		t.Errorf("an unusable list: %v, %v", err, w.mutations())
	}
}

package launch

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/boxtest"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/settings"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

// The words take the box file's product boxes only where its central Droplet is the Monitor's, and its buttons then run from the
// first listed project's checkout. A box file that cannot be read is told to the readings, not taken as none.
func TestTheBoxFilesProductBoxesReachTheWordsOnlyForItsOwnDroplet(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"HOME", "XDG_CONFIG_HOME", "AppData"} {
		t.Setenv(name, dir)
	}
	boxFile := filepath.Join(dir, "central.toml")
	machine, err := cibox.MachineFile()
	if err != nil {
		t.Fatal(err)
	}
	for path, text := range map[string]string{boxFile: boxtest.CentralText, machine: "box_file = '" + boxFile + "'\n"} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil || os.WriteFile(path, []byte(text), 0o600) != nil {
			t.Fatal(path, err)
		}
	}
	box := boxtest.Central(t)
	checkout := t.TempDir()
	if err := os.WriteFile(filepath.Join(checkout, "factory.toml"), []byte("[plan]\nworktrees = \"../trees\"\nbase = \"main\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	listed := []settings.Project{{Name: "alpha", Repository: "example-org/alpha", Checkout: checkout, Landing: new(bool)}}
	for droplet, want := range map[string]string{box.Droplet.Name: box.Droplet.Name, "another-droplet": ""} {
		w := wire(settings.Settings{Droplet: droplet, Projects: listed}, Config{}, "monitor", filepath.Join(dir, "logs"), dir)
		if runsFrom := map[bool]string{true: "alpha"}[want != ""]; w.setup.BoxProject != runsFrom || w.commands.BoxProject != runsFrom {
			t.Errorf("%s: the buttons run from %q and %q, want %q", droplet, w.setup.BoxProject, w.commands.BoxProject, runsFrom)
		}
		var products []string
		if want != "" {
			products = []string{box.Central.Products[0].Box}
		}
		if w.setup.CentralBox != want || !slices.Equal(w.setup.ProductBoxes, products) {
			t.Errorf("%s: central %q, product boxes %q", droplet, w.setup.CentralBox, w.setup.ProductBoxes)
		}
	}
	if err := os.WriteFile(boxFile, []byte("not a box file"), 0o600); err != nil {
		t.Fatal(err)
	}
	w := wire(settings.Settings{Droplet: box.Droplet.Name}, Config{}, "monitor", filepath.Join(dir, "logs"), dir)
	i := slices.IndexFunc(w.sources, func(s sources.Scheduled) bool { return s.Source.Name() == "pod_records" })
	if i < 0 || !sources.ReadSafely(w.sources[i].Source).CantTell {
		t.Error("an unreadable box file does not read \"can't tell\"")
	}
}

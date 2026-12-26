package launch

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/boxtest"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/settings"
)

// The words take the box file's product boxes only where its central Droplet is the Monitor's.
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
	for droplet, want := range map[string]string{box.Droplet.Name: box.Droplet.Name, "another-droplet": ""} {
		w := wire(settings.Settings{Droplet: droplet}, Config{}, "monitor", filepath.Join(dir, "logs"), dir)
		var products []string
		if want != "" {
			products = []string{box.Central.Products[0].Box}
		}
		if w.setup.CentralBox != want || !slices.Equal(w.setup.ProductBoxes, products) {
			t.Errorf("%s: central %q, product boxes %q", droplet, w.setup.CentralBox, w.setup.ProductBoxes)
		}
	}
}

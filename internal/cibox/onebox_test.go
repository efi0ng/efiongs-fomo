package cibox_test

import (
	"path/filepath"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/boxtest"
)

// What only the one box does, which goes with it: with no ci-box file, or with --config, a product's settings are read.
func TestWithNoMachineFileOrWithConfigAProductsSettingsAreRead(t *testing.T) {
	home := t.TempDir()
	for _, name := range []string{"HOME", "XDG_CONFIG_HOME", "AppData"} {
		t.Setenv(name, home)
	}
	project := boxtest.Project(t)
	open := func(config string) string {
		t.Helper()
		box, err := cibox.Open("", config, project)
		if err != nil {
			t.Fatal(err)
		}
		return box.Droplet.Name
	}
	if got := open(""); got != "example-ci" {
		t.Errorf("with no ci-box file: %s", got)
	}
	machine, err := cibox.MachineFile()
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, machine, "box_file = '"+filepath.Join(home, "named.toml")+"'\n")
	if got := open(filepath.Join(project, "factory.toml")); got != "example-ci" {
		t.Errorf("--config: %s", got)
	}
}

// A product's settings file still loads the keys a box file refuses.
func TestTheOneBoxsSettingsFileStillLoadsTheKeysABoxFileRefuses(t *testing.T) {
	if s, err := cibox.Parse(boxtest.Text, "box.toml"); err != nil || s.Users.Daemon != "ci" || len(s.Jobs) == 0 {
		t.Errorf("a product's settings file with those keys: %v", err)
	}
}

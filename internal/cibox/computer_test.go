package cibox_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/boxtest"
)

// The computer's values come from the files its .env names, a later file winning, and the process environment wins over
// all; a missing file adds nothing, and a refusal for a value that is not set names the key, never a value.
func TestTheComputersValuesComeFromTheFilesItsEnvNamesAndNoRefusalShowsOne(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	write := func(path, text string) {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(root, ".env"), "SECRETS_FILES="+filepath.Join(home, "a.env")+";"+filepath.Join(home, "b.env")+";"+filepath.Join(home, "gone.env")+"\nSETTINGS_FILE="+filepath.Join(home, "s.env")+"\n")
	write(filepath.Join(home, "a.env"), "KEY_A=from-a\nKEY_B=from-a\n")
	write(filepath.Join(home, "b.env"), "KEY_B=from-b\nDIGITAL_OCEAN_ADMIN_API_KEY=sentinel-do-key\n")
	write(filepath.Join(home, "s.env"), "KEY_S=setting\nKEY_A=setting-loses\n")
	box := boxtest.Central(t)
	c, err := box.Computer(cibox.Where{Root: root, Home: home, GOOS: "linux", Environ: []string{"KEY_A=from-process", "EMPTY="}})
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"KEY_A": "from-process", "KEY_B": "from-b", "KEY_S": "setting", "NOPE": ""} {
		if got := c.Get(name); got != want {
			t.Errorf("%s is %q, want %q", name, got, want)
		}
	}
	if _, err := c.Require("NOPE"); err == nil || !strings.Contains(err.Error(), "NOPE") {
		t.Errorf("a key that is not set is refused as %v", err)
	}
	// A line that is not KEY=VALUE is refused by its number, never its text (it may be a secret).
	write(filepath.Join(home, "b.env"), "sentinel-a-secret-on-a-bad-line\n")
	_, err = box.Computer(cibox.Where{Root: root, Home: home, GOOS: "linux"})
	if err == nil || strings.Contains(err.Error(), "sentinel") || !strings.Contains(err.Error(), "line 1") {
		t.Errorf("a bad line is refused as %v", err)
	}
}

// This computer's CI logins are in the Factory's ci folder; the older folder (a central Droplet's is the Factory's own default name) is used while it is
// there and the new one is not, and nothing is made or moved.
func TestThePCsCILoginsAreTheFactorysFolderUnlessTheOlderOneIsThereAlone(t *testing.T) {
	box := boxtest.Central(t)
	home := t.TempDir()
	w := cibox.Where{Root: t.TempDir(), Home: home, GOOS: "linux", Environ: []string{"XDG_CONFIG_HOME=" + filepath.Join(home, "cfg")}}
	fresh, old := filepath.Join(home, "cfg", "efiongs-fomo", "ci"), filepath.Join(home, "cfg", cibox.DefaultPCFolder)
	if got := box.Credentials(w); got != fresh {
		t.Errorf("with neither folder the logins are in %q, want %q", got, fresh)
	}
	if err := os.MkdirAll(old, 0o700); err != nil {
		t.Fatal(err)
	}
	if got := box.Credentials(w); got != old {
		t.Errorf("with only the older folder the logins are in %q, want %q", got, old)
	}
	if got, want := box.CredentialsFor(w, "factory-trial-1"), filepath.Join(old, "trials", "factory-trial-1"); got != want {
		t.Errorf("a trial's logins are in %q, want %q", got, want)
	}
	if err := os.MkdirAll(fresh, 0o700); err != nil {
		t.Fatal(err)
	}
	if got := box.Credentials(w); got != fresh {
		t.Errorf("with both folders the logins are in %q, want %q", got, fresh)
	}
	if _, err := os.Stat(filepath.Join(old, "ci")); err == nil {
		t.Error("something was made in the older folder")
	}
}

package local

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/machinedir"
)

func loadWith(t *testing.T, extra string) Config {
	t.Helper()
	d := t.TempDir()
	for k, v := range map[string]string{"HOME": d, "USERPROFILE": d, "LOCALAPPDATA": filepath.Join(d, "local"),
		"XDG_CONFIG_HOME": filepath.Join(d, "config"), "XDG_CACHE_HOME": filepath.Join(d, "cache")} {
		t.Setenv(k, v)
	}
	path := filepath.Join(d, "needs-you.toml")
	if err := os.WriteFile(path, []byte("source = \"pc.main\"\n"+extra), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := LoadComputerConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestStateFolderIsTheFactorysUnlessSetOrTheOldOneIsAllThereIs(t *testing.T) {
	c := loadWith(t, "")
	state, _ := machinedir.Current().State("needs-you")
	if want := filepath.Join(state, "pc.main"); c.StateDir != want {
		t.Errorf("default %q, want %q", c.StateDir, want)
	}
	if c := loadWith(t, "state_dir = \"mine\"\n"); c.StateDir != "mine" {
		t.Errorf("the setting gave %q", c.StateDir)
	}

	// The old place (the user's cache folder) is kept while it exists and the new one does not.
	d := t.TempDir()
	t.Setenv("HOME", d)
	t.Setenv("USERPROFILE", d)
	t.Setenv("LOCALAPPDATA", filepath.Join(d, "local"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(d, "config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(d, "cache"))
	cache, err := os.UserCacheDir()
	if err != nil {
		t.Skip("no cache folder")
	}
	old := filepath.Join(cache, "needs-you", "pc.main")
	os.MkdirAll(old, 0o700)
	if got := oldStateDir("pc.main"); got != old {
		t.Fatalf("old place %q, want %q", got, old)
	}
	path := filepath.Join(d, "n.toml")
	os.WriteFile(path, []byte("source = \"pc.main\"\n"), 0o600)
	if c, _ := LoadComputerConfig(path); c.StateDir != old {
		t.Errorf("with the old folder present: %q, want %q", c.StateDir, old)
	}
}

// Claim: the Factory's address and login are defaults only together: neither goes beside one somebody set.
func TestTheFactorysLoginNeverGoesToAnAddressSomebodySet(t *testing.T) {
	folder := t.TempDir()
	for name, text := range map[string]string{"pod-pool.toml": "[broker]\nurl = \"nats://factory:4222\"\n", "owner.json": "{}"} {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for set, want := range map[[2]string][2]string{
		{"", ""}:                     {"nats://factory:4222", filepath.Join(folder, "owner.json")},
		{"nats://theirs:4222", ""}:   {"nats://theirs:4222", ""},
		{"", "their-login.json"}:     {"", "their-login.json"},
		{"nats://theirs:4222", "my"}: {"nats://theirs:4222", "my"},
	} {
		var c Config
		c.Broker.URL, c.Broker.CredentialsFile = set[0], set[1]
		c.FromCI(folder)
		if got := [2]string{c.Broker.URL, c.Broker.CredentialsFile}; got != want {
			t.Errorf("from %q: %q", set, got)
		}
	}
}

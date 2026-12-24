package machinedir

import (
	"os"
	"path/filepath"
	"testing"
)

func fake(goos string, env map[string]string) System {
	return System{GOOS: goos, Getenv: func(k string) string { return env[k] }, Home: func() (string, error) { return filepath.Join("h", "me"), nil }}
}

func TestEachSystemHasItsBaseSubfoldersAndCacheFolder(t *testing.T) {
	j := filepath.Join
	root := t.TempDir()
	for _, c := range []struct {
		name, goos  string
		env         map[string]string
		base, cache string
		cacheSub    string
	}{
		{"windows", "windows", map[string]string{"LOCALAPPDATA": "l"}, j("l", "efiongs-fomo"), j("l", "efiongs-fomo", "cache"), j("l", "efiongs-fomo", "cache", "agents")},
		{"windows without LOCALAPPDATA", "windows", nil, j("h", "me", "AppData", "Local", "efiongs-fomo"), j("h", "me", "AppData", "Local", "efiongs-fomo", "cache"), j("h", "me", "AppData", "Local", "efiongs-fomo", "cache", "agents")},
		{"mac", "darwin", map[string]string{"LOCALAPPDATA": "l", "XDG_CONFIG_HOME": "x"}, j("h", "me", "Library", "Application Support", "efiongs-fomo"), j("h", "me", "Library", "Caches", "efiongs-fomo"), j("h", "me", "Library", "Caches", "efiongs-fomo", "agents")},
		{"linux", "linux", nil, j("h", "me", ".config", "efiongs-fomo"), j("h", "me", ".cache", "efiongs-fomo"), j("h", "me", ".cache", "efiongs-fomo", "agents")},
		{"linux with XDG", "linux", map[string]string{"XDG_CONFIG_HOME": j(root, "c"), "XDG_CACHE_HOME": j(root, "k")}, j(root, "c", "efiongs-fomo"), j(root, "k", "efiongs-fomo"), j(root, "k", "efiongs-fomo", "agents")},
		{"linux with a relative XDG is ignored", "linux", map[string]string{"XDG_CONFIG_HOME": "c", "XDG_CACHE_HOME": "k"}, j("h", "me", ".config", "efiongs-fomo"), j("h", "me", ".cache", "efiongs-fomo"), j("h", "me", ".cache", "efiongs-fomo", "agents")},
	} {
		s := fake(c.goos, c.env)
		got := map[string]func() (string, error){
			"base": s.Base, "cache": func() (string, error) { return s.Cache("") }, "cache/agents": func() (string, error) { return s.Cache("agents") },
			"secrets": s.Secrets, "logins": s.Logins, "ci": s.CI, "backup": s.Backup, "keys": s.Keys,
			"state": func() (string, error) { return s.State("") }, "state/monitor": func() (string, error) { return s.State("monitor") },
		}
		want := map[string]string{"base": c.base, "cache": c.cache, "cache/agents": c.cacheSub,
			"secrets": j(c.base, "secrets"), "logins": j(c.base, "logins"), "ci": j(c.base, "ci"), "backup": j(c.base, "backup"), "keys": j(c.base, "keys"),
			"state": j(c.base, "state"), "state/monitor": j(c.base, "state", "monitor")}
		for k, f := range got {
			if p, err := f(); err != nil || p != want[k] {
				t.Errorf("%s %s: %q %v, want %q", c.name, k, p, err, want[k])
			}
		}
	}
	if _, err := (System{GOOS: "linux", Getenv: func(string) string { return "" }, Home: func() (string, error) { return "", os.ErrNotExist }}).Base(); err == nil {
		t.Error("a system with no home folder gave a base")
	}
}

func TestPreferUsesTheOldFolderOnlyWhileItExistsAndTheNewOneDoesNot(t *testing.T) {
	d := t.TempDir()
	oldDir, newDir := filepath.Join(d, "old"), filepath.Join(d, "new")
	if got := Prefer(newDir, oldDir); got != newDir {
		t.Errorf("neither exists: %q", got)
	}
	os.Mkdir(oldDir, 0o700)
	if got := Prefer(newDir, oldDir); got != oldDir {
		t.Errorf("only the old exists: %q", got)
	}
	os.Mkdir(newDir, 0o700)
	if got := Prefer(newDir, oldDir); got != newDir {
		t.Errorf("both exist: %q", got)
	}
	if got := Prefer(newDir, ""); got != newDir {
		t.Errorf("no old place: %q", got)
	}
	if entries, _ := os.ReadDir(oldDir); len(entries) != 0 {
		t.Error("the rule wrote into the old folder")
	}
}

// The host file sits beside secrets, not in it; the machine-wide place is read after the user's.
func TestHostFilesAreBesideSecretsThenMachineWide(t *testing.T) {
	j := filepath.Join
	for _, c := range []struct {
		goos string
		env  map[string]string
		want []string
	}{
		{"linux", nil, []string{j("h", "me", ".config", "efiongs-fomo", "host.toml"), j("/etc", "efiongs-fomo", "host.toml")}},
		{"darwin", nil, []string{j("h", "me", "Library", "Application Support", "efiongs-fomo", "host.toml"), j("/etc", "efiongs-fomo", "host.toml")}},
		{"windows", map[string]string{"LOCALAPPDATA": "l", "ProgramData": "p"}, []string{j("l", "efiongs-fomo", "host.toml"), j("p", "efiongs-fomo", "host.toml")}},
	} {
		got := fake(c.goos, c.env).HostFiles()
		if len(got) != 2 || got[0] != c.want[0] || got[1] != c.want[1] {
			t.Errorf("%s: %v, want %v", c.goos, got, c.want)
		}
	}
}

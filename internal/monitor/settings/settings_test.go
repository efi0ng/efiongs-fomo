package settings

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/machinedir"
)

// Claim: the file is read as written, with `~` and %NAME% expanded; an unknown key, a relative path or a project missing a key is
// refused by name, and a key the file leaves out is allowed.
func TestLoadReadsTheFileAndRefusesWhatIsWrongByName(t *testing.T) {
	home := t.TempDir()
	root := filepath.ToSlash(home)
	env := Env{Environ: []string{"DATA=" + root + "/data"}, Home: home}
	const project = "[[project]]\nname = \"a\"\nrepository = \"example-org/a\"\ncheckout = \"~/a\"\nlanding = false\n"
	load := func(text string) (Settings, error) {
		path := filepath.Join(t.TempDir(), "monitor.toml")
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return Load(path, env)
	}

	s, err := load("login_folder = \"%DATA%/logins\"\nsecrets_files = [\"~/one.env\"]\n[daily_limits]\nspend_usd = 5\n" + project)
	if err != nil {
		t.Fatal(err)
	}
	if s.LoginFolder != root+"/data/logins" || s.SecretsFiles[0] != home+"/one.env" || s.Projects[0].Checkout != home+"/a" || s.DailyLimits.Spend != 5 || *s.Projects[0].Landing {
		t.Errorf("read as %+v", s)
	}
	if _, err := load(project); err != nil {
		t.Errorf("a file with only a project: %v", err)
	}

	for name, bad := range map[string]struct{ text, want string }{
		"an unknown key":       {"login_folders = \"x\"\n" + project, "login_folders"},
		"an unknown key below": {"[daily_limits]\nmodel_usdd = 1\n" + project, "model_usdd"},
		"a relative path":      {"login_folder = \"logins\"\n" + project, "login_folder: is not an absolute path"},
		"no projects":          {"droplet = \"x\"\n", "project"},
		"no landing":           {strings.Replace(project, "landing = false\n", "", 1), "project a: landing is missing"},
		"no checkout":          {strings.Replace(project, "checkout = \"~/a\"\n", "", 1), "project a: checkout is missing"},
		"a bad repository":     {strings.Replace(project, "example-org/a", "example-org", 1), "project a: repository is not owner/name"},
		"a path as identity":   {project + "identity = \"../x\"\n", "project a: identity: FOMO_IDENTITY is a name, not a path"},
		"a negative limit":     {"[daily_limits]\nspend_usd = -1\n" + project, "daily_limits"},
	} {
		if _, err := load(bad.text); err == nil || !strings.Contains(err.Error(), bad.want) {
			t.Errorf("%s: %v, want %q", name, err, bad.want)
		}
	}
	// The refusal names the settings file and never the value.
	path := filepath.Join(t.TempDir(), "monitor.toml")
	if err := os.WriteFile(path, []byte(project+"identity = \"../x\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path, env); err == nil || !strings.Contains(err.Error(), path) || strings.Contains(err.Error(), "../x") {
		t.Errorf("a path as identity: %v must name %s and not the value", err, path)
	}
}

// Claim: a file with none of the three keys loads with no error where none of the Factory's folders exist, names the base's
// logins folder, its settings and secrets files and its CI folder as defaults, and a key the file does give is not marked.
func TestLoadFillsTheThreeKeysFromTheFactorysFoldersWhenTheFileLeavesThemOut(t *testing.T) {
	home := t.TempDir()
	env := Env{Home: home, Environ: []string{"FOMO_IDENTITY=eva"}}
	base, _ := machinedir.System{GOOS: runtime.GOOS, Getenv: machinedir.Lookup(runtime.GOOS, env.Environ), Home: func() (string, error) { return home, nil }}.Base()
	const project = "[[project]]\nname = \"a\"\nrepository = \"example-org/a\"\ncheckout = \"~/a\"\nlanding = false\n"
	load := func(text string) Settings {
		path := filepath.Join(t.TempDir(), "monitor.toml")
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		s, err := Load(path, env)
		if err != nil {
			t.Fatalf("no folders: %v", err)
		}
		return s
	}
	s := load(project)
	want := []string{filepath.Join(base, "secrets", "settings.env"), filepath.Join(base, "secrets", "secrets.env"), filepath.Join(base, "secrets", "secrets.eva.env"), filepath.Join(base, "secrets", "settings.eva.env")}
	if s.LoginFolder != filepath.Join(base, "logins") || s.BrokerLoginFolder != filepath.Join(base, "ci") || strings.Join(s.SecretsFiles, "|") != strings.Join(want, "|") ||
		!s.Default.LoginFolder || !s.Default.BrokerLoginFolder || !s.Default.SecretsFiles {
		t.Errorf("defaults read as %+v", s)
	}
	blank := load("login_folder = \"\"\nsecrets_files = []\nbroker_login_folder = \"\"\n" + project)
	if blank.LoginFolder != "" || len(blank.SecretsFiles) != 0 || blank.BrokerLoginFolder != "" || blank.Default != (Defaults{}) {
		t.Errorf("keys written empty read as %+v", blank)
	}
	given := load("login_folder = \"" + filepath.ToSlash(home) + "/l\"\nsecrets_files = [\"~/one.env\"]\n" + project)
	if given.Default.LoginFolder || given.Default.SecretsFiles || !given.Default.BrokerLoginFolder || given.LoginFolder != filepath.ToSlash(home)+"/l" {
		t.Errorf("given keys read as %+v", given)
	}
}

// A refused file never has its value in the refusal: a value in monitor.toml can be a secret, and the refusal reaches the update's log.
func TestAParseErrorNamesTheFileLineAndKeyNeverTheValue(t *testing.T) {
	const value = "9976238772543769345627975331597"
	file := filepath.Join(t.TempDir(), "monitor.toml")
	if err := os.WriteFile(file, []byte("secrets_files = "+value+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Load(file, Env{})
	if err == nil || strings.Contains(err.Error(), value) || !strings.Contains(err.Error(), "line 1") || !strings.Contains(err.Error(), "secrets_files") {
		t.Errorf("got %v", err)
	}
}

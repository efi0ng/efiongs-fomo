package secretfile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fixture is a home with the Factory's secrets folder on Linux (XDG_CONFIG_HOME unset), and a checkout.
type fixture struct {
	t              *testing.T
	home, checkout string
}

func newFixture(t *testing.T) *fixture {
	root := t.TempDir()
	return &fixture{t: t, home: filepath.Join(root, "home"), checkout: filepath.Join(root, "checkout")}
}

func (f *fixture) base(name, text string) {
	f.write(filepath.Join(f.home, ".config", "efiongs-fomo", "secrets", name), text)
}
func (f *fixture) project(name, text string) string {
	return f.write(filepath.Join(f.home, "project", name), text)
}
func (f *fixture) dotEnv(text string) { f.write(filepath.Join(f.checkout, ".env"), text) }

func (f *fixture) write(path, text string) string {
	f.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		f.t.Fatal(err)
	}
	return path
}

func (f *fixture) resolve(src Source) (*Values, error) {
	src.Checkout, src.Home, src.GOOS = f.checkout, f.home, "linux"
	return Resolve(src)
}

// Later wins: the base's files, the checkout's .env, the project's files (settings, then secrets), the environment.
// A stale key in a .env never beats a project file's, and a project file never beats the environment.
func TestEachLayerBeatsTheOnesBeforeIt(t *testing.T) {
	f := newFixture(t)
	f.base("settings.env", "K1=base-settings\nK2=base-settings\nK3=base-settings\nK4=base-settings\nK5=base-settings\nK6=base-settings\nK7=base-settings\n")
	f.base("secrets.env", "K2=base-secrets\nK3=base-secrets\nK4=base-secrets\nK5=base-secrets\nK6=base-secrets\nK7=base-secrets\n")
	f.base("secrets.alice.env", "K3=base-identity\nK4=base-identity\nK5=base-identity\nK6=base-identity\nK7=base-identity\n")
	f.base("settings.alice.env", "K3=identity-settings\nK4=identity-settings\n")
	s1, s2 := f.project("settings1.env", "K4=project-settings1\nK5=project-settings1\nK6=project-settings1\nK7=project-settings1\n"), f.project("settings2.env", "K5=project-settings2\nK6=project-settings2\nK7=project-settings2\n")
	sec := f.project("secrets.env", "K6=project-secrets\nK7=project-secrets\n")
	f.dotEnv("FOMO_IDENTITY=alice\nSETTINGS_FILE=" + s1 + ";" + s2 + "\nSECRETS_FILES=" + sec + "\nK4=stale-dotenv\nK3=dotenv\nK5=stale-dotenv\nK6=stale-dotenv\n")
	got, err := f.resolve(Source{Environ: []string{"K7=environment"}})
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"K1": "base-settings", "K2": "base-secrets", "K3": "dotenv", "K4": "project-settings1",
		"K5": "project-settings2", "K6": "project-secrets", "K7": "environment", "NOPE": "",
	} {
		if v := got.Get(name); v != want {
			t.Errorf("%s is %q, want %q", name, v, want)
		}
	}
	// The identity's files beat secrets.env when no .env key says otherwise.
	f.dotEnv("FOMO_IDENTITY=alice\n")
	if got, _ = f.resolve(Source{}); got.Get("K3") != "identity-settings" || got.Get("K5") != "base-identity" {
		t.Errorf("K3 is %q and K5 %q, want the identity's settings and secrets files", got.Get("K3"), got.Get("K5"))
	}
	// A project's default settings file is read when SETTINGS_FILE is not set, and is left out when it is.
	def := f.project("default.env", "K1=default-settings\n")
	if got, _ = f.resolve(Source{DefaultSettings: def}); got.Get("K1") != "default-settings" {
		t.Errorf("K1 is %q, want the default settings file's", got.Get("K1"))
	}
	if got, _ = f.resolve(Source{DefaultSettings: def, Environ: []string{"SETTINGS_FILE=" + s1}}); got.Get("K1") != "base-settings" {
		t.Errorf("K1 is %q, want the base's when SETTINGS_FILE is set", got.Get("K1"))
	}
	// A relative path the .env names is the checkout's file, whatever the current folder.
	f.write(filepath.Join(f.checkout, "rel-settings.env"), "K1=relative-settings\n")
	f.write(filepath.Join(f.checkout, "rel-secrets.env"), "K2=relative-secrets\n")
	f.dotEnv("SETTINGS_FILE=rel-settings.env\nSECRETS_FILES=rel-secrets.env\n")
	if got, _ = f.resolve(Source{}); got.Get("K1") != "relative-settings" || got.Get("K2") != "relative-secrets" {
		t.Errorf("K1 is %q and K2 %q, want the checkout's relative files", got.Get("K1"), got.Get("K2"))
	}
}

// One rule for every layer and pointer: an empty value is unset and replaces nothing.
func TestAnEmptyValueIsUnsetAndReplacesNothing(t *testing.T) {
	f := newFixture(t)
	f.base("secrets.env", "A=base\nB=base\nC=base\nD=base\n")
	sec := f.project("secrets.env", "A=\n")
	f.dotEnv("B=\nSECRETS_FILES=" + sec + "\n")
	got, err := f.resolve(Source{Environ: []string{"C=", "SECRETS_FILES="}})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"A", "B", "C", "D"} {
		if v := got.Get(name); v != "base" {
			t.Errorf("%s is %q, want the base's", name, v)
		}
	}
	// An empty SECRETS_FILES in the environment is unset, so the .env's pointer still names the project's file.
	if len(got.SecretsFiles()) != 1 {
		t.Errorf("secrets files %v, want the .env's one", got.SecretsFiles())
	}
}

// FOMO_IDENTITY is a name: a path is refused without its value, and a missing identity file adds nothing.
func TestTheIdentityPicksItsFileAndAPathIsRefused(t *testing.T) {
	f := newFixture(t)
	f.base("secrets.bob.env", "WHO=bob\n")
	f.base("secrets.carol.env", "WHO=carol\n")
	for identity, want := range map[string]string{"bob": "bob", "carol": "carol", "nobody": ""} {
		got, err := f.resolve(Source{Environ: []string{"FOMO_IDENTITY=" + identity}})
		if err != nil || got.Get("WHO") != want {
			t.Errorf("identity %s: %q, %v; want %q", identity, got.Get("WHO"), err, want)
		}
	}
	for _, bad := range []string{"../bob", "a/b", `a\b`, ".."} {
		_, err := f.resolve(Source{Environ: []string{"FOMO_IDENTITY=" + bad}})
		if err == nil || !strings.Contains(err.Error(), "FOMO_IDENTITY") || strings.Contains(err.Error(), bad) {
			t.Errorf("%q is refused as %v", bad, err)
		}
	}
	f.dotEnv("FOMO_IDENTITY=../x\n")
	if _, err := f.resolve(Source{}); err == nil {
		t.Error("an identity path in .env is not refused")
	}
}

// An identity's settings file is read with its secrets file and wins over it; both are its own, which a later layer beats in
// Get and not in Own. No other identity's is read.
func TestAnIdentitysSettingsFileIsItsOwn(t *testing.T) {
	f := newFixture(t)
	f.base("secrets.env", "BOTH=shared\nOWN=shared\nSHARED=shared\n")
	f.base("secrets.bob.env", "BOTH=one\n")
	f.base("settings.bob.env", "BOTH=two\nOWN=two\n")
	f.base("settings.carol.env", "CAROL=1\n")
	f.dotEnv("FOMO_IDENTITY=bob\n")
	got, err := f.resolve(Source{Environ: []string{"OWN=environment"}})
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string][2]string{
		"BOTH": {"two", "two"}, "OWN": {"environment", "two"}, "SHARED": {"shared", ""}, "CAROL": {"", ""},
	} {
		if v := [2]string{got.Get(name), got.Own(name)}; v != want {
			t.Errorf("%s is %q (Get, Own), want %q", name, v, want)
		}
	}
	if got.Identity() != "bob" {
		t.Errorf("identity is %q", got.Identity())
	}
}

// A refusal names a file and a line and carries no value, from every layer; a missing file is no refusal.
func TestARefusalNamesAFileAndALineNeverAValue(t *testing.T) {
	f := newFixture(t)
	if _, err := f.resolve(Source{Environ: []string{"SECRETS_FILES=" + filepath.Join(f.home, "gone.env")}}); err != nil {
		t.Fatalf("missing files are refused as %v", err)
	}
	bad := "KEY=fine\nsentinel-secret-on-a-bad-line\n"
	for name, place := range map[string]func() []string{
		"base": func() []string { f.base("secrets.env", bad); return nil },
		"identity settings": func() []string {
			f.base("settings.bob.env", bad)
			return []string{"FOMO_IDENTITY=bob"}
		},
		".env":     func() []string { f.dotEnv(bad); return nil },
		"settings": func() []string { return []string{"SETTINGS_FILE=" + f.project("s.env", bad)} },
		"secrets":  func() []string { return []string{"SECRETS_FILES=" + f.project("k.env", bad)} },
	} {
		f = newFixture(t)
		_, err := f.resolve(Source{Environ: place()})
		if err == nil || strings.Contains(err.Error(), "sentinel") || strings.Contains(err.Error(), "fine") || !strings.Contains(err.Error(), "line 2") || !strings.Contains(err.Error(), ".env") {
			t.Errorf("%s: refused as %v", name, err)
		}
	}
}

// A given pointer replaces the project's SECRETS_FILES only: the base's files, the .env and SETTINGS_FILE stay.
func TestAGivenSecretsFileReplacesOnlyTheProjectsSecretsFiles(t *testing.T) {
	f := newFixture(t)
	f.base("secrets.env", "FROM=base\nONLY_BASE=1\n")
	pointed, given := f.project("pointed.env", "FROM=pointed\nPOINTED=1\n"), f.project("given.env", "FROM=given\n")
	set := f.project("settings.env", "SETTING=1\n")
	f.dotEnv("SECRETS_FILES=" + pointed + "\nSETTINGS_FILE=" + set + "\n")
	got, err := f.resolve(Source{Given: []string{given}})
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"FROM": "given", "ONLY_BASE": "1", "SETTING": "1", "POINTED": ""} {
		if v := got.Get(name); v != want {
			t.Errorf("%s is %q, want %q", name, v, want)
		}
	}
	if files := got.SecretsFiles(); len(files) != 1 || files[0] != given {
		t.Errorf("secrets files %v, want only %s", files, given)
	}
}

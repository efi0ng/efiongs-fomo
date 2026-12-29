package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/boxtest"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/live"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/launcher"
)

func put(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// pinned gives folder a pin of suite whose cistore is already in cache, so nothing is fetched.
func pinned(t *testing.T, folder, cache, suite string) {
	t.Helper()
	key, ok := launcher.PlatformKey(runtime.GOOS, runtime.GOARCH)
	if !ok {
		t.Skip("the suite is not built for this platform")
	}
	sum := sha256.Sum256([]byte(suite))
	put(t, filepath.Join(cache, suite, "cistore"), suite)
	put(t, filepath.Join(folder, filepath.FromSlash(launcher.PinFile)),
		`{"suite":"`+suite+`","tools":{"cistore":{"files":{"`+key+`":{"name":"cistore","sha256":"`+hex.EncodeToString(sum[:])+`"}}}}}`)
}

// isolated keeps the test's commands away from this computer's own settings and returns a home of its own.
func isolated(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	for _, name := range []string{"HOME", "USERPROFILE", "AppData", "LOCALAPPDATA"} {
		t.Setenv(name, home)
	}
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "cfg"))
	for _, name := range []string{"SECRETS_FILES", "SETTINGS_FILE", "PAGES_BASE"} {
		t.Setenv(name, "")
	}
	return home
}

// One box file gives one pin, one set of this computer's values and one log store, from any current folder, a product
// checkout with a pin and a .env of its own included.
func TestTheBoxFilesFolderGivesThePinAndSettingsFromAnyFolder(t *testing.T) {
	isolated(t)
	cache := t.TempDir()
	t.Setenv("AFT_CACHE", cache)
	folder, checkout := t.TempDir(), t.TempDir()
	put(t, filepath.Join(folder, "central.toml"), boxtest.CentralText)
	for dir, name := range map[string]string{folder: "box", checkout: "product"} {
		secrets := filepath.Join(dir, "secrets.env")
		put(t, secrets, "SOURCE="+name+"\nPAGES_BASE=https://"+name+".example/pages\n")
		put(t, filepath.Join(dir, ".env"), "SECRETS_FILES="+secrets+"\n")
		pinned(t, dir, cache, "v1.0.0-"+name)
	}
	put(t, filepath.Join(checkout, "factory.toml"), "")
	put(t, filepath.Join(checkout, "efiongs-fomo-pages.toml"), "team = \"X\"\nrepository = \"r\"\nbase = \"https://pages-file.example\"\n")
	// The global git configuration says another word list inside the checkout's repository.
	if out, err := exec.Command("git", "init", "-q", checkout).CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	gitconfig, included := filepath.Join(t.TempDir(), "gitconfig"), filepath.Join(t.TempDir(), "product.gitconfig")
	put(t, included, "[aft]\n\tdenylist = product-words\n")
	put(t, gitconfig, "[aft]\n\tdenylist = box-words\n[includeIf \"gitdir:"+filepath.ToSlash(checkout)+"/\"]\n\tpath = "+filepath.ToSlash(included)+"\n")
	t.Setenv("GIT_CONFIG_GLOBAL", gitconfig)

	for _, c := range []struct{ cwd, box string }{
		{checkout, filepath.Join(folder, "central.toml")},
		{t.TempDir(), filepath.Join(folder, "central.toml")},
		{folder, "central.toml"},
	} {
		t.Chdir(c.cwd)
		box, err := openBox(c.box, "")
		if err != nil {
			t.Fatal(err)
		}
		if !sameFile(t, box.Root, folder) || !filepath.IsAbs(box.Root) || cibox.RequirePin(box.Root) != nil {
			t.Fatalf("from %s the root is %q, want %q", c.cwd, box.Root, folder)
		}
		computer, err := box.Computer(cibox.Where{Root: box.Root, Environ: os.Environ(), Home: os.Getenv("HOME"), GOOS: runtime.GOOS})
		if err != nil {
			t.Fatal(err)
		}
		if got, host := computer.Get("SOURCE"), linksHost(computer); got != "box" || host != "box.example" {
			t.Errorf("from %s: values from %q, links host %q", c.cwd, got, host)
		}
		store, err := live.LogStore(box, computer, "cistore.toml")
		if err != nil {
			t.Fatal(err)
		}
		if want := filepath.Join(cache, "v1.0.0-box", "cistore"); store.Program != want || len(store.Secrets) != 1 || !sameFile(t, store.Secrets[0], filepath.Join(folder, "secrets.env")) {
			t.Errorf("from %s: log store %q with %q", c.cwd, store.Program, store.Secrets)
		}
		pc, err := devPodComputer(box, io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		if got := pc.Denylist(); got != "box-words" {
			t.Errorf("from %s: the word list is %q", c.cwd, got)
		}
		// cistore reads the .env of the folder it runs in; git stands in for it and leaves its folder where it ran.
		made := "ran-" + filepath.Base(c.cwd)
		if done := store.Run(context.Background(), landing.Command{Argv: []string{"git", "init", "-q", made}, Timeout: time.Minute}); done.Err != nil || done.Code != 0 {
			t.Fatal(done.Code, done.Err)
		}
		if _, err := os.Stat(filepath.Join(folder, made)); err != nil {
			t.Errorf("from %s the log store's program did not run in the box's folder: %v", c.cwd, err)
		}
	}
}

func sameFile(t *testing.T, a, b string) bool {
	t.Helper()
	x, err := os.Stat(a)
	if err != nil {
		t.Fatal(err)
	}
	y, err := os.Stat(b)
	if err != nil {
		t.Fatal(err)
	}
	return os.SameFile(x, y)
}

// A box folder with no pin starts nothing, even from a folder that has one: the box could never be set up.
func TestAStartWithNoPinBesideTheBoxFileCreatesNothing(t *testing.T) {
	isolated(t)
	t.Setenv("DIGITAL_OCEAN_ADMIN_API_KEY", "key")
	t.Setenv("PATH", t.TempDir())
	web := &transport{}
	old := http.DefaultTransport
	http.DefaultTransport = web
	t.Cleanup(func() { http.DefaultTransport = old })
	checkout := t.TempDir()
	pinned(t, checkout, t.TempDir(), "v1.0.0")
	t.Chdir(checkout)
	box := boxFile(t)

	var out, errs bytes.Buffer
	code := run([]string{"start", "--box", box}, &out, &errs)
	if code != exitFailed || !strings.Contains(errs.String(), "no Factory pin in "+filepath.Dir(box)+": run `fomo-agents install` there") || len(web.asked) != 0 {
		t.Errorf("exit %d, stdout %q, stderr %q, requests %v", code, out.String(), errs.String(), web.asked)
	}
}

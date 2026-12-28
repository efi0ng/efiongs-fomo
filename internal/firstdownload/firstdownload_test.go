// The scripts each release publishes for a checkout's first download, run against a local stub of the releases: the sh
// one on Linux and Mac, the PowerShell one on Windows.
package firstdownload_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/command"
	"github.com/efi0ng/efiongs-fomo/internal/launcher"
	"github.com/efi0ng/efiongs-fomo/internal/manifest"
)

// recordVar, set, makes a run of the test binary the downloaded fomo: it writes its arguments to the named file.
const recordVar = "FIRSTDOWNLOAD_RECORD"

func TestMain(m *testing.M) {
	if record := os.Getenv(recordVar); record != "" {
		if err := os.WriteFile(record, []byte(strings.Join(os.Args[1:], "\n")), 0o600); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// shell is one way to run one of the scripts on this system.
type shell struct {
	name, script string
	argv         []string
}

func shells(t *testing.T) []shell {
	t.Helper()
	var out []shell
	if runtime.GOOS != "windows" {
		if _, ok := launcher.PlatformKey(runtime.GOOS, runtime.GOARCH); !ok {
			t.Skipf("no fomo for %s %s", runtime.GOOS, runtime.GOARCH)
		}
		return []shell{{"sh", "first-download.sh", []string{"sh"}}}
	}
	for _, name := range []string{"powershell", "pwsh"} {
		if _, err := exec.LookPath(name); err == nil {
			out = append(out, shell{name, "first-download.ps1", []string{name, "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File"}})
		}
	}
	if len(out) == 0 {
		t.Fatal("no PowerShell on the path")
	}
	return out
}

// run is one run of a script, its releases address replaced by a stub that serves this test binary as fomo, or those
// bytes and one more when the binary is not the manifest's.
type run struct {
	out, record, temp string
	err               error
}

func runScript(t *testing.T, s shell, tampered, noManifest bool, args ...string) run {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	fomo, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(fomo)
	if tampered {
		fomo = append(fomo, 0)
	}
	files := map[string]manifest.File{}
	for _, key := range []string{"darwin-arm64", "linux-amd64", "windows-amd64"} {
		files[key] = manifest.File{Name: "fomo-" + key, SHA256: hex.EncodeToString(sum[:])}
	}
	other := map[string]manifest.File{"linux-amd64": {Name: "other", SHA256: strings.Repeat("0", 64)}}
	// The layout `release manifest` writes, which the sh script reads by lines.
	listed, err := json.MarshalIndent(manifest.Manifest{Suite: "v0.1.0", Tools: map[string]manifest.Tool{
		"cistore": {Version: "1.0.0", Files: other}, "fomo": {Version: "1.0.0", Files: files}, "hooks": {Version: "1.0.0", Files: other},
	}}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/latest/download/manifest.json" && !noManifest:
			_, _ = w.Write(listed)
		case strings.HasPrefix(r.URL.Path, "/download/v0.1.0/fomo-"):
			_, _ = w.Write(fomo)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)

	text, err := os.ReadFile(s.script)
	if err != nil {
		t.Fatal(err)
	}
	const releases = "https://github.com/efi0ng/efiongs-fomo/releases"
	stubbed := strings.Replace(string(text), "="+releases, "="+server.URL, 1)
	stubbed = strings.Replace(stubbed, "$releases = '"+releases+"'", "$releases = '"+server.URL+"'", 1)
	if stubbed == string(text) {
		t.Fatalf("%s does not set its releases address as expected", s.script)
	}
	dir := t.TempDir()
	script, temp := filepath.Join(dir, "saved here", s.script), filepath.Join(dir, "temp")
	for _, folder := range []string{filepath.Dir(script), temp} {
		if err := os.MkdirAll(folder, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(script, []byte(stubbed), 0o755); err != nil {
		t.Fatal(err)
	}
	r := run{record: filepath.Join(dir, "record"), temp: temp}
	argv := append(append(s.argv[1:len(s.argv):len(s.argv)], script), args...)
	cmd := command.New(s.argv[0], argv...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "TMPDIR="+temp, "TEMP="+temp, "TMP="+temp, recordVar+"="+r.record)
	out, err := cmd.CombinedOutput()
	r.out, r.err = string(out), err
	return r
}

func leftBehind(t *testing.T, temp string) []string {
	t.Helper()
	entries, err := os.ReadDir(temp)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "tmp.") || strings.HasPrefix(e.Name(), "fomo-") {
			names = append(names, e.Name())
		}
	}
	return names
}

// The checkout named is the one `install` is given, a folder with spaces and no .git included; with none, `install`
// finds it itself.
func TestEachScriptPlacesTheCheckoutItIsGiven(t *testing.T) {
	for _, s := range shells(t) {
		checkout := filepath.Join(t.TempDir(), "a checkout with no git")
		if err := os.Mkdir(checkout, 0o755); err != nil {
			t.Fatal(err)
		}
		for _, c := range []struct{ args, want []string }{
			{[]string{checkout + string(filepath.Separator)}, []string{"fomo-agents", "install", checkout}},
			{nil, []string{"fomo-agents", "install"}},
		} {
			args := c.args
			if runtime.GOOS != "windows" && len(args) > 0 {
				args = []string{checkout} // the sh script passes the folder as it is named
			}
			r := runScript(t, s, false, false, args...)
			got, err := os.ReadFile(r.record)
			if r.err != nil || err != nil || string(got) != strings.Join(c.want, "\n") {
				t.Errorf("%s %v: %v, %v, fomo got %q, want %q\n%s", s.name, c.args, r.err, err, got, c.want, r.out)
			}
			if left := leftBehind(t, r.temp); len(left) != 0 {
				t.Errorf("%s: left behind %v", s.name, left)
			}
		}
	}
}

func TestEachScriptRunsNothingThatIsNotTheManifestSAndFailsItsCaller(t *testing.T) {
	for _, s := range shells(t) {
		for says, stub := range map[string]struct{ tampered, noManifest bool }{"refused": {tampered: true}, "404": {noManifest: true}} {
			r := runScript(t, s, stub.tampered, stub.noManifest, t.TempDir())
			if r.err == nil || !strings.Contains(r.out, says) {
				t.Errorf("%s: %v, want a failure saying %q\n%s", s.name, r.err, says, r.out)
			}
			if _, err := os.Stat(r.record); err == nil {
				t.Errorf("%s: it ran the program (%s)", s.name, says)
			}
			if left := leftBehind(t, r.temp); len(left) != 0 {
				t.Errorf("%s: left behind %v", s.name, left)
			}
		}
	}
}

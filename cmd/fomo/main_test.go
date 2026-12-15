package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/launcher"
)

// The test binary plays two parts in the real-process tests, told apart by the name it is started under: "fomo" runs
// the launcher itself, "faketool..." is the tool it starts. The tool records its process id and arguments in the file
// fakeOut names and exits with the status in fakeExit; with fakeWait it first says ready on stdout and waits for an
// interrupt (Windows: Ctrl-Break), which it records and answers with status 7.
const (
	fakeOut  = "FOMO_TEST_OUT"
	fakeExit = "FOMO_TEST_EXIT"
	fakeWait = "FOMO_TEST_WAIT"
)

type record struct {
	Pid         int
	Args        []string
	Interrupted bool
}

func TestMain(m *testing.M) {
	exe, _ := os.Executable()
	switch name := strings.TrimSuffix(filepath.Base(exe), ".exe"); {
	case name == "fomo":
		os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, systemEnv()))
	case strings.HasPrefix(name, "faketool"):
		os.Exit(fakeTool())
	}
	os.Exit(m.Run())
}

func fakeTool() int {
	rec := record{Pid: os.Getpid(), Args: os.Args[1:]}
	code, _ := strconv.Atoi(os.Getenv(fakeExit))
	if os.Getenv(fakeWait) == "1" {
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, os.Interrupt)
		fmt.Println("ready")
		<-sig
		rec.Interrupted, code = true, 7
	}
	data, _ := json.Marshal(rec)
	if os.WriteFile(os.Getenv(fakeOut), data, 0o644) != nil {
		return 99
	}
	return code
}

func sum(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

func exeName(base string) string {
	if runtime.GOOS == "windows" {
		return base + ".exe"
	}
	return base
}

func platformKey(t *testing.T) string {
	t.Helper()
	key, ok := launcher.PlatformKey(runtime.GOOS, runtime.GOARCH)
	if !ok {
		t.Skipf("no suite binaries for %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	return key
}

func copyFile(t *testing.T, from, to string) []byte {
	t.Helper()
	data, err := os.ReadFile(from)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(to, data, 0o755); err != nil {
		t.Fatal(err)
	}
	return data
}

// checkout is a checkout with the launcher placed in .fomo-bin and a pin in .fomo naming one tool, "faketool" (a copy
// of the test binary), already in the cache, so nothing is downloaded.
type checkout struct {
	root, fomo, cache string
}

func newCheckout(t *testing.T) checkout {
	t.Helper()
	key := platformKey(t)
	self, _ := os.Executable()
	c := checkout{root: t.TempDir(), cache: t.TempDir()}
	c.fomo = filepath.Join(c.root, launcher.BinDir, exeName("fomo"))
	copyFile(t, self, c.fomo)
	name := exeName("faketool-" + key)
	data := copyFile(t, self, filepath.Join(c.cache, "v0.1.0", name))
	pin := fmt.Sprintf(`{"suite":"v0.1.0","tools":{"faketool":{"version":"1.0.0","files":{%q:{"name":%q,"sha256":%q}}}}}`, key, name, sum(data))
	pinPath := filepath.Join(c.root, filepath.FromSlash(launcher.PinFile))
	os.MkdirAll(filepath.Dir(pinPath), 0o755)
	if err := os.WriteFile(pinPath, []byte(pin), 0o644); err != nil {
		t.Fatal(err)
	}
	return c
}

// command is the launcher as its own process, in a folder with no .fomo, with the tool's record going to the returned file.
func (c checkout) command(t *testing.T, env []string, args ...string) (*exec.Cmd, string) {
	t.Helper()
	out := filepath.Join(t.TempDir(), "tool.json")
	cmd := exec.Command(c.fomo, args...)
	cmd.Dir = t.TempDir()
	cmd.Env = append(os.Environ(), append([]string{"AFT_CACHE=" + c.cache, fakeOut + "=" + out}, env...)...)
	return cmd, out
}

func readRecord(t *testing.T, path string) record {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("the tool left no record: %v", err)
	}
	var rec record
	if err := json.Unmarshal(data, &rec); err != nil {
		t.Fatal(err)
	}
	return rec
}

func exitCode(t *testing.T, cmd *exec.Cmd) int {
	t.Helper()
	err := cmd.Wait()
	if err == nil {
		return 0
	}
	if exit, ok := err.(*exec.ExitError); ok {
		return exit.ExitCode()
	}
	t.Fatal(err)
	return -1
}

// Claims 7 and 4: the launcher reads the pin of the .fomo beside its own executable although it runs in a folder with
// none, runs the pinned tool from the cache, passes the arguments on unchanged (a multi-line one, a dash-led
// --exe-arg=A, an empty one, a backslash-ended one) and returns the tool's exit status.
func TestThePinBesideTheExecutableDecidesAndArgumentsAndStatusPassUnchanged(t *testing.T) {
	c := newCheckout(t)
	args := []string{"--exe-arg=A", "two\nlines", "", `back\`, "with space", "-p"}
	cmd, out := c.command(t, []string{fakeExit + "=5"}, append([]string{"faketool"}, args...)...)
	var errs bytes.Buffer
	cmd.Stderr = &errs
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if code := exitCode(t, cmd); code != 5 {
		t.Fatalf("exit status %d, want the tool's 5\n%s", code, errs.String())
	}
	if rec := readRecord(t, out); !slices.Equal(rec.Args, args) {
		t.Errorf("the tool got %q, want %q", rec.Args, args)
	}
}

func srv(t *testing.T, files map[string]string) launcher.Source {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if body, ok := files[r.URL.Path]; ok {
			w.Write([]byte(body))
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(s.Close)
	return launcher.Source{Releases: s.URL, Fetch: launcher.HTTPFetch}
}

func runIn(t *testing.T, e env, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	var out, errs bytes.Buffer
	code = run(args, &out, &errs, e)
	return out.String(), errs.String(), code
}

// testEnv is an in-process launcher beside a checkout root, whose start is recorded and never runs anything.
func testEnv(t *testing.T, root string, src launcher.Source, started *[]string) env {
	return env{
		exe: filepath.Join(root, launcher.BinDir, exeName("fomo")), getenv: func(k string) string { return map[string]string{"AFT_CACHE": t.TempDir()}[k] },
		goos: "linux", goarch: "amd64", home: os.UserHomeDir, src: src,
		start: func(program string, args, environ []string) (int, error) {
			*started = append(*started, program)
			return 0, nil
		},
	}
}

// Claim 1 on the command line: a binary whose sha256 is not the pin's is refused with exit 2 and nothing is started.
// A tool the pin lacks and a platform it has no binary for are refused too. A pin that exists but cannot be read is
// refused, never replaced by the newest suite's; no pin at all takes the newest suite's.
func TestRefusalsExitTwoAndStartNothing(t *testing.T) {
	root := t.TempDir()
	pinPath := filepath.Join(root, filepath.FromSlash(launcher.PinFile))
	os.MkdirAll(filepath.Dir(pinPath), 0o755)
	good := "the right bytes"
	pin := fmt.Sprintf(`{"suite":"v0.1.0","tools":{"tool":{"version":"1.0.0","files":{"linux-amd64":{"name":"tool-linux-amd64","sha256":%q}}}}}`, sum([]byte(good)))
	os.WriteFile(pinPath, []byte(pin), 0o644)
	var started []string
	e := testEnv(t, root, srv(t, map[string]string{"/download/v0.1.0/tool-linux-amd64": "other bytes"}), &started)

	if _, errs, code := runIn(t, e, "tool"); code != 2 || !strings.Contains(errs, "refused") || len(started) != 0 {
		t.Errorf("wrong bytes: exit %d, started %v\n%s", code, started, errs)
	}
	if _, errs, code := runIn(t, e, "other"); code != 2 || !strings.Contains(errs, "no tool other in the pinned suite v0.1.0; it has: tool") {
		t.Errorf("unknown tool: exit %d\n%s", code, errs)
	}
	e.goos = "darwin"
	if _, errs, code := runIn(t, e, "tool"); code != 2 || !strings.Contains(errs, "has: linux-amd64") {
		t.Errorf("no binary for the machine: exit %d\n%s", code, errs)
	}
	e.goos = "linux"

	os.WriteFile(pinPath, []byte("not json"), 0o644)
	if _, errs, code := runIn(t, e, "tool"); code != 2 || !strings.Contains(errs, "cannot read the pin") || len(started) != 0 {
		t.Errorf("a broken pin: exit %d, started %v\n%s", code, started, errs)
	}

	os.Remove(pinPath) // a program just downloaded, with no .fomo yet: the newest suite, for fomo-agents only
	bootPin := fmt.Sprintf(`{"suite":"v0.1.0","tools":{"tool":{"version":"1.0.0","files":{"linux-amd64":{"name":"tool-linux-amd64","sha256":%q}}},"fomo-agents":{"version":"1.0.0","files":{"linux-amd64":{"name":"fomo-agents-linux-amd64","sha256":%q}}}}}`, sum([]byte(good)), sum([]byte(good)))
	e.src = srv(t, map[string]string{
		"/latest/download/manifest.json":           bootPin,
		"/download/v0.1.0/tool-linux-amd64":        good,
		"/download/v0.1.0/fomo-agents-linux-amd64": good,
	})
	if _, errs, code := runIn(t, e, "tool", "a"); code != 2 || len(started) != 0 || !strings.Contains(errs, "fomo fomo-agents install") {
		t.Errorf("no pin, another tool: exit %d, started %v\n%s", code, started, errs)
	}
	if _, errs, code := runIn(t, e, "fomo-agents", "install"); code != 0 || len(started) != 1 || !strings.Contains(errs, "no pin beside") {
		t.Errorf("no pin, fomo-agents: exit %d, started %v\n%s", code, started, errs)
	}
}

// `fomo pin` rewrites the pin whole from the release's manifest and prints one line for the suite and one per tool
// that the efiongs-fomo-agents pin check quotes, a MAJOR move marked; a reply that is no manifest changes nothing.
func TestPinRewritesThePinWholeAndPrintsWhatMoved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tools-manifest.json")
	old := `{"suite":"v0.1.0","tools":{"alpha":{"version":"1.2.0","files":{}},"beta":{"version":"0.3.0","files":{}},"gone":{"version":"1.0.0","files":{}}}}`
	os.WriteFile(path, []byte(old), 0o644)
	next := "{\n  \"suite\": \"v0.2.0\",\n  \"tools\": {\n    \"alpha\": {\"version\": \"2.0.0\", \"files\": {}},\n    \"beta\": {\"version\": \"0.3.1\", \"files\": {}},\n    \"fresh\": {\"version\": \"0.0.0\", \"files\": {}}\n  }\n}\n"
	var started []string
	e := testEnv(t, t.TempDir(), srv(t, map[string]string{"/download/v0.2.0/manifest.json": next, "/download/v0.3.0/manifest.json": "<html>"}), &started)

	out, errs, code := runIn(t, e, "pin", "--manifest", path, "v0.2.0")
	want := "suite v0.1.0 -> v0.2.0\nalpha 1.2.0 -> 2.0.0  MAJOR\nbeta 0.3.0 -> 0.3.1\nfresh (new) -> 0.0.0\ngone 1.0.0 -> (removed)\n"
	if code != 0 || out != want {
		t.Errorf("exit %d\n%s%s\nwant:\n%s", code, out, errs, want)
	}
	if got, _ := os.ReadFile(path); string(got) != next {
		t.Errorf("the pin is not the release's manifest byte for byte:\n%s", got)
	}
	if _, errs, code := runIn(t, e, "pin", "--manifest", path, "v0.3.0"); code != 2 || !strings.Contains(errs, "is not a suite manifest") {
		t.Errorf("a reply that is no manifest: exit %d\n%s", code, errs)
	}
	if got, _ := os.ReadFile(path); string(got) != next {
		t.Error("a refused pin changed the file")
	}
}

// `fomo --version` ends with the suite it was built from, as the release job checks of every tool, and names the
// pinned suite before it when a pin is beside it.
func TestVersionEndsWithTheSuiteItWasBuiltFrom(t *testing.T) {
	var started []string
	e := testEnv(t, t.TempDir(), launcher.Source{}, &started)
	info, ok := debug.ReadBuildInfo()
	built := " (efiongs-fomo " + suiteVersion(info, ok) + ")\n"
	if out, _, code := runIn(t, e, "--version"); code != 0 || out != "fomo v"+Version+built {
		t.Errorf("no pin: exit %d, %q", code, out)
	}
	pin := launcher.PinPath(e.exe)
	os.MkdirAll(filepath.Dir(pin), 0o755)
	os.WriteFile(pin, []byte(`{"suite":"v0.7.0","tools":{}}`), 0o644)
	if out, _, code := runIn(t, e, "--version"); code != 0 || out != "fomo v"+Version+", pinned suite v0.7.0"+built {
		t.Errorf("with a pin: exit %d, %q", code, out)
	}
}

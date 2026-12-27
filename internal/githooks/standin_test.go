package githooks_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/gitfixture"
	"github.com/efi0ng/efiongs-fomo/internal/githooks"
	"github.com/efi0ng/efiongs-fomo/internal/launcher"
)

// The test binary, run again with these set, stands in for a launcher, for the tools it runs and for a project's step.
const (
	logVar  = "GITHOOKS_STANDIN_LOG"  // each run appends its line here
	failVar = "GITHOOKS_STANDIN_FAIL" // a run whose line holds this text exits 3
)

func TestMain(m *testing.M) {
	if exe, _ := os.Executable(); strings.TrimSuffix(filepath.Base(exe), ".exe") == "gitleaks" {
		os.Exit(standInGitleaks(os.Args[1:]))
	}
	if log := os.Getenv(logVar); log != "" {
		os.Exit(standIn(log, os.Args[1:]))
	}
	os.Exit(m.Run())
}

// standIn logs where it ran, as what and with which of git's variables. As the launcher it runs this package's hooks.
func standIn(log string, args []string) int {
	if len(args) >= 3 && args[0] == "hooks" && args[1] == "run" {
		return githooks.Run(args[2], args[3:], ".", machine(os.Stdin, os.Stderr, launcher.Source{}))
	}
	exe, _ := os.Executable()
	cwd, _ := os.Getwd()
	line := fmt.Sprintf("%s|%s|%s|GIT_DIR=%s GIT_WORK_TREE=%s", strings.TrimSuffix(filepath.Base(exe), ".exe"), cwd,
		strings.Join(args, " "), os.Getenv("GIT_DIR"), os.Getenv("GIT_WORK_TREE"))
	line += configVariables()
	f, err := os.OpenFile(log, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return 4
	}
	fmt.Fprintln(f, line)
	f.Close()
	fmt.Println("ran " + strconv.Quote(strings.Join(args, " ")))
	if fail := os.Getenv(failVar); fail != "" && strings.Contains(line, fail) {
		return 3
	}
	return 0
}

// configVariables names those of git's own variables for one repository's settings that this run was given.
func configVariables() string {
	out, err := exec.Command("git", "rev-parse", "--local-env-vars").Output()
	if err != nil {
		return " no list of git's variables"
	}
	var set string
	for _, name := range append(strings.Fields(string(out)), "GIT_CONFIG_KEY_0", "GIT_CONFIG_VALUE_0") {
		if _, ok := os.LookupEnv(name); ok && strings.HasPrefix(name, "GIT_CONFIG") {
			set += " " + name
		}
	}
	return set
}

func machine(in io.Reader, out io.Writer, releases launcher.Source) githooks.Machine {
	return githooks.Machine{In: in, Out: out, Releases: releases, Getenv: os.Getenv, Home: os.UserHomeDir, GOOS: runtime.GOOS, GOARCH: runtime.GOARCH, LookPath: exec.LookPath}
}

// project is a main checkout whose factory.toml is settings, with a stand-in launcher and the log of the stand-ins.
type project struct {
	gitfixture.Project
	t    *testing.T
	self string // this test binary, forward slashes: a step's program
	log  string
}

func newProject(t *testing.T, settings string) project {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	p := project{t: t, self: filepath.ToSlash(exe)}
	p.Project = gitfixture.New(t, map[string]string{"factory.toml": strings.ReplaceAll(settings, "SELF", p.self), ".gitignore": ".fomo-bin/\n"}, nil)
	p.log = filepath.Join(p.Root, "runs.log")
	t.Setenv(logVar, p.log)
	t.Setenv(failVar, "")
	for _, machines := range []string{"AFT_DENYLIST", "GITLEAKS_CONFIG", "GITLEAKS_CONFIG_TOML"} {
		t.Setenv(machines, "")
		os.Unsetenv(machines)
	}
	useGitleaks(t)
	placeLauncher(t, p.Main)
	return p
}

// placeLauncher copies this test binary to the checkout's .fomo-bin.
func placeLauncher(t *testing.T, root string) {
	t.Helper()
	data := selfBytes(t)
	path := filepath.Join(root, launcher.BinDir, launcher.Name(runtime.GOOS))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o755); err != nil {
		t.Fatal(err)
	}
}

func selfBytes(t *testing.T) []byte {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// releases is a source whose newest release has this test binary as fomo-agents.
func releases(t *testing.T) launcher.Source {
	t.Helper()
	data := selfBytes(t)
	sum := sha256.Sum256(data)
	key, _ := launcher.PlatformKey(runtime.GOOS, runtime.GOARCH)
	name := "fomo-agents"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	manifest := fmt.Sprintf(`{"suite":"v0.1","tools":{"fomo-agents":{"version":"1.0.0","files":{%q:{"name":%q,"sha256":%q}}}}}`, key, name, hex.EncodeToString(sum[:]))
	return launcher.Source{Releases: "stub", Fetch: func(url string) ([]byte, error) {
		switch url {
		case "stub/latest/download/manifest.json":
			return []byte(manifest), nil
		case "stub/download/v0.1/" + name:
			return data, nil
		}
		return nil, errors.New("no such file " + url)
	}}
}

// hook runs an event's hook in dir and returns its status and what it printed.
func (p project) hook(dir, event, stdin string, source launcher.Source, args ...string) (int, string) {
	p.t.Helper()
	var out bytes.Buffer
	code := githooks.Run(event, args, dir, machine(strings.NewReader(stdin), &out, source))
	return code, out.String()
}

// runs are the stand-ins' lines since the last call.
func (p project) runs() []string {
	p.t.Helper()
	data, err := os.ReadFile(p.log)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		p.t.Fatal(err)
	}
	if err := os.Remove(p.log); err != nil {
		p.t.Fatal(err)
	}
	return strings.Split(strings.TrimRight(string(data), "\n"), "\n")
}

// ran is a stand-in's line, without git's variables.
func ran(name, dir, args string) string { return name + "|" + dir + "|" + args }

func want(t *testing.T, got []string, lines ...string) {
	t.Helper()
	for i := range got {
		got[i] = got[i][:max(strings.LastIndex(got[i], "|"), 0)]
	}
	if strings.Join(got, "\n") != strings.Join(lines, "\n") {
		t.Fatalf("ran:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(lines, "\n"))
	}
}

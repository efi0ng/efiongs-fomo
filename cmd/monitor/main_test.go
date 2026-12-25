package main

import (
	"bytes"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/commands"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/settings"
)

func runWith(t *testing.T, available bool, args ...string) (code int, out, errs string, opened []string) {
	t.Helper()
	was := windowAvailable
	windowAvailable = func() bool { return available }
	t.Cleanup(func() { windowAvailable = was })
	var o, e bytes.Buffer
	code = run(args, &o, &e, settings.Env{}, func(path string, _ settings.Env) int { opened = append(opened, path); return 0 })
	return code, o.String(), e.String(), opened
}

func TestWithNoCommandASystemWithNoWindowSaysSoAndExitsTwoWithoutOpeningOne(t *testing.T) {
	code, out, errs, opened := runWith(t, false)
	if code != 2 || out != "" || !strings.Contains(errs, "no window") || len(opened) != 0 {
		t.Errorf("code %d, out %q, errs %q, opened %v", code, out, errs, opened)
	}
	if code, _, errs, _ := runWith(t, false, "--settings", "/made/up/monitor.toml"); code != 2 || !strings.Contains(errs, "no window") {
		t.Errorf("with a settings file the answer was %d %q", code, errs)
	}
}

func TestWithNoCommandASystemWithAWindowShowsItOnTheSettingsFileGiven(t *testing.T) {
	given := filepath.FromSlash("/made/up/monitor.toml")
	want, err := filepath.Abs(given) // the window is given the file as an absolute path: on Windows that adds the drive
	if err != nil {
		t.Fatal(err)
	}
	code, _, _, opened := runWith(t, true, "--settings", given)
	if code != 0 || len(opened) != 1 || opened[0] != want {
		t.Errorf("code %d, opened %v", code, opened)
	}
}

func TestVersionAndCheckAndAWrongCommandWorkWhateverTheSystem(t *testing.T) {
	if code, out, _, _ := runWith(t, false, "--version"); code != 0 || !strings.HasPrefix(out, "monitor v") {
		t.Errorf("--version: %d %q", code, out)
	}
	if code, _, errs, _ := runWith(t, false, "check", "--settings", t.TempDir()+"/none.toml"); code != 1 || !strings.Contains(errs, "mistake") {
		t.Errorf("check of a missing file: %d %q", code, errs)
	}
	if code, _, _, opened := runWith(t, true, "stop"); code != 2 || len(opened) != 0 {
		t.Errorf("a command it does not know: %d, opened %v", code, opened)
	}
}

func TestTheHiddenCommandsRunWithoutTheWindowAndAreNotInTheUsage(t *testing.T) {
	_, usage, _, _ := runWith(t, true, "--help")
	var o, e bytes.Buffer
	if code := run([]string{"detached"}, &o, &e, settings.Env{}, nil); code != 2 { // a wrong command line, never the window
		t.Errorf("a hidden command with no arguments gave %d", code)
	}
	if !strings.Contains(usage, "usage: monitor") {
		t.Fatalf("no usage: %q", usage)
	}
	for _, name := range []string{"detached", "stop-start", "remove", "update", "check-settings"} {
		if strings.Contains(usage, name) {
			t.Errorf("the usage names the hidden command %q", name)
		}
	}
}

func TestInstallAndTheUpdateRunWithoutTheWindowAndInstallTakesNoArguments(t *testing.T) {
	wasInstall, wasUpdate := install, updateRun
	t.Cleanup(func() { install, updateRun = wasInstall, wasUpdate })
	var installed int
	var updated []string
	install = func(io.Writer) int { installed++; return 0 }
	updateRun = func(args []string, _ io.Writer, _ settings.Env) int { updated = args; return 0 }
	var o, e bytes.Buffer
	if code := run([]string{"install"}, &o, &e, settings.Env{}, nil); code != 0 || installed != 1 {
		t.Errorf("install: %d, ran %d times", code, installed)
	}
	if code := run([]string{"install", "now"}, &o, &e, settings.Env{}, nil); code != 2 || installed != 1 {
		t.Errorf("install with an argument: %d, ran %d times", code, installed)
	}
	if code := run([]string{"update", "--mode", "auto"}, &o, &e, settings.Env{}, nil); code != 0 || strings.Join(updated, " ") != "--mode auto" {
		t.Errorf("update: %d, got %v", code, updated)
	}
}

// The check-only command the update runs on a downloaded Monitor: the command line the update builds is the one run accepts, a good file
// passes and a refused one prints its reason and exits 1, with no window and on any system.
func TestTheSettingsCheckCommandPassesAGoodFileAndRefusesAnUnknownKey(t *testing.T) {
	const project = "[[project]]\nname = \"a\"\nrepository = \"example-org/a\"\ncheckout = \"~/a\"\nlanding = false\n"
	dir := t.TempDir()
	good, bad := filepath.Join(dir, "good.toml"), filepath.Join(dir, "bad.toml")
	if err := os.WriteFile(good, []byte(project), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bad, []byte("no_such_key = 1\n"+project), 0o600); err != nil {
		t.Fatal(err)
	}
	for file, want := range map[string]int{good: 0, bad: 1} {
		var o, e bytes.Buffer
		code := run(commands.CheckSettingsArgs(file), &o, &e, settings.Env{Home: dir}, nil)
		if code != want || (want == 1 && !strings.Contains(o.String(), "no_such_key")) {
			t.Errorf("%s: code %d, out %q, errs %q", filepath.Base(file), code, o.String(), e.String())
		}
	}
}

func TestAWindowIsGivenTheSettingsFileAsAnAbsolutePath(t *testing.T) {
	t.Chdir(t.TempDir())
	_, _, _, opened := runWith(t, true, "--settings", "monitor.toml")
	if len(opened) != 1 || !filepath.IsAbs(opened[0]) || filepath.Base(opened[0]) != "monitor.toml" {
		t.Errorf("opened %v", opened)
	}
}

package main

import (
	"bytes"
	"io"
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
	code, _, _, opened := runWith(t, true, "--settings", "/made/up/monitor.toml")
	if code != 0 || len(opened) != 1 || opened[0] != "/made/up/monitor.toml" {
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
	for _, name := range []string{"detached", "stop-start", "remove", "update"} {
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

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/boxtest"
)

// A command line that is not one of `settings set KEY=VALUE`, `secrets push` or the options is a bad command line (2), refused before any file is read.
func TestTheFilesCommandsRefuseABadCommandLine(t *testing.T) {
	config := filepath.Join(boxtest.Project(t), "factory.toml")
	for _, args := range [][]string{{"settings"}, {"settings", "get"}, {"settings", "set", "--config", config}, {"settings", "set", "A=1", "B=2", "--config", config},
		{"secrets", "pull"}, {"secrets", "push", "extra", "--config", config}, {"dev-pod-settings", "extra", "--config", config}} {
		var out, errs bytes.Buffer
		if code := run(args, &out, &errs); code != exitUsage || out.Len() != 0 || !strings.Contains(errs.String(), "usage:") {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", args, code, out.String(), errs.String())
		}
	}
}

// `dev-pod-settings` writes the file where --machine says and says where; a computer with no pool login gets one line, exit 1 and no file.
func TestDevPodSettingsWritesTheFileOrSaysWhyNot(t *testing.T) {
	home := t.TempDir()
	for _, name := range []string{"HOME", "XDG_CONFIG_HOME", "LOCALAPPDATA"} {
		t.Setenv(name, home)
	}
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "cfg"))
	config := filepath.Join(boxtest.Project(t), "factory.toml")
	machine := filepath.Join(t.TempDir(), "dev-pod.toml")
	var out, errs bytes.Buffer
	if code := run([]string{"dev-pod-settings", "--machine", machine, "--config", config}, &out, &errs); code != exitFailed || !strings.HasPrefix(out.String(), "dev-pod-settings: no pod pool login in ") {
		t.Errorf("without a login: exit %d, stdout %q, stderr %q", code, out.String(), errs.String())
	}
	if _, err := os.Stat(machine); err == nil {
		t.Error("a file was written without a login")
	}
	folder := filepath.Join(cibox.LocalFolder(cibox.Where{Environ: os.Environ(), Home: home, GOOS: runtime.GOOS}), "example-ci")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"agent.json": "x", "monitor.json": "x", "agent_ssh_key": "x", "pod-pool.toml": "[broker]\nurl = \"nats://100.64.0.7:4222\"\n"} {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	out.Reset()
	if code := run([]string{"dev-pod-settings", "--machine", machine, "--config", config}, &out, &errs); code != 0 || out.String() != "dev-pod machine file: "+machine+"\n" {
		t.Errorf("with a login: exit %d, stdout %q, stderr %q", code, out.String(), errs.String())
	}
	if text, err := os.ReadFile(machine); err != nil || !strings.Contains(string(text), `url = "nats://100.64.0.7:4222"`) {
		t.Errorf("the file: %v %q", err, text)
	}
	// The word list is the file the global git configuration names, also through an include, and the project need not have a [dev_pod] table.
	included := filepath.Join(home, "included.gitconfig")
	global := filepath.Join(home, "global.gitconfig")
	if err := os.WriteFile(included, []byte("[aft]\n\tdenylist = /lists/words.txt\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Forward slashes: git reads a backslash in a value as an escape, so a Windows path written as it is (C:\Users\...) is a bad config line.
	if err := os.WriteFile(global, []byte("[include]\n\tpath = "+filepath.ToSlash(included)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	if code := run([]string{"dev-pod-settings", "--machine", machine, "--config", config}, &out, &errs); code != 0 {
		t.Fatalf("with a git setting: exit %d, stderr %q", code, errs.String())
	}
	if text, err := os.ReadFile(machine); err != nil || !strings.Contains(string(text), "/lists/words.txt") {
		t.Errorf("the word list from git: %v %q", err, text)
	}
}

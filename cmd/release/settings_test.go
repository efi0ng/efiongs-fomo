package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestMain lets a test run the program itself: the refusals are the commands' own, in main.
func TestMain(m *testing.M) {
	if os.Getenv("RELEASE_RUN_MAIN") == "1" {
		main()
		return
	}
	os.Exit(m.Run())
}

func runMain(t *testing.T, args ...string) (int, string) {
	t.Helper()
	cmd := exec.Command(os.Args[0], args...)
	cmd.Env = append(os.Environ(), "RELEASE_RUN_MAIN=1")
	out, err := cmd.CombinedOutput()
	if err == nil {
		return 0, string(out)
	}
	exit, ok := err.(*exec.ExitError)
	if !ok {
		t.Fatal(err)
	}
	return exit.ExitCode(), string(out)
}

func TestWithoutAReadableSettingsFileEveryCommandRefusesAndWritesNothing(t *testing.T) {
	for name, settingsText := range map[string]*string{
		"missing":          nil,
		"not toml":         ptr("kind = "),
		"an unknown kind":  ptr("kind = \"both\"\n"),
		"an unknown key":   ptr("kind = \"tools\"\ncolour = 1\n"),
		"no paths":         ptr("kind = \"package\"\n"),
		"tools with paths": ptr("kind = \"tools\"\npaths = [\"skills/\"]\n"),
	} {
		root := t.TempDir()
		write(t, filepath.Join(root, "cmd/alpha/version.go"), "package main\n\nconst Version = \"0.0.0\"\n")
		write(t, filepath.Join(root, "changes/alpha/x.md"), "MINOR\nNotes.\n")
		if settingsText != nil {
			write(t, filepath.Join(root, settingsFile), *settingsText)
		}
		out := t.TempDir()
		message, tagMessage, dist := filepath.Join(out, "m"), filepath.Join(out, "t"), filepath.Join(out, "dist")
		for _, args := range [][]string{
			{"prepare", "--root", root, "--date", "20261216", "--message", message, "--tag-message", tagMessage},
			{"check", "--root", root, "--base", "main"},
			{"build", "--root", root, "--dist", dist},
			{"manifest", "--root", root, "--suite", "v0.20261216.0", "--dist", dist},
		} {
			code, got := runMain(t, args...)
			if code != exitUsage || !strings.Contains(got, settingsFile) {
				t.Errorf("%s, %s: exit %d, output %q", name, args[0], code, got)
			}
		}
		if _, err := os.Stat(filepath.Join(root, "changes/alpha/x.md")); err != nil {
			t.Errorf("%s: the change file was touched: %v", name, err)
		}
		if got := read(t, filepath.Join(root, "cmd/alpha/version.go")); !strings.Contains(got, `"0.0.0"`) {
			t.Errorf("%s: version.go was written: %q", name, got)
		}
		if entries, _ := os.ReadDir(out); len(entries) != 0 {
			t.Errorf("%s: wrote %d file(s) outside the repository", name, len(entries))
		}
	}
}

func ptr(s string) *string { return &s }

func TestThePackagesRuleHasNoToolsToBuild(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, settingsFile), "kind = \"package\"\npaths = [\"skills/\"]\n")
	dist := filepath.Join(t.TempDir(), "dist")
	for _, args := range [][]string{{"build", "--root", root, "--dist", dist}, {"manifest", "--root", root, "--suite", "v1.0.0", "--dist", dist}} {
		if code, got := runMain(t, args...); code != exitProblems || !strings.Contains(got, "build and manifest are for kind") {
			t.Errorf("%s: exit %d, output %q", args[0], code, got)
		}
	}
	if _, err := os.Stat(dist); !os.IsNotExist(err) {
		t.Errorf("build wrote %s: %v", dist, err)
	}
}

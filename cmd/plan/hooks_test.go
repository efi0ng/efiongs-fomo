package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/gitfixture"
	"github.com/efi0ng/efiongs-fomo/internal/planworktree"
)

// Run again with this set, the test binary stands in for the launcher: it says what it was asked and, set to "refuse",
// refuses as `hooks on` does.
const launcherVar = "PLAN_STANDIN_LAUNCHER"

func TestMain(m *testing.M) {
	switch os.Getenv(launcherVar) {
	case "":
		os.Exit(m.Run())
	case "refuse":
		fmt.Fprintln(os.Stderr, "hooks: core.hooksPath is set")
		os.Exit(2)
	}
	fmt.Println("asked: " + strings.Join(os.Args[1:], " "))
}

// `new` turns the clone's hooks on when its factory.toml has a [hooks] table, and makes nothing when that is refused.
func TestNewTurnsTheHooksOnAndStopsWithTheirWords(t *testing.T) {
	p := gitfixture.New(t, map[string]string{"factory.toml": factory + "[hooks]\n", ".gitignore": ".fomo-bin/\n"}, nil)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	self, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	launcher := planworktree.Binary(p.Main, runtime.GOOS)
	if err := os.MkdirAll(filepath.Dir(launcher), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(launcher, self, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv(launcherVar, "refuse")
	code, _, errs := runPlan(t, p.Main, "", "new", "one")
	if code != 1 || !strings.Contains(errs, "hooks: core.hooksPath is set") {
		t.Fatalf("code %d, stderr %q", code, errs)
	}
	if _, err := os.Stat(filepath.Join(p.Root, "worktrees", "one")); err == nil {
		t.Fatal("a refused new made its worktree")
	}
	t.Setenv(launcherVar, "answer")
	code, out, errs := runPlan(t, p.Main, "", "new", "one")
	if code != 0 || strings.TrimSpace(out) != filepath.Join(p.Root, "worktrees", "one") || !strings.Contains(errs, "asked: hooks on ") {
		t.Fatalf("code %d, stdout %q, stderr %q", code, out, errs)
	}
}

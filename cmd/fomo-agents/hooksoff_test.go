package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/agentpkg/agentpkgtest"
	"github.com/efi0ng/efiongs-fomo/internal/githooks"
)

// `install` writes no hook and says the hooks are off only where factory.toml asks for them and they are.
func TestInstallWritesNoHookAndSaysWhenTheProjectSHooksAreOff(t *testing.T) {
	s := newSetup(t, "[agents]\n[hooks]\n", agentpkgtest.Commit{Tag: "v1.0.0", Files: release(nil)})
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	install := func() string {
		t.Helper()
		var out, errs bytes.Buffer
		if code := run([]string{"install", "--repo", s.repo, s.project}, &out, &errs, s.e); code != 0 {
			t.Fatalf("exit %d\n%s%s", code, out.String(), errs.String())
		}
		return out.String()
	}
	if out := install(); strings.Contains(out, "hooks:") {
		t.Errorf("a folder that is no repository:\n%s", out)
	}
	gitProject(t, s)
	if out := install(); strings.Count(out, "hooks: off in this clone") != 1 {
		t.Errorf("hooks off:\n%s", out)
	}
	for _, event := range []string{"pre-commit", "commit-msg", "pre-push", "post-checkout", "post-merge"} {
		if _, err := os.Stat(filepath.Join(s.project, ".git", "hooks", event)); err == nil {
			t.Errorf("install placed %s", event)
		}
	}
	if err := githooks.On(s.project, io.Discard); err != nil {
		t.Fatal(err)
	}
	if out := install(); strings.Contains(out, "hooks:") {
		t.Errorf("hooks on:\n%s", out)
	}
}

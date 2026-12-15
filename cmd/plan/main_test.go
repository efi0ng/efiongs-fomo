package main

import (
	"bytes"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/gitfixture"
	"github.com/efi0ng/efiongs-fomo/internal/planworktree"
)

const factory = `[plan]
worktrees = "../worktrees"
base = "main"
`

func runPlan(t *testing.T, cwd string, stdin string, args ...string) (code int, out, errs string) {
	t.Helper()
	var o, e bytes.Buffer
	code = run(args, env{cwd: cwd, home: t.TempDir(), environ: []string{}, stdin: strings.NewReader(stdin), stdout: &o, stderr: &e})
	return code, o.String(), e.String()
}

func TestNewPrintsThePathAndRefusesWithNotMade(t *testing.T) {
	p := gitfixture.New(t, map[string]string{"factory.toml": factory}, nil)
	settings := t.TempDir()
	if code, _, errs := runPlan(t, p.Main, "", "new", "one", "--settings-from", settings); code != 1 || !strings.Contains(errs, "run fomo-agents install in "+settings) {
		t.Fatalf("no launcher: code %d, stderr %q", code, errs)
	}
	gitfixture.Write(t, settings, ".fomo-bin/"+filepath.Base(planworktree.Binary(settings, runtime.GOOS)), "launcher")
	code, out, errs := runPlan(t, p.Main, "", "new", "one", "--settings-from", settings)
	if want := filepath.Join(p.Root, "worktrees", "one"); code != 0 || strings.TrimSpace(out) != want || errs != "" {
		t.Fatalf("code %d, stdout %q, stderr %q", code, out, errs)
	}
	// Run from the worktree itself, the main checkout is still found.
	code, out, errs = runPlan(t, filepath.Join(p.Root, "worktrees", "one"), "", "new", "one")
	if code != 1 || out != "" || errs != "Not made: branch wip/one already exists\n" {
		t.Fatalf("code %d, stdout %q, stderr %q", code, out, errs)
	}
	if code, _, errs = runPlan(t, p.Main, "", "new", "Bad"); code != 1 || !strings.HasPrefix(errs, "Not made: plan name") {
		t.Fatalf("code %d, stderr %q", code, errs)
	}
	if code, _, _ = runPlan(t, p.Main, "", "new"); code != 2 {
		t.Fatalf("no plan: code %d", code)
	}
	gitfixture.Write(t, p.Main, "factory.toml", "linear_team = \"X\"\n")
	if code, _, errs = runPlan(t, p.Main, "", "new", "two"); code != 1 || !strings.Contains(errs, "Not made: ") || !strings.Contains(errs, "no [plan] table") {
		t.Fatalf("code %d, stderr %q", code, errs)
	}
}

func TestCredentialAnswersNothingToStoreEraseAndOtherHosts(t *testing.T) {
	p := gitfixture.New(t, map[string]string{"x": "y"}, nil)
	for _, op := range []string{"store", "erase"} {
		if code, out, errs := runPlan(t, p.Main, "protocol=https\nhost=github.com\n\n", "credential", "--settings-from", p.Main, op); code != 0 || out != "" || errs != "" {
			t.Errorf("%s: code %d, stdout %q, stderr %q", op, code, out, errs)
		}
	}
	// git's own origin here is a local path: no repository to ask a token for, so no answer and no settings needed.
	if code, out, errs := runPlan(t, p.Main, "protocol=https\nhost=example.com\n\n", "credential", "--settings-from", p.Main, "get"); code != 0 || out != "" || errs != "" {
		t.Errorf("get: code %d, stdout %q, stderr %q", code, out, errs)
	}
	// A repository path that is asked for but no App settings: the refusal names the keys, never a value.
	code, out, errs := runPlan(t, p.Main, "protocol=https\nhost=github.com\npath=o/r.git\n\n", "credential", "--settings-from", p.Main, "get")
	if code != 1 || out != "" || !strings.Contains(errs, "GITHUB_AGENT_CLIENT_ID") {
		t.Errorf("get without settings: code %d, stdout %q, stderr %q", code, out, errs)
	}
}

func TestSubmitTakesFlagsAfterThePlanAndRefusesWithNotMade(t *testing.T) {
	p := gitfixture.New(t, map[string]string{"factory.toml": factory}, nil)
	if code, _, _ := runPlan(t, p.Main, "", "submit"); code != 2 {
		t.Errorf("no plan: code %d", code)
	}
	code, out, errs := runPlan(t, p.Main, "", "submit", "nonumber", "--draft")
	if code != 1 || out != "" || !strings.HasPrefix(errs, "Not made: ") || !strings.Contains(errs, "which issue it closes") {
		t.Errorf("bad slug: code %d, stdout %q, stderr %q", code, out, errs)
	}
	code, _, errs = runPlan(t, p.Main, "", "submit", "p-1-x", "--draft", "--target", "main", "--review-file", "none.md")
	if code != 1 || !strings.Contains(errs, "no review file") {
		t.Errorf("flags after the plan: code %d, stderr %q", code, errs)
	}
}

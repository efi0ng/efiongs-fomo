package main

import (
	"bytes"
	"context"
	"path/filepath"
	"reflect"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/gitfixture"
	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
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

// The repository whose pushes may change workflows is the origin of the folder git runs the helper in (the worktree),
// whichever checkout holds the App's settings.
func TestCredentialScopesFollowTheWorktreesOriginNotTheSettingsCheckouts(t *testing.T) {
	settings := gitfixture.New(t, map[string]string{"x": "y"}, nil)
	gitfixture.Git(t, settings.Main, "remote", "set-url", "origin", "https://github.com/o/settings-repo.git")
	tree := gitfixture.New(t, map[string]string{"x": "y"}, nil)
	gitfixture.Git(t, tree.Main, "remote", "set-url", "origin", "git@github.com:o/worktree-repo.git")
	e := env{cwd: tree.Main, home: t.TempDir(), environ: []string{}}
	ctx := context.Background()
	const head = "protocol=https\nhost=github.com\n"
	cases := []struct {
		name, request, named, repo string
		perms                      githubapp.Permissions
	}{
		{"no path: the worktree's own repository", head + "\n", "", "o/worktree-repo", githubapp.PushOwn},
		{"the path is the worktree's own", head + "path=o/worktree-repo.git\n\n", "", "o/worktree-repo", githubapp.PushOwn},
		{"the settings checkout's repository is another repository", head + "path=o/settings-repo.git\n\n", "", "o/settings-repo", githubapp.PushNamed},
		{"another repository", head + "path=o/else.git\n\n", "", "o/else", githubapp.PushNamed},
		{"--repo wins", head + "path=o/worktree-repo.git\n\n", "o/named", "o/named", githubapp.PushNamed},
	}
	for _, c := range cases {
		repo, perms, ok := target(ctx, e, c.request, c.named)
		if !ok || repo != c.repo || !reflect.DeepEqual(perms, c.perms) {
			t.Errorf("%s: %q %v %v, want %q %v", c.name, repo, perms, ok, c.repo, c.perms)
		}
	}
	if _, perms, _ := target(ctx, e, head+"\n", ""); perms["workflows"] != "write" {
		t.Errorf("own repository: %v", perms)
	}
}

// `plan --version` ends with the suite it was built from, as the release job checks of every tool.
func TestVersionEndsWithTheSuiteItWasBuiltFrom(t *testing.T) {
	info, ok := debug.ReadBuildInfo()
	want := "plan v" + Version + " (efiongs-fomo " + suiteVersion(info, ok) + ")\n"
	if code, out, _ := runPlan(t, t.TempDir(), "", "--version"); code != 0 || out != want {
		t.Errorf("exit %d, %q, want %q", code, out, want)
	}
}

// Run from the plan's worktree, submit uses the branch's own [plan] table: here the main checkout has none at all (the
// branch adds it), and the branch's one command fails with its own status, so nothing is pushed.
func TestSubmitFromTheWorktreeUsesTheBranchsPlanTable(t *testing.T) {
	p := gitfixture.New(t, map[string]string{"factory.toml": "linear_team = \"AB\"\n"}, nil)
	tree := filepath.Join(filepath.Dir(p.Main), "worktrees", "ab-5-tree")
	gitfixture.Git(t, p.Main, "worktree", "add", "-b", "wip/ab-5-tree", tree, "main")
	gitfixture.Write(t, tree, "factory.toml", factory+"\n[[plan.submit]]\nrun = [\"git\", \"-C\", \"no-such-folder\", \"status\"]\n")
	gitfixture.Git(t, tree, "commit", "-qam", "add [plan]")

	code, _, errs := runPlan(t, tree, "", "submit", "ab-5-tree", "--draft")
	if code != 128 || !strings.Contains(errs, "Not made: git exited with 128") {
		t.Errorf("code %d, stderr %q: want the branch's command to have run and failed", code, errs)
	}
	if out := gitfixture.Git(t, p.Main, "ls-remote", p.Origin, "refs/heads/wip/ab-5-tree"); out != "" {
		t.Errorf("pushed after a failed command: %q", out)
	}
	if code, _, errs := runPlan(t, p.Main, "", "submit", "ab-5-tree", "--draft"); code != 1 || !strings.Contains(errs, "has no [plan] table") {
		t.Errorf("from the main checkout: code %d, stderr %q", code, errs)
	}
}

// The warning about the main checkout comes last, and changes neither the exit code nor the path printed.
func TestNewWarnsAboutTheMainCheckoutLastAndNotWhenRefusedBeforeTheFetch(t *testing.T) {
	p := gitfixture.New(t, map[string]string{"factory.toml": factory}, map[string]string{"stray.txt": "x"})
	settings := t.TempDir()
	gitfixture.Write(t, settings, ".fomo-bin/"+filepath.Base(planworktree.Binary(settings, runtime.GOOS)), "launcher")
	if code, _, errs := runPlan(t, p.Main, "", "new", "Bad"); code != 1 || strings.Contains(errs, "warning") {
		t.Errorf("refused before the fetch: code %d, stderr %q", code, errs)
	}
	code, out, errs := runPlan(t, p.Main, "", "new", "one", "--settings-from", settings)
	if want := filepath.Join(p.Root, "worktrees", "one"); code != 0 || strings.TrimSpace(out) != want ||
		!strings.HasPrefix(errs, "warning: the main checkout "+p.Main+" has\n") || !strings.Contains(errs, "stray.txt") {
		t.Fatalf("code %d, stdout %q, stderr %q", code, out, errs)
	}
	// The branch now exists: refused before the fetch again, so no warning.
	code, _, errs = runPlan(t, p.Main, "", "new", "one", "--settings-from", settings)
	if code != 1 || errs != "Not made: branch wip/one already exists\n" {
		t.Errorf("code %d, stderr %q", code, errs)
	}
}

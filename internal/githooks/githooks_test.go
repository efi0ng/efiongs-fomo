package githooks_test

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/command"
	"github.com/efi0ng/efiongs-fomo/internal/gitfixture"
	"github.com/efi0ng/efiongs-fomo/internal/githooks"
	"github.com/efi0ng/efiongs-fomo/internal/githooks/repo"
	"github.com/efi0ng/efiongs-fomo/internal/launcher"
)

const everyEvent = `
[agents]

[[hooks.pre_commit]]
run = ["SELF", "commit", "{worktree}"]

[[hooks.commit_msg]]
run = ["SELF", "message", "{message}"]

[[hooks.pre_push]]
run = ["SELF", "push", "{main}", "{branch}", "{commit}"]
`

// Real git calls the placed hooks, from a clone and from a linked worktree whose own factory.toml has no steps: both use
// the main checkout's launcher and table, and act where git ran them. The folders have spaces in their names.
func TestGitRunsTheStepsFromTheCloneAndFromALinkedWorktree(t *testing.T) {
	p := newProject(t, everyEvent)
	self := strings.TrimSuffix(filepath.Base(p.self), ".exe")
	main := filepath.Join(p.Root, "main clone")
	gitfixture.Git(t, p.Root, "clone", p.Origin, main)
	placeLauncher(t, main)
	gitfixture.Git(t, main, "branch", "old")
	if err := githooks.On(main, io.Discard); err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(p.Root, "a work tree")
	gitfixture.Git(t, main, "worktree", "add", work, "old")
	want(t, p.runs(), ran("fomo", work, "fomo-agents install "+work))

	for _, dir := range []string{main, work} {
		if dir == work {
			gitfixture.Write(t, dir, "factory.toml", "# an old branch\n")
		}
		gitfixture.Git(t, dir, "commit", "--allow-empty", "-am", "change "+filepath.Base(dir))
		got := p.runs()
		if len(got) != 2 || !strings.Contains(got[0], ran(self, dir, "commit "+dir)) || !strings.Contains(got[1], "|message ") {
			t.Fatalf("a commit in %s ran:\n%s", dir, strings.Join(got, "\n"))
		}
		message := strings.TrimPrefix(strings.Split(got[1], "|")[2], "message ")
		if !filepath.IsAbs(message) || filepath.Base(message) != "COMMIT_EDITMSG" {
			t.Fatalf("{message} is %q", message)
		}
		head := gitfixture.Git(t, dir, "rev-parse", "HEAD")
		branch := gitfixture.Git(t, dir, "branch", "--show-current")
		gitfixture.Git(t, dir, "push", "--force", "origin", "HEAD:refs/heads/"+branch+"-pushed")
		want(t, p.runs(), ran(self, dir, "push "+main+" "+branch+"-pushed "+head))
	}

	t.Setenv(failVar, "|commit ")
	out, err := command.New("git", "-C", work, "commit", "--allow-empty", "-m", "refused").CombinedOutput()
	if err == nil || !strings.Contains(string(out), "pre-commit: refused:") {
		t.Fatalf("a failing step let the commit through: %v\n%s", err, out)
	}
}

// With no launcher a commit is refused, and a checkout or a merge goes on with a warning.
func TestWithoutALauncherACommitIsRefusedAndACheckoutGoesOn(t *testing.T) {
	p := newProject(t, "[agents]\n[hooks]\n")
	if err := githooks.On(p.Main, io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(p.Main, launcher.BinDir)); err != nil {
		t.Fatal(err)
	}
	out, err := command.New("git", "-C", p.Main, "commit", "--allow-empty", "-m", "no launcher").CombinedOutput()
	if err == nil || !strings.Contains(string(out), "pre-commit: refused: no launcher") {
		t.Fatalf("commit: %v\n%s", err, out)
	}
	var said strings.Builder
	if err := githooks.On(p.Main, &said); err != nil || !strings.Contains(said.String(), "hooks: warning: no launcher at ") {
		t.Fatalf("on again: %v\n%s", err, said.String())
	}
	work := filepath.Join(p.Root, "work")
	out, err = command.New("git", "-C", p.Main, "worktree", "add", "-b", "topic", work).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "post-checkout: warning: no launcher") {
		t.Fatalf("worktree add: %v\n%s", err, out)
	}
}

func TestOnRefusesAndWritesNothing(t *testing.T) {
	for _, c := range []struct {
		name, settings, says string
		spoil                func(t *testing.T, p project)
	}{
		{name: "no table", settings: "[agents]\n", says: "no [hooks] table"},
		{name: "hooksPath", settings: "[hooks]\n", says: "git config --file", spoil: func(t *testing.T, p project) {
			gitfixture.Git(t, p.Main, "config", "core.hooksPath", ".githooks")
		}},
		{name: "a linked worktree's hooksPath", settings: "[hooks]\n", says: "config.worktree", spoil: func(t *testing.T, p project) {
			work := filepath.Join(p.Root, "work")
			gitfixture.Git(t, p.Main, "worktree", "add", "-b", "topic", work)
			gitfixture.Git(t, p.Main, "config", "extensions.worktreeConfig", "true")
			gitfixture.Git(t, work, "config", "--worktree", "core.hooksPath", "elsewhere")
		}},
		{name: "another hook", settings: "[hooks]\n", says: "is in the way", spoil: func(t *testing.T, p project) {
			gitfixture.Write(t, p.Main, ".git/hooks/post-merge", "#!/bin/sh\nexit 0\n")
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := newProject(t, c.settings)
			if c.spoil != nil {
				c.spoil(t, p)
			}
			config := gitfixture.Git(t, p.Main, "config", "--list", "--show-origin")
			err := githooks.On(p.Main, io.Discard)
			if err == nil || !strings.Contains(err.Error(), c.says) {
				t.Fatalf("got %v, want a refusal with %q", err, c.says)
			}
			if _, err := os.Stat(filepath.Join(p.Main, ".git", "hooks", "pre-commit")); err == nil {
				t.Error("a hook was written")
			}
			if got := gitfixture.Git(t, p.Main, "config", "--list", "--show-origin"); got != config {
				t.Errorf("git's settings changed:\n%s", got)
			}
		})
	}
}

func TestASecondOnChangesNothingAndAChangedFactoryHookIsReplaced(t *testing.T) {
	p := newProject(t, "[hooks]\n")
	var out strings.Builder
	read := func() string {
		data, err := os.ReadFile(filepath.Join(p.Main, ".git", "hooks", "pre-push"))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	for range 2 {
		if err := githooks.On(p.Main, &out); err != nil {
			t.Fatal(err)
		}
	}
	first := read()
	if !strings.Contains(out.String(), "already on") || strings.Contains(first, "\r") {
		t.Fatalf("output %q, hook %q", out.String(), first)
	}
	gitfixture.Write(t, p.Main, ".git/hooks/pre-push", first+"# an older release's line\n")
	if err := githooks.On(p.Main, &out); err != nil || read() != first {
		t.Fatalf("the hook was not put back: %v", err)
	}
	if runtime.GOOS == "windows" {
		return // git reads no executable bit there
	}
	// git skips a hook that is not executable: it counts as off, a refused `on` leaves it, and `on` repairs it.
	hook := filepath.Join(p.Main, ".git", "hooks", "pre-push")
	if err := os.Chmod(hook, 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := repo.Locate(p.Main)
	if err != nil {
		t.Fatal(err)
	}
	check := func(mode os.FileMode, off bool) {
		t.Helper()
		info, err := os.Stat(hook)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := c.Off(); err != nil || got != off || info.Mode().Perm() != mode {
			t.Errorf("mode %o and off %v (%v), want %o and %v", info.Mode().Perm(), got, err, mode, off)
		}
	}
	check(0o644, true)
	gitfixture.Git(t, p.Main, "config", "core.hooksPath", "elsewhere")
	if err := githooks.On(p.Main, &out); err == nil {
		t.Fatal("core.hooksPath was not refused")
	}
	gitfixture.Git(t, p.Main, "config", "--unset", "core.hooksPath")
	check(0o644, true)
	if err := githooks.On(p.Main, &out); err != nil {
		t.Fatal(err)
	}
	check(0o755, false)
}

// Git's own variables, pointed at another repository, never reach the placing command; a file checkout places nothing.
func TestPlacingActsOnItsWorktreeAlone(t *testing.T) {
	p := newProject(t, "[agents]\n")
	decoy := filepath.Join(p.Root, "decoy")
	gitfixture.Git(t, p.Root, "init", decoy)
	t.Setenv("GIT_DIR", filepath.Join(decoy, ".git"))
	t.Setenv("GIT_WORK_TREE", decoy)
	// What `git -c` and a configured environment give a hook.
	for name, value := range map[string]string{"GIT_CONFIG": filepath.Join(decoy, "config"), "GIT_CONFIG_PARAMETERS": "'core.hooksPath'='elsewhere'",
		"GIT_CONFIG_COUNT": "1", "GIT_CONFIG_KEY_0": "core.hooksPath", "GIT_CONFIG_VALUE_0": "elsewhere"} {
		t.Setenv(name, value)
	}
	p.hook(p.Main, "post-checkout", "", launcher.Source{}, "a", "b", "0")
	if got := p.runs(); got != nil {
		t.Fatalf("a file checkout ran %v", got)
	}
	p.hook(p.Main, "post-checkout", "", launcher.Source{}, "a", "b", "1")
	got := p.runs()
	if len(got) != 1 || got[0] != ran("fomo", p.Main, "fomo-agents install "+p.Main)+"|GIT_DIR= GIT_WORK_TREE=" {
		t.Fatalf("ran %q", got)
	}
}

func TestAFailedInstallIsTriedOnceWithTheNewestSuiteAndNeverFails(t *testing.T) {
	p := newProject(t, "[agents]\n")
	t.Setenv("AFT_CACHE", filepath.Join(p.Root, "cache"))
	source := releases(t)
	install := "install " + p.Main

	t.Setenv(failVar, "fomo|")
	code, out := p.hook(p.Main, "post-merge", "", source, "0")
	want(t, p.runs(), ran("fomo", p.Main, "fomo-agents "+install), ran("fomo-agents", p.Main, install))
	if code != 0 || strings.Contains(out, "warning:") {
		t.Fatalf("rescued install: status %d\n%s", code, out)
	}

	t.Setenv(failVar, "install")
	code, out = p.hook(p.Main, "post-merge", "", source, "0")
	if runs := p.runs(); len(runs) != 2 || code != 0 || strings.Count(out, "post-merge: warning:") != 1 {
		t.Fatalf("both failing: status %d, %d runs\n%s", code, len(runs), out)
	}
	for _, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		if !strings.HasPrefix(line, "post-merge: ") {
			t.Errorf("a line without the event's name: %q", line)
		}
	}
}

func TestEachPushedRefHasItsOwnBranchAndCommitAndADeletedRefNone(t *testing.T) {
	p := newProject(t, "[[hooks.pre_push]]\nrun = [\"SELF\", \"{branch}\", \"{commit}\"]\n")
	self := strings.TrimSuffix(filepath.Base(p.self), ".exe")
	first := gitfixture.Git(t, p.Main, "rev-parse", "HEAD")
	gitfixture.Git(t, p.Main, "tag", "-a", "v1", "-m", "v1")
	tag := gitfixture.Git(t, p.Main, "rev-parse", "v1")
	gitfixture.Git(t, p.Main, "commit", "--allow-empty", "-m", "second")
	second := gitfixture.Git(t, p.Main, "rev-parse", "HEAD")
	zero := strings.Repeat("0", 40)
	stdin := "refs/heads/a " + first + " refs/heads/one " + zero + "\r\n" +
		"(delete) " + zero + " refs/heads/gone " + first + "\n" +
		"HEAD " + second + " refs/heads/two " + zero + "\n" +
		"refs/tags/v1 " + tag + " refs/tags/v1 " + zero + "\n"
	if code, out := p.hook(p.Main, "pre-push", stdin, launcher.Source{}); code != 0 {
		t.Fatalf("status %d\n%s", code, out)
	}
	want(t, p.runs(), ran(self, p.Main, "one "+first), ran(self, p.Main, "two "+second), ran(self, p.Main, "refs/tags/v1 "+first))
	if code, out := p.hook(p.Main, "pre-push", "three fields only\n", launcher.Source{}); code != 1 || p.runs() != nil {
		t.Fatalf("an unreadable line: status %d\n%s", code, out)
	}
}

func TestEveryStepReportsBeforeTheRefusal(t *testing.T) {
	p := newProject(t, `
[[hooks.pre_commit]]
run = ["SELF", "one"]
[[hooks.pre_commit]]
run = ["{main}/no such program"]
[[hooks.pre_commit]]
run = ["SELF", "three"]
`)
	self := strings.TrimSuffix(filepath.Base(p.self), ".exe")
	t.Setenv(failVar, "|one|")
	gitfixture.Write(t, p.Main, "leak.txt", fakeSecret()+"\n")
	gitfixture.Git(t, p.Main, "add", "leak.txt")
	code, out := p.hook(p.Main, "pre-commit", "", launcher.Source{})
	want(t, p.runs(), ran(self, p.Main, "one"), ran(self, p.Main, "three"))
	// The scan and both failing steps each refuse, and the step after them still runs.
	if code != 1 || strings.Count(out, "pre-commit: refused:") != 3 || !strings.Contains(out, "gitleaks: github-pat in 'leak.txt'") || !strings.Contains(out, `pre-commit: ran "three"`) {
		t.Fatalf("status %d\n%s", code, out)
	}
}

// The table refuses what it does not know inside itself only, and a commit is refused when it cannot be read.
func TestTheTableIsReadStrictlyInsideItselfOnlyAndACommitFailsClosed(t *testing.T) {
	p := newProject(t, "[hooks]\n")
	for settings, says := range map[string]string{
		"unknown = 1\n[other]\nkey = 2\n[hooks]\n":   "",
		"[hooks]\npre_comit = []\n":                  "unknown key hooks.pre_comit",
		"[[hooks.pre_commit]]\nrun = []\n":           "run is missing",
		"[[hooks.pre_commit]]\nrun = [\"{branch}\"]": "{branch}",
		"[agents]\n": "no [hooks] table",
		"[hooks\n":   "cannot read",
	} {
		gitfixture.Write(t, p.Main, "factory.toml", settings)
		code, out := p.hook(p.Main, "pre-commit", "", launcher.Source{})
		if wantCode := min(len(says), 1); code != wantCode || !strings.Contains(out, says) {
			t.Errorf("%q: status %d, want %d with %q\n%s", settings, code, wantCode, says, out)
		}
	}
	if err := os.Remove(filepath.Join(p.Main, "factory.toml")); err != nil {
		t.Fatal(err)
	}
	if code, out := p.hook(p.Main, "commit-msg", "", launcher.Source{}, "message"); code != 1 {
		t.Errorf("no factory.toml: status %d\n%s", code, out)
	}
}

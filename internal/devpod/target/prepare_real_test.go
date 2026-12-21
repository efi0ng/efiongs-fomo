package target_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/config"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/session"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/target"
	"github.com/efi0ng/efiongs-fomo/internal/modellogin"
)

// A Linux target's own shell, git and grep run the session's scripts for real: a clone with a fake `fomo plan new` (it makes the
// worktree with git, as the real one does, and refuses a plan named "refused") and a fake fomo-agents. Claims 1, 5 and 8 against
// a real `git worktree list`, and the token file's mode.
func TestARealCloneGivesItsWorktreeOnceAndRefusesWhatGitStillListsAfterItsFolderIsGone(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the Linux target's scripts are run by sh on a Linux machine")
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is not installed here")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	root, _ := filepath.EvalSymlinks(t.TempDir())
	t.Setenv("HOME", root)
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(root, "gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	clone, folder := filepath.Join(root, "clone"), filepath.Join(root, "fomo")
	git := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", clone, "-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	write := func(path, text string, mode os.FileMode) {
		t.Helper()
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(text), mode); err != nil {
			t.Fatal(err)
		}
	}
	os.MkdirAll(clone, 0o755)
	git("init", "-q", "--initial-branch=main")
	write(filepath.Join(clone, "factory.toml"), "[agents]\nharnesses = [\"claude\"]\n", 0o644)
	git("add", "factory.toml")
	git("commit", "-q", "-m", "one")
	write(filepath.Join(clone, ".fomo-bin", "fomo"), `#!/bin/sh
echo "$@" >> `+filepath.Join(root, "plan-new.log")+`
[ "$3" != refused ] || { echo "Not made: $PWD/.env is missing (required by [plan] copy)" >&2; exit 1; }
tree="$(dirname "$PWD")/trees/$3"
git -c user.name=t -c user.email=t@example.com worktree add -q -b "wip/$3" "$tree" >&2 && echo "carrying on from origin/wip/$3" >&2 && echo "$tree"
`, 0o755)
	write(filepath.Join(folder, "tools", "bin", "fomo-agents"), "#!/bin/sh\nmkdir -p \"$4/.fomo\" && echo \"placed 3 skills and 2 agents in $4\"\n", 0o755)
	write(filepath.Join(folder, "model.env"), "CLAUDE_CODE_OAUTH_TOKEN="+claudeCanary+"\n", 0o600)

	w := newWorld(t, config.Linux, modellogin.Answer{V: 1, Token: chatgptCanary})
	w.srv.Shell, w.srv.Reply = bash, nil
	w.tgt.Folder, w.tgt.PathFirst, w.tgt.Products = folder, nil, map[string]string{"alpha": clone}
	w.cfg.Report = &config.Report{Broker: "nats://broker.example:4222", DriverCredentialsFile: "driver.json", Kind: "dev"}
	tokens, said := &fakeTokens{}, []string{}
	start := func(name string) (*openTab, error) {
		task, _ := session.ForPlan(name)
		a := target.Product{Repo: "alpha", Root: "."}
		q := w.request(task, "claude", []target.Product{a}, &a, "", "")
		tab := &openTab{}
		q.Local, q.Tokens, q.Say = tab, tokens, func(s string) { said = append(said, s) }
		return tab, target.Start(context.Background(), q)
	}
	tab, err := start("p1")
	if err != nil {
		t.Fatal(err)
	}
	tree := filepath.Join(root, "trees", "p1")
	if _, err := os.Stat(filepath.Join(tree, ".fomo")); err != nil || len(tab.argv) != 1 || !strings.Contains(strings.Join(said, "\n"), "worktree: made "+tree) {
		t.Fatalf("the worktree and package: %v, tabs %d, said %q", err, len(tab.argv), said)
	}
	file := filepath.Join(folder, "tokens", tokens.jobs[0]+".json")
	if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the token file: %v, %v", info, err)
	}
	// A second session of the plan carries on in the same worktree.
	said = nil
	if _, err := start("p1"); err != nil {
		t.Fatal(err)
	}
	if log, _ := os.ReadFile(filepath.Join(root, "plan-new.log")); strings.Count(string(log), "plan new p1") != 1 || !strings.Contains(strings.Join(said, "\n"), "worktree: carrying on in "+tree) {
		t.Errorf("plan new ran again: %q, said %q", log, said)
	}
	// The folder is deleted by hand: git still lists it, and nothing more is made.
	os.RemoveAll(tree)
	before := len(tokens.jobs)
	if _, err := start("p1"); err == nil || !strings.Contains(err.Error(), "worktree prune") || len(tokens.jobs) != before {
		t.Errorf("a gone folder: %v, tokens %d -> %d", err, before, len(tokens.jobs))
	}
	// plan new's own refusal.
	if _, err := start("refused"); err == nil || !strings.Contains(err.Error(), "Not made: "+clone+"/.env is missing") || len(tokens.jobs) != before {
		t.Errorf("plan new's refusal: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "trees", "refused")); err == nil {
		t.Error("a worktree was made for the refused plan")
	}
}

// A token file the launcher never deleted (its tab was closed first) goes at the next launch once it is older than a token lives;
// a younger one (another running session reads it), a file of another name and a caller's own token file stay.
func TestAnOldTokenFileOfTheFactoryGoesAtTheNextLaunchAndNothingElseDoes(t *testing.T) {
	forEachSystem(t, func(t *testing.T, a *account) {
		a.remote.Target.Products = map[string]string{"alpha": a.root}
		dir := filepath.Join(a.remote.Target.Folder, "tokens")
		os.MkdirAll(dir, 0o755)
		file := func(name string, age time.Duration) string {
			p := filepath.Join(dir, name)
			if err := os.WriteFile(p, []byte("{}"), 0o600); err != nil {
				t.Fatal(err)
			}
			when := time.Now().Add(-age)
			os.Chtimes(p, when, when)
			return p
		}
		old, young, other := file("factory-p1-aa.json", 13*time.Hour), file("factory-p1-bb.json", 11*time.Hour), file("mine-old.json", 30*time.Hour)
		start := func(own string) {
			t.Helper()
			ap := target.Product{Repo: "alpha", Root: "."}
			cfg := config.Config{KnownHostsFile: filepath.Join(a.root, "known_hosts"), Report: &config.Report{Kind: "dev"}}
			cfg.Targets = []config.Target{a.remote.Target}
			q := target.SessionRequest{Config: cfg, Target: a.remote.Target, Task: plan(t, "p1"), Harness: "claude", Remote: a.remote,
				Products: []target.Product{ap}, Cwd: a.root, ProgressToken: own, Tokens: &fakeTokens{}, Local: &openTab{}, Say: func(string) {}}
			if err := target.Start(context.Background(), q); err != nil {
				t.Fatal(err)
			}
		}
		start(filepath.Join(a.root, "own.json"))
		for _, p := range []string{old, young, other} {
			if _, err := os.Stat(p); err != nil {
				t.Errorf("a caller's own token left %s removed", filepath.Base(p))
			}
		}
		start("")
		if _, err := os.Stat(old); err == nil {
			t.Error("the old token file stays")
		}
		for _, p := range []string{young, other} {
			if _, err := os.Stat(p); err != nil {
				t.Errorf("%s was removed", filepath.Base(p))
			}
		}
	})
}

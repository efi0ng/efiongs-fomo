package preflight_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/review/config"
	"github.com/efi0ng/efiongs-fomo/internal/review/preflight"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com", "GIT_CONFIG_GLOBAL=", "GIT_CONFIG_SYSTEM=")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// clone is a work tree whose origin is a bare repository, with main pushed.
func clone(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	origin, work := filepath.Join(root, "origin.git"), filepath.Join(root, "work")
	git(t, root, "init", "-q", "--bare", "-b", "main", origin)
	git(t, root, "init", "-q", "-b", "main", work)
	git(t, work, "remote", "add", "origin", origin)
	if err := os.WriteFile(filepath.Join(work, "review.toml"), []byte("model_cap_usd = 2\npod_cap_usd = 0.5\n[limits]\nharness_seconds = 600\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, work, "add", "-A")
	git(t, work, "commit", "-q", "-m", "base")
	git(t, work, "push", "-q", "origin", "main")
	return work
}

// Claim 4: a head that origin's branch is not at (not pushed, or the branch not there) is refused; the pushed head passes.
func TestAHeadOriginDoesNotHaveIsRefused(t *testing.T) {
	work := clone(t)
	pushed := git(t, work, "rev-parse", "HEAD")
	if err := preflight.Head(context.Background(), work, "main", pushed[:9]); err != nil {
		t.Fatalf("the pushed head was refused: %v", err)
	}
	git(t, work, "commit", "-q", "--allow-empty", "-m", "local only")
	if err := preflight.Head(context.Background(), work, "main", git(t, work, "rev-parse", "HEAD")); err == nil || !strings.Contains(err.Error(), "push the head") {
		t.Errorf("an unpushed head: %v", err)
	}
	if err := preflight.Head(context.Background(), work, "wip/x", pushed); err == nil || !strings.Contains(err.Error(), "no branch") {
		t.Errorf("a branch origin lacks: %v", err)
	}
}

// Claim: caps above the same file's on origin/<base_branch> are refused (each of the three), equal or lower ones pass,
// and a config the base branch lacks passes with a note.
func TestCapsAboveTheBaseBranchsAreRefused(t *testing.T) {
	work := clone(t)
	git(t, work, "fetch", "-q", "origin")
	ctx, path := context.Background(), filepath.Join(work, "review.toml")
	cfg := config.Config{BaseBranch: "main", ModelCapUSD: 2, PodCapUSD: 0.5, Limits: config.Limits{HarnessS: 600}}
	if _, err := preflight.Caps(ctx, path, cfg); err != nil {
		t.Fatalf("equal caps: %v", err)
	}
	cfg.ModelCapUSD, cfg.PodCapUSD, cfg.Limits.HarnessS = 1, 0.1, 60
	if _, err := preflight.Caps(ctx, path, cfg); err != nil {
		t.Fatalf("lower caps: %v", err)
	}
	for name, raise := range map[string]func(*config.Config){
		"model_cap_usd":          func(c *config.Config) { c.ModelCapUSD = 2.01 },
		"pod_cap_usd":            func(c *config.Config) { c.PodCapUSD = 1 },
		"limits.harness_seconds": func(c *config.Config) { c.Limits.HarnessS = 601 },
	} {
		c := cfg
		raise(&c)
		if _, err := preflight.Caps(ctx, path, c); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s raised: %v", name, err)
		}
	}
	other := filepath.Join(work, "new.toml")
	if err := os.WriteFile(other, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if skipped, err := preflight.Caps(ctx, other, cfg); err != nil || !strings.Contains(skipped, "not on origin/main") {
		t.Errorf("a config the base lacks: skipped %q, %v", skipped, err)
	}
	if skipped, err := preflight.Caps(ctx, filepath.Join(t.TempDir(), "x.toml"), cfg); err != nil || skipped == "" {
		t.Errorf("a config outside any work tree: skipped %q, %v", skipped, err)
	}
}

// Claim: a config that drops [model_login] while the same file on origin/<base_branch> has it is refused, so a branch
// cannot move its own run onto the paid key; keeping it, or a base without it, passes.
func TestDroppingTheModelLoginIsRefused(t *testing.T) {
	work := clone(t)
	ctx, path := context.Background(), filepath.Join(work, "review.toml")
	cfg := config.Config{BaseBranch: "main", ModelCapUSD: 2, PodCapUSD: 0.5, Limits: config.Limits{HarnessS: 600}}
	git(t, work, "fetch", "-q", "origin")
	if _, err := preflight.Caps(ctx, path, cfg); err != nil {
		t.Fatalf("a base with no login, a config with none: %v", err)
	}
	if err := os.WriteFile(path, []byte("model_cap_usd = 2\npod_cap_usd = 0.5\n[limits]\nharness_seconds = 600\n[model_login]\nsubject = \"models.login\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, work, "commit", "-q", "-am", "login")
	git(t, work, "push", "-q", "origin", "main")
	git(t, work, "fetch", "-q", "origin")
	if _, err := preflight.Caps(ctx, path, cfg); err == nil || !strings.Contains(err.Error(), "model_login") {
		t.Errorf("a dropped login: %v", err)
	}
	cfg.ModelLogin = config.ModelLogin{Subject: "models.login"}
	if _, err := preflight.Caps(ctx, path, cfg); err != nil {
		t.Errorf("a kept login: %v", err)
	}
}

// Package preflight holds the refusals of a paid run that need git on the caller's machine: a head the remote does not
// have, and caps above the base branch's. Both are decided before any lease, so nothing is paid for a run that cannot
// or must not happen.
package preflight

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/command"
	"github.com/efi0ng/efiongs-fomo/internal/review/config"
)

func git(ctx context.Context, dir string, args ...string) (string, error) {
	out, err := command.Context(ctx, "git", append([]string{"-C", dir}, args...)...).Output()
	return strings.TrimSpace(string(out)), err
}

// Head refuses a head that origin's branch is not at, so a pod is never paid for a clone that then stops on "head
// moved". head may be an abbreviated commit id.
func Head(ctx context.Context, dir, branch, head string) error {
	ref := "refs/heads/" + branch
	out, err := git(ctx, dir, "ls-remote", "origin", ref)
	if err != nil {
		return fmt.Errorf("origin's branch %s could not be read (git ls-remote): %w", branch, err)
	}
	for _, line := range strings.Split(out, "\n") {
		if sha, name, ok := strings.Cut(line, "\t"); ok && name == ref {
			if head == "" || !strings.HasPrefix(sha, head) {
				return fmt.Errorf("origin's %s is at %.7s, not at %.7s: push the head first", branch, sha, head)
			}
			return nil
		}
	}
	return fmt.Errorf("origin has no branch %s: push it first", branch)
}

// Caps refuses a config whose caps are above the same file's on origin/<base_branch>, or that drops a [model_login] the base has (that
// would move its run onto the paid key), so a branch never raises the caps
// of its own paid run; a raise is a change the owner approves. A config outside a git work tree, in one with no
// origin/<base_branch>, or that the base branch does not have yet (a new config is approved with its PR) is not
// compared; skipped says so.
func Caps(ctx context.Context, path string, cfg config.Config) (skipped string, err error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	dir, name := filepath.Dir(abs), filepath.Base(abs)
	prefix, err := git(ctx, dir, "rev-parse", "--show-prefix")
	if err != nil {
		return "the config is not in a git work tree", nil
	}
	ref := "origin/" + cfg.BaseBranch
	if _, err := git(ctx, dir, "rev-parse", "--verify", "-q", ref+"^{commit}"); err != nil {
		return ref + " is not in the config's repository", nil
	}
	text, err := git(ctx, dir, "show", ref+":"+prefix+name)
	if err != nil {
		return fmt.Sprintf("%s%s is not on %s; a new config's caps are approved with its PR", prefix, name, ref), nil
	}
	var base config.Config
	if _, err := toml.Decode(text, &base); err != nil {
		return "", fmt.Errorf("the config on %s cannot be read: %w", ref, err)
	}
	for _, c := range []struct {
		name      string
		now, then float64
	}{
		{"model_cap_usd", cfg.ModelCapUSD, base.ModelCapUSD},
		{"pod_cap_usd", cfg.PodCapUSD, base.PodCapUSD},
		{"limits.harness_seconds", float64(cfg.Limits.HarnessS), float64(base.Limits.HarnessS)},
	} {
		if c.now > c.then {
			return "", fmt.Errorf("%s is %g, above %g on %s: a branch does not raise the caps of its own run; a raise is a change the owner approves", c.name, c.now, c.then, ref)
		}
	}
	if base.ModelLogin.Set() && !cfg.ModelLogin.Set() {
		return "", fmt.Errorf("model_login is dropped, while it is on %s: a branch does not move its own run onto the paid key; that is a change the owner approves", ref)
	}
	return "", nil
}

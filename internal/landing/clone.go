package landing

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
)

// EnsureClone makes the job's clone of the release's repository when it is not there: the same origin and ssh
// command as the release, and the bot as committer, so a merge in it has an author the pull request cannot choose.
func (e Env) EnsureClone(ctx context.Context, work string) error {
	if _, err := os.Stat(filepath.Join(work, ".git")); err == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(work), 0o755); err != nil {
		return err
	}
	code, url := e.git(ctx, e.Release, "remote", "get-url", "origin")
	if code != 0 || url == "" {
		return fmt.Errorf("the release's origin could not be read: %s", url)
	}
	settings := [][2]string{{"user.name", e.Settings.BotName}, {"user.email", e.Settings.BotEmail}}
	if code, ssh := e.git(ctx, e.Release, "config", "--get", "core.sshCommand"); code == 0 && ssh != "" {
		settings = append(settings, [2]string{"core.sshCommand", ssh})
	}
	args := []string{"clone", "-q"}
	for _, s := range settings {
		args = append(args, "-c", s[0]+"="+s[1])
	}
	ctx, cancel := context.WithTimeout(ctx, seconds(e.Settings.Limits.Clone))
	defer cancel()
	if code, text := e.Git(ctx, filepath.Dir(work), append(args, url, work)...); code != 0 {
		os.RemoveAll(work) // a killed clone leaves a half one
		return fmt.Errorf("could not clone %s into %s: %s", url, work, text)
	}
	return nil
}

// CheckoutHead fetches the branch and the target and leaves the clone clean on the branch at exactly head: an error
// text when it cannot (the commit is gone from the branch: it was force-pushed away).
func (e Env) CheckoutHead(ctx context.Context, work, branch, target, head string) string {
	if code, text := e.git(ctx, work, "fetch", "-q", "origin", "+refs/heads/"+branch+":refs/remotes/origin/"+branch,
		"+refs/heads/"+target+":refs/remotes/origin/"+target); code != 0 {
		return fmt.Sprintf("could not fetch %s from origin: %s", branch, text)
	}
	e.git(ctx, work, "checkout", "-q", "-f", "--detach") // whatever branch was out, so -B may move it
	e.git(ctx, work, "clean", "-fdq")
	if code, text := e.git(ctx, work, "checkout", "-q", "-f", "-B", branch, head); code != 0 {
		return fmt.Sprintf("could not check out the pinned commit %s of %s: %s", head[:7], branch, text)
	}
	return ""
}

// FetchTarget is origin's head of target, fetched into the clone.
func (e Env) FetchTarget(ctx context.Context, work, target string) (string, error) {
	if code, text := e.git(ctx, work, "fetch", "-q", "origin", "+refs/heads/"+target+":refs/remotes/origin/"+target); code != 0 {
		return "", fmt.Errorf("could not fetch %s from origin: %s", target, text)
	}
	code, head := e.git(ctx, work, "rev-parse", "origin/"+target)
	if code != 0 || !sha.MatchString(head) {
		return "", fmt.Errorf("could not read origin/%s", target)
	}
	return head, nil
}

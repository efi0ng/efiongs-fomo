package pages

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/efi0ng/efiongs-fomo/command"
)

type gitResult struct {
	code   int
	stderr string
}

// git runs git in dir with the settings' helper as the only credential source. An empty credential.helper resets
// git's own list (the machine's system one would push as its owner). No GIT_* variable passes: tracing would print the
// credential, and a caller's repository, index or config variables (a git hook's) would point git at the caller's
// repository or add a helper.
func git(s *Settings, dir string, args ...string) (gitResult, error) {
	full := []string{"-c", "credential.helper=", "-c", "core.askPass=", "-c", "commit.gpgsign=false",
		"-c", "user.name=efiongs-fomo-pages", "-c", "user.email=pages@localhost"}
	if s.Helper != "" {
		full = append(full, "-c", "credential.helper=!"+s.Helper)
	}
	cmd := command.New("git", append(full, args...)...)
	cmd.Dir = dir
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(kv), "GIT_") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=", "SSH_ASKPASS=", "GCM_INTERACTIVE=never")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err := cmd.Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return gitResult{0, stderr.String()}, nil
	case errors.As(err, &exit):
		return gitResult{exit.ExitCode(), stderr.String()}, nil
	}
	return gitResult{}, notPublished("cannot run git: %v", err)
}

// mustGit is git for a step whose failure ends the command.
func mustGit(s *Settings, dir string, args ...string) error {
	r, err := git(s, dir, args...)
	if err != nil {
		return err
	}
	if r.code != 0 {
		why := scrub(s, r.stderr)
		if why == "" {
			why = strconv.Itoa(r.code)
		}
		return notPublished("git %s failed: %s", args[0], why)
	}
	return nil
}

package landing

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/command"
)

// Git runs git in dir and says how it ended: the exit code and the output (the output only on success; the error
// text too on failure). A git that could not be started or was cut by the context ends with code -1.
type Git func(ctx context.Context, dir string, args ...string) (int, string)

// ExecGit is the real git.
func ExecGit(ctx context.Context, dir string, args ...string) (int, string) {
	cmd := command.Context(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	err := cmd.Run()
	text := strings.TrimSpace(out.String())
	if err == nil {
		return 0, text
	}
	if failed := strings.TrimSpace(errs.String()); failed != "" {
		text = strings.TrimSpace(text + "\n" + failed)
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode(), text
	}
	return -1, strings.TrimSpace(text + "\n" + err.Error())
}

// IsAncestor says whether commit is an ancestor of ref in dir. Only git's exit status 1 means it is not: any other
// failure is an error, which says nothing about the commit.
func IsAncestor(ctx context.Context, git Git, dir, commit, ref string) (bool, error) {
	switch code, text := git(ctx, dir, "merge-base", "--is-ancestor", commit, ref); code {
	case 0:
		return true, nil
	case 1:
		return false, nil
	default:
		return false, fmt.Errorf("git cannot tell whether %s is on %s: %s", commit, ref, text)
	}
}

// Command is one program the job runs: the project's command or the scope code.
type Command struct {
	Argv    []string
	Dir     string
	Env     []string // exactly this environment
	Stdin   string
	Timeout time.Duration
}

// Result is how a Command ended. Err is set when it could not be started or ran out of time.
type Result struct {
	Stdout, Stderr string
	Code           int
	Err            error
}

// Runner runs a Command.
type Runner func(ctx context.Context, c Command) Result

// ExecRunner is the real runner.
func ExecRunner(ctx context.Context, c Command) Result {
	ctx, cancel := context.WithTimeout(ctx, c.Timeout)
	defer cancel()
	cmd := command.Context(ctx, c.Argv[0], c.Argv[1:]...)
	cmd.Dir, cmd.Env = c.Dir, c.Env
	cmd.WaitDelay = time.Second // a child that outlives the kill must not hold the run
	cmd.Stdin = strings.NewReader(c.Stdin)
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	err := cmd.Run()
	result := Result{Stdout: out.String(), Stderr: errs.String()}
	var exit *exec.ExitError
	switch {
	case err == nil:
	case ctx.Err() != nil:
		result.Code, result.Err = -1, fmt.Errorf("no answer in %s", c.Timeout)
	case errors.As(err, &exit):
		result.Code = exit.ExitCode()
	default:
		result.Code, result.Err = -1, err
	}
	return result
}

// lastLine is the last non-empty line of text, for a reason that must stay short.
func lastLine(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

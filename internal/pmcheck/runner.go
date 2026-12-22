package pmcheck

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/command"
)

// The time limits of the programs the check runs. `dev-pod list` prints only at the end: it allows the pool 30 s and
// each pod 90 s, and one dead pod must not fail the list.
const (
	hcLimit         = 10 * time.Second
	gitLimit        = 30 * time.Second
	ghLimit         = 30 * time.Second
	needsYouLimit   = 20 * time.Second
	devPodLimit     = 180 * time.Second
	linearLimit     = 60 * time.Second
	killWaitDelay   = time.Second // a child that outlives its kill, or holds the output, must not hold the run
	maxReasonLength = 200
)

// Call is one program to run: its command line, the folder it runs in ("" is the current one) and its time limit.
type Call struct {
	Argv    []string
	Dir     string
	Timeout time.Duration
}

// Result is how a Call ended. Err is set when the program could not be started or ran out of time; Code is then -1.
type Result struct {
	Stdout, Stderr string
	Code           int
	Err            error
}

// Runner runs a Call. Tests stand in for the programs with their own.
type Runner interface {
	Run(ctx context.Context, c Call) Result
}

// ExecRunner runs the real programs. Their standard output and error are kept apart, and neither reaches the
// check's own output: the error is only ever the source of a FAILED reason.
type ExecRunner struct{}

// Run starts the program by name (found on the path, so Windows' .exe is found too).
func (ExecRunner) Run(ctx context.Context, c Call) Result {
	ctx, cancel := context.WithTimeout(ctx, c.Timeout)
	defer cancel()
	cmd := command.Context(ctx, c.Argv[0], c.Argv[1:]...)
	cmd.Dir = c.Dir
	cmd.Env = childEnv(os.Environ())
	cmd.WaitDelay = killWaitDelay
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

// childEnv is the environment of a program the check runs. HC_TERMINAL_ID is taken out, so no program takes the
// check for an agent's terminal; git must never wait for a password.
func childEnv(env []string) []string {
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		if !strings.HasPrefix(kv, "HC_TERMINAL_ID=") {
			out = append(out, kv)
		}
	}
	return append(out, "GIT_TERMINAL_PROMPT=0")
}

// reason is why a finished Call counts as failed, or "" when it succeeded: the program, then the line of its
// error that says why (errorLine). prog names the program as the PM would type it, e.g. "gh pr list".
func (r Result) reason(prog string) string {
	switch {
	case r.Err != nil:
		return prog + ": " + lastLine(r.Err.Error())
	case r.Code != 0:
		why := errorLine(r.Stderr)
		if why == "" {
			why = fmt.Sprintf("exit %d", r.Code)
		}
		return prog + ": " + why
	}
	return ""
}

// errorLine is the first line of text that starts "fatal:" or "error:", or else its last non-empty line. Git
// puts its reason on such a line and may follow it with advice ("Please make sure ... / and the repository
// exists."), whose last line says nothing about what failed.
func errorLine(text string) string {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if lower := strings.ToLower(line); strings.HasPrefix(lower, "fatal:") || strings.HasPrefix(lower, "error:") {
			return line
		}
	}
	return lastLine(text)
}

// lastLine is the last non-empty line of text.
func lastLine(text string) string {
	lines := strings.Split(strings.ReplaceAll(text, "\r", ""), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if line := strings.TrimSpace(lines[i]); line != "" {
			return line
		}
	}
	return ""
}

// failed is the FAILED line for a reason: one line, cut at 200 characters.
func failed(reason string) string {
	reason = strings.Join(strings.Fields(reason), " ")
	line := "FAILED: " + reason
	if r := []rune(line); len(r) > maxReasonLength {
		return string(r[:maxReasonLength])
	}
	return line
}

// launcher is the project's own `fomo` in dir: .fomo-bin/fomo, or fomo.exe where that is the file.
func launcher(dir string) string {
	path := filepath.Join(dir, ".fomo-bin", "fomo")
	if runtime.GOOS == "windows" {
		if _, err := os.Stat(path); err != nil {
			return path + ".exe"
		}
	}
	return path
}

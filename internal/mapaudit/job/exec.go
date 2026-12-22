package job

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/efi0ng/efiongs-fomo/command"
)

// stopGrace is how long `review` has to release its lease after the job is told to stop.
const stopGrace = time.Minute

// ExecGit is Deps.Git on this machine.
func ExecGit(ctx context.Context, dir string, env []string, args ...string) (string, error) {
	cmd := command.Context(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

// ExecLaunch is Deps.Launch on this machine: the program's output, both streams, goes line by line to out. A stop of the job
// asks the program to end (it then releases its pod) before it is killed.
func ExecLaunch(ctx context.Context, dir string, argv, env []string, out func(string)) (int, error) {
	cmd := command.Context(ctx, argv[0], argv[1:]...)
	cmd.Dir, cmd.Env = dir, env
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = stopGrace
	reader, writer := io.Pipe()
	cmd.Stdout, cmd.Stderr = writer, writer
	done := make(chan struct{})
	go func() {
		defer close(done)
		lines := bufio.NewScanner(reader)
		lines.Buffer(make([]byte, 64<<10), 1<<20)
		for lines.Scan() {
			out(lines.Text())
		}
		_, _ = io.Copy(io.Discard, reader) // a line too long to scan is dropped; the program must never block on its output
	}()
	err := cmd.Run()
	_ = writer.Close()
	<-done
	var exit *exec.ExitError
	if errors.As(err, &exit) && ctx.Err() == nil {
		return exit.ExitCode(), nil
	}
	if err != nil {
		return -1, err
	}
	return 0, nil
}

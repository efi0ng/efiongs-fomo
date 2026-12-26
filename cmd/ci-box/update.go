package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"time"

	starter "github.com/efi0ng/efiongs-fomo/command"
	"github.com/efi0ng/efiongs-fomo/internal/agentpkg"
	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/update"
	"github.com/efi0ng/efiongs-fomo/internal/interrupt"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/machinedir"
)

// selfUpdateCommand is what a product box's timer runs, as the daemon's user.
func selfUpdateCommand(args []string, out io.Writer) error {
	if len(args) > 0 {
		return usageError("self-update takes no argument")
	}
	if _, err := os.Stat(cibox.ProductCopy); err != nil {
		return fmt.Errorf("self-update is a product box's, which has %s: %w", cibox.ProductCopy, err)
	}
	box := cibox.FactoryProductBox()
	ctx, stop := interrupt.Context()
	defer stop()
	return update.Run(ctx, box, update.Deps{
		Newest: func(context.Context) (string, error) {
			return agentpkg.Highest(agentpkg.DefaultRepo, machinedir.Current().HostFiles())
		},
		Jobs: daemon.JobRunner{Binary: box.Program("job-runner"), Config: box.JobConfig(), Credentials: box.JobCaller()},
		Exec: execIn,
		Now:  time.Now,
		Say:  func(line string) { fmt.Fprintln(out, line) },
	})
}

// execIn runs a command in dir: its exit code, and its output with the error stream.
func execIn(ctx context.Context, dir string, argv ...string) (int, string) {
	cmd := starter.Context(ctx, argv[0], argv[1:]...)
	cmd.Dir, cmd.WaitDelay = dir, time.Second
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return 0, out.String()
	case errors.As(err, &exit):
		return exit.ExitCode(), out.String()
	}
	return -1, err.Error()
}

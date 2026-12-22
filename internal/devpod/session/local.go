package session

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"time"

	"github.com/efi0ng/efiongs-fomo/command"
)

// Local is the caller's own machine: the programs it has (`hc`, Herdr's window) and a way to run one. A test gives its own.
type Local interface {
	Has(program string) bool
	// Run is the program with its arguments, its output (both streams) and its exit status; an error is a program that
	// could not start or ran past the time.
	Run(ctx context.Context, argv []string, within time.Duration) (code int, out string, err error)
}

// System is the real machine.
type System struct{}

func (System) Has(program string) bool { _, err := exec.LookPath(program); return err == nil }

func (System) Run(ctx context.Context, argv []string, within time.Duration) (int, string, error) {
	ctx, cancel := context.WithTimeout(ctx, within)
	defer cancel()
	var out bytes.Buffer
	cmd := command.Context(ctx, argv[0], argv[1:]...)
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) && ctx.Err() == nil {
		return exit.ExitCode(), out.String(), nil
	}
	return 0, out.String(), err
}

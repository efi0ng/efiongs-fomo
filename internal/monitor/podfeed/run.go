package podfeed

import (
	"context"
	"os/exec"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/command"
)

// RealRun is Run for the real program: input goes on its standard input (a token goes there, never in an argument). A program that ends
// past its time limit is stopped; the failure's text never holds the input.
func RealRun(timeout time.Duration, input, name string, args ...string) (int, string) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := command.Context(ctx, name, args...)
	if input != "" {
		cmd.Stdin = strings.NewReader(input)
	}
	out, err := cmd.Output()
	text := strings.TrimSpace(string(out))
	if err == nil {
		return 0, text
	}
	if ctx.Err() != nil {
		return -1, "no end within " + timeout.String()
	}
	if exit, ok := err.(*exec.ExitError); ok {
		if more := strings.TrimSpace(string(exit.Stderr)); more != "" {
			text = strings.TrimSpace(text + "\n" + more)
		}
		return exit.ExitCode(), text
	}
	return -1, err.Error()
}

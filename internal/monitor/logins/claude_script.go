//go:build !windows

package logins

import (
	"context"
	"io"
	"os"
	"strconv"

	"github.com/efi0ng/efiongs-fomo/command"
)

// runClaude runs `claude setup-token` on a terminal made by script (a Mac has it; the width is set inside it), with no window.
func runClaude(ctx context.Context) ([]byte, error) {
	exe, err := findClaude()
	if err != nil {
		return nil, err
	}
	return runOnTerminal(ctx, exe)
}

// runOnTerminal runs exe setup-token as runClaude says, until it prints a whole token, ends or ctx ends. A pipe that stays open is
// script's input: script ends the program when its input ends. Killing script ends its terminal, and so the program; what is left
// of the output is read for no longer than releaseWait. The stop closes that pipe first: Wait waits for its own copy of the input,
// which a pipe left open holds for ever, and the sign-in would never end (seen on the Mac).
func runOnTerminal(ctx context.Context, exe string) ([]byte, error) {
	input, release := io.Pipe()
	defer release.Close()
	out := newTokenWatch()
	cmd := command.New("script", "-q", "/dev/null", "sh", "-c", "stty cols "+strconv.Itoa(claudeWidth)+`; exec "$0" setup-token`, exe)
	cmd.Env, cmd.Stdin, cmd.Stdout, cmd.Stderr, cmd.WaitDelay = cleanEnv(os.Environ()), input, out, out, releaseWait
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	var err error
	ended := make(chan struct{})
	go func() { err = cmd.Wait(); close(ended) }()
	await(ctx, out, ended, func() { _ = release.Close(); _ = cmd.Process.Kill() })
	return result(ctx, out, err)
}

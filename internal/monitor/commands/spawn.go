package commands

import (
	"os"

	"github.com/efi0ng/efiongs-fomo/command"
)

// Spawn starts program with args apart from this process: in dir, no input, its output appended to the log. It leads a session or a
// console of its own and shows no window (detach), so it carries on if the window closes. env is its environment, which the hidden
// wrapper hands on to the command it runs; nil is this process's own.
func Spawn(program string, args []string, dir, log string, env []string) error {
	out, err := os.OpenFile(log, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer out.Close()
	cmd := command.New(program, args...)
	cmd.Dir, cmd.Stdout, cmd.Stderr, cmd.Env = dir, out, out, env
	detach(cmd, false)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }() // reaps it if it ends while the window is open; the window closing does not end it
	return nil
}

// Start starts program apart from this process, with no input and no output, and returns its pid: for a program that shows its own window.
// It also leaves the job object of the command that runs it (a button's command ends with its tree), so a window started by an update
// outlives the update; where the job does not allow that, it starts in the job as any other.
func Start(program string, args ...string) (int, error) {
	cmd := command.New(program, args...)
	detach(cmd, true)
	if err := cmd.Start(); err != nil {
		cmd = command.New(program, args...)
		detach(cmd, false)
		if err := cmd.Start(); err != nil {
			return 0, err
		}
	}
	pid := cmd.Process.Pid
	go func() { _ = cmd.Wait() }()
	return pid, nil
}

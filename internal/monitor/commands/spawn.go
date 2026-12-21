package commands

import (
	"os"
	"os/exec"
)

// Spawn starts program with args apart from this process: in dir, no input, its output appended to the log. It leads a session or a
// console of its own and shows no window (detach), so it carries on if the window closes.
func Spawn(program string, args []string, dir, log string) error {
	out, err := os.OpenFile(log, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer out.Close()
	cmd := exec.Command(program, args...)
	cmd.Dir, cmd.Stdout, cmd.Stderr = dir, out, out
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }() // reaps it if it ends while the window is open; the window closing does not end it
	return nil
}

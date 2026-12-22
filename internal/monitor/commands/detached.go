package commands

import (
	"fmt"
	"io"
	"os"
	"time"

	"github.com/efi0ng/efiongs-fomo/command"
	"github.com/efi0ng/efiongs-fomo/internal/jobs"
)

// The wrapper's exit codes besides the command's own.
const (
	exitEnded    = 1 // the command could not start, was stopped, or outlived its limit and was ended
	exitNotEnded = 3 // the command outlived its limit and could not be ended
)

// killWait is the longest the process's own end is waited for after it was killed: neither the kill nor the wait may hold this up.
const killWait = 15 * time.Second

// Detached is the hidden wrapper of one button's command: it runs the command with the log as its output, writes its own process id before
// and the exit code after (that is how the window knows whether it still runs and how it ended), and past Timeout ends the command and
// everything it started (exit 1; 3 when that could not be done, said in the log).
type Detached struct {
	Out     io.Writer // the log
	Timeout time.Duration
	Command []string
	Stop    <-chan os.Signal // a signal to the wrapper ends the command and what it started: how Stop while it starts ends a Start
	Wait    time.Duration    // killWait unless a test sets it
}

// Run runs the command and returns the exit code it wrote.
func (d Detached) Run() int {
	fmt.Fprintf(d.Out, "# pid %d\n", os.Getpid())
	code := d.run()
	fmt.Fprintf(d.Out, "# exit %d\n", code)
	return code
}

func (d Detached) run() int {
	cmd := command.New(d.Command[0], d.Command[1:]...)
	cmd.Stdout, cmd.Stderr = d.Out, d.Out
	tree, err := jobs.StartHidden(cmd)
	if err != nil {
		fmt.Fprintf(d.Out, "Could not start %s: %v\n", d.Command[0], err)
		return exitEnded
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	timer := time.NewTimer(d.Timeout)
	defer timer.Stop()
	select {
	case <-done:
		return cmd.ProcessState.ExitCode()
	case <-timer.C:
		return d.end(tree, done, fmt.Sprintf("Ended after %g seconds: %s took too long.", d.Timeout.Seconds(), d.Command[0]),
			fmt.Sprintf("%s took longer than %g seconds and could not be ended.", d.Command[0], d.Timeout.Seconds()))
	case <-d.Stop:
		return d.end(tree, done, "Stopped: "+d.Command[0]+" and what it started were ended.", d.Command[0]+" could not be ended.")
	}
}

// end kills the tree and says how it went; the command's own end is waited for only so long.
func (d Detached) end(tree jobs.Started, done <-chan error, ended, notEnded string) int {
	_ = tree.Kill()
	wait := d.Wait
	if wait == 0 {
		wait = killWait
	}
	select {
	case <-done:
		fmt.Fprintln(d.Out, ended)
		return exitEnded
	case <-time.After(wait):
		fmt.Fprintln(d.Out, notEnded)
		return exitNotEnded
	}
}

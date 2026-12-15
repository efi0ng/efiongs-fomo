// plan makes a plan's worktree and is git's credential helper for the worktree's pushes. The project's facts are the
// [plan] table of its factory.toml.
//
//	plan new <plan> [--settings-from CHECKOUT]
//	plan submit <plan> [--target BRANCH] [--review-file FILE] [--draft] [--settings-from CHECKOUT]
//	plan credential [--settings-from CHECKOUT] [--repo OWNER/NAME] [get|store|erase]
package main

import (
	"fmt"
	"io"
	"os"
)

const usage = `usage: plan new <plan> [--settings-from CHECKOUT]
       plan submit <plan> [--target BRANCH] [--review-file FILE] [--draft] [--settings-from CHECKOUT]
       plan credential [--settings-from CHECKOUT] [--repo OWNER/NAME] [get|store|erase]`

// Exit statuses: 0 done, 1 refused or failed, 2 a wrong command line; a submit adds 3 (only the PR description's edit
// failed) and passes on the exit code of the project's command that failed.
const (
	exitDone   = 0
	exitFailed = 1
	exitUsage  = 2
)

func main() {
	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, "plan:", err)
		os.Exit(exitFailed)
	}
	home, _ := os.UserHomeDir()
	os.Exit(run(os.Args[1:], env{cwd: cwd, home: home, environ: os.Environ(), stdin: os.Stdin, stdout: os.Stdout, stderr: os.Stderr}))
}

// env is what the tool reads from the machine, so a test can give its own.
type env struct {
	cwd, home string
	environ   []string
	stdin     io.Reader
	stdout    io.Writer
	stderr    io.Writer
}

// run dispatches on the subcommand.
func run(args []string, e env) int {
	if len(args) == 0 {
		fmt.Fprintln(e.stderr, usage)
		return exitUsage
	}
	switch args[0] {
	case "new":
		return runNew(args[1:], e)
	case "credential":
		return runCredential(args[1:], e)
	case "submit":
		return runSubmit(args[1:], e)
	}
	fmt.Fprintln(e.stderr, usage)
	return exitUsage
}

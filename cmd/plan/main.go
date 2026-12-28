// plan makes a plan's worktree and is git's credential helper for the worktree's pushes. The project's facts are the
// [plan] table of its factory.toml.
//
//	plan new <plan> [--settings-from CHECKOUT]
//	plan submit <plan> [--target BRANCH] [--review-file FILE] [--draft] [--settings-from CHECKOUT]
//	plan credential [--settings-from CHECKOUT] [--repo OWNER/NAME] [get|store|erase]
//	plan runs [--branch BRANCH | --commit COMMIT] [--repo OWNER/NAME] [--lines N] [--settings-from CHECKOUT]
package main

import (
	"fmt"
	"io"
	"os"
	"runtime/debug"
)

const usage = `usage: plan new <plan> [--settings-from CHECKOUT]
       plan --version
       plan submit <plan> [--target BRANCH] [--review-file FILE] [--draft] [--settings-from CHECKOUT]
       plan credential [--settings-from CHECKOUT] [--repo OWNER/NAME] [get|store|erase]
       plan runs [--branch BRANCH | --commit COMMIT] [--repo OWNER/NAME] [--lines N] [--settings-from CHECKOUT]`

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
	case "--version":
		fmt.Fprintln(e.stdout, versionLine())
		return exitDone
	case "new":
		return runNew(args[1:], e)
	case "credential":
		return runCredential(args[1:], e)
	case "runs":
		return runRuns(args[1:], e)
	case "submit":
		return runSubmit(args[1:], e)
	}
	fmt.Fprintln(e.stderr, usage)
	return exitUsage
}

// suiteVersion is the suite this binary was built from: the module version the release build records.
func suiteVersion(info *debug.BuildInfo, ok bool) string {
	if !ok || info.Main.Version == "" {
		return "(devel)"
	}
	return info.Main.Version
}

// versionLine ends with the suite this binary was built from, as every tool's does (the release job checks it).
func versionLine() string {
	info, ok := debug.ReadBuildInfo()
	return fmt.Sprintf("plan v%s (efiongs-fomo %s)", Version, suiteVersion(info, ok))
}

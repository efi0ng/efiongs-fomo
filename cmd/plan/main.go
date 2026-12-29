// plan makes a plan's worktree, is git's credential helper for the worktree's pushes and runs a program as the
// identity's GitHub App. The project's facts are the [plan] table of its factory.toml.
//
//	plan new <plan> [--settings-from CHECKOUT]
//	plan submit <plan> [--target BRANCH] [--review-file FILE] [--draft] [--settings-from CHECKOUT]
//	plan credential [--settings-from CHECKOUT] [--repo OWNER/NAME] [get|store|erase]
//	plan runs [--branch BRANCH | --commit COMMIT] [--repo OWNER/NAME] [--lines N] [--settings-from CHECKOUT]
//	plan as-app --repo OWNER/NAME [--allow NAME=LEVEL]... [--settings-from CHECKOUT] -- PROGRAM ARGS
package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"runtime/debug"

	"github.com/efi0ng/efiongs-fomo/internal/startproc"
)

const usage = `usage: plan new <plan> [--settings-from CHECKOUT]
       plan --version
       plan submit <plan> [--target BRANCH] [--review-file FILE] [--draft] [--settings-from CHECKOUT]
       plan credential [--settings-from CHECKOUT] [--repo OWNER/NAME] [get|store|erase]
       plan runs [--branch BRANCH | --commit COMMIT] [--repo OWNER/NAME] [--lines N] [--settings-from CHECKOUT]
       plan as-app --repo OWNER/NAME [--allow NAME=LEVEL]... [--settings-from CHECKOUT] -- PROGRAM ARGS`

// fullUsage is the tool's own usage and as-app's: the other commands' wrong command lines keep the list alone.
const fullUsage = usage + `

as-app runs PROGRAM as the identity's GitHub App, with a token for that repository in GH_TOKEN and GITHUB_TOKEN and
the repository in GH_REPO, with gh's host github.com. A git push inside it keeps git's own sign-in.`

// Exit statuses: 0 done, 1 refused or failed, 2 a wrong command line; a submit adds 3 (only the PR description's edit
// failed) and passes on the exit code of the project's command that failed; as-app gives the
// exit code of the program it ran.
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
	os.Exit(run(os.Args[1:], env{cwd: cwd, home: home, environ: os.Environ(), stdin: os.Stdin, stdout: os.Stdout, stderr: os.Stderr,
		goos: runtime.GOOS, lookPath: exec.LookPath, start: startproc.Start}))
}

// env is what the tool reads from the machine, so a test can give its own.
type env struct {
	cwd, home string
	environ   []string
	stdin     io.Reader
	stdout    io.Writer
	stderr    io.Writer

	// What as-app alone reads: the system whose environment names it matches, how it finds and starts the program and
	// GitHub's address ("" is GitHub).
	goos     string
	lookPath func(name string) (string, error)
	start    func(program string, args, environ []string) (code int, err error)
	api      string
}

// run dispatches on the subcommand.
func run(args []string, e env) int {
	if len(args) == 0 {
		fmt.Fprintln(e.stderr, fullUsage)
		return exitUsage
	}
	switch args[0] {
	case "as-app":
		return runAsApp(args[1:], e)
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
	fmt.Fprintln(e.stderr, fullUsage)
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

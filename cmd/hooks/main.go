// hooks places the Factory's git hooks in a clone and runs them: the Factory's own part of each git event, then the
// steps the project's factory.toml names. See internal/githooks.
//
//	hooks on [DIR]
//	hooks run <event> [git's arguments...]
//	hooks --version
package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"runtime/debug"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/githooks"
	"github.com/efi0ng/efiongs-fomo/internal/launcher"
)

const usage = "usage: hooks on [DIR] | hooks run <event> [git's arguments...] | hooks --version"

// Exit statuses: 0 done, 1 `run` refuses the commit or the push, 2 `on` refuses or a wrong command line.
const (
	exitDone    = 0
	exitRefused = 2
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, githooks.Machine{
		In: os.Stdin, Out: os.Stderr, Releases: launcher.Default(), Getenv: os.Getenv,
		Home: os.UserHomeDir, GOOS: runtime.GOOS, GOARCH: runtime.GOARCH, LookPath: exec.LookPath,
	}))
}

func versionLine() string {
	info, ok := debug.ReadBuildInfo()
	suite := "(devel)"
	if ok && info.Main.Version != "" {
		suite = info.Main.Version
	}
	return fmt.Sprintf("hooks v%s (efiongs-fomo %s)", Version, suite)
}

func run(args []string, out io.Writer, m githooks.Machine) int {
	switch {
	case len(args) == 1 && args[0] == "--version":
		fmt.Fprintln(out, versionLine())
		return exitDone
	case len(args) >= 1 && len(args) <= 2 && args[0] == "on":
		dir := "."
		if len(args) == 2 {
			dir = args[1]
		}
		if err := githooks.On(dir, out); err != nil {
			for _, line := range strings.Split(strings.TrimRight(err.Error(), "\n"), "\n") {
				fmt.Fprintf(m.Out, "hooks: %s\n", line)
			}
			return exitRefused
		}
		return exitDone
	case len(args) >= 2 && args[0] == "run" && githooks.IsEvent(args[1]):
		return githooks.Run(args[1], args[2:], ".", m)
	}
	fmt.Fprintln(m.Out, usage)
	return exitRefused
}

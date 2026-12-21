// Command monitor is the Factory's Monitor: one program for every product line, set up from one settings file on the computer. This
// release has the settings and `check`; the window comes in later releases.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"runtime/debug"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/check"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/settings"
)

const (
	exitMistake = 1
	exitUsage   = 2
)

const help = `usage: monitor check [--settings FILE]
       monitor --version
       monitor --help

check   prints each project in the settings file and what the Monitor would read for it, names every mistake and writes
        nothing. A secret's value is never printed.
--settings FILE   the settings file; default is monitor/monitor.toml in efiongs-fomo's folder of the user's settings folder.

exit: 0 no mistake; 1 a mistake (named on stderr); 2 a wrong command line.
`

// suiteVersion is the efiongs-fomo version in build info: the release tag in a released or `go install`
// binary, "(devel)" under `go run`, a pseudo-version for `go build` in a checkout, and "(devel)" when there is none.
func suiteVersion(info *debug.BuildInfo, ok bool) string {
	if !ok || info.Main.Version == "" {
		return "(devel)"
	}
	return info.Main.Version
}

func versionLine() string {
	info, ok := debug.ReadBuildInfo()
	return fmt.Sprintf("monitor v%s (efiongs-fomo %s)", Version, suiteVersion(info, ok))
}

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, settings.HostEnv())) }

func run(args []string, out, errs io.Writer, env settings.Env) int {
	if len(args) == 1 {
		switch args[0] {
		case "--version":
			fmt.Fprintln(out, versionLine())
			return 0
		case "--help", "-h", "help":
			fmt.Fprint(out, help)
			return 0
		}
	}
	if len(args) == 0 || args[0] != "check" {
		fmt.Fprint(errs, help)
		return exitUsage
	}
	flags := flag.NewFlagSet("monitor check", flag.ContinueOnError)
	flags.SetOutput(errs)
	file := flags.String("settings", "", "the settings file")
	if err := flags.Parse(args[1:]); err != nil || flags.NArg() > 0 {
		return exitUsage
	}
	path := *file
	if path == "" {
		var err error
		if path, err = settings.DefaultPath(); err != nil {
			fmt.Fprintln(errs, "monitor:", err)
			return exitUsage
		}
	}
	if check.Run(out, errs, path, env) > 0 {
		return exitMistake
	}
	return 0
}

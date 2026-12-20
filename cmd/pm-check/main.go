// Command pm-check is the PM's check: one read-only reading of what the PM watches.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime/debug"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/pmcheck"
)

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
	return fmt.Sprintf("pm-check v%s (efiongs-fomo %s)", Version, suiteVersion(info, ok))
}

const (
	exitUsage = 2
	help      = `usage: pm-check
       pm-check --version
       pm-check --help

Reads what the PM watches and prints the lines the PM acts on: its Herdr sessions, the Needs you list, the dev pods,
each default branch, the open pull requests and the Linear lists. A part that cannot be read says FAILED and why.
It takes no other options: the settings file is ~/.config/efiongs-fomo/pm/pm.toml.

exit: 0 the check ran, failed parts included (look for FAILED); 2 a wrong command line or an unusable settings file.
`
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	var deps pmcheck.Deps
	if len(os.Args) == 1 { // --help and --version need no home folder
		home, err := os.UserHomeDir()
		if err != nil {
			fmt.Fprintln(os.Stderr, "pm-check: no home folder:", err)
			os.Exit(exitUsage)
		}
		deps = pmcheck.Deps{Run: pmcheck.ExecRunner{}, Env: os.Environ(), Home: home, Now: time.Now}
	}
	os.Exit(run(ctx, os.Args[1:], os.Stdout, os.Stderr, deps))
}

func run(ctx context.Context, args []string, out, errs io.Writer, deps pmcheck.Deps) int {
	if len(args) == 1 {
		switch args[0] {
		case "--version":
			fmt.Fprintln(out, versionLine())
			return 0
		case "-h", "--help":
			fmt.Fprint(out, help)
			return 0
		}
	}
	if len(args) > 0 {
		fmt.Fprintf(errs, "pm-check: unexpected arguments %q\nusage: pm-check [--help | --version]\n", args)
		return exitUsage
	}
	text, err := pmcheck.Check(ctx, deps)
	if err != nil {
		fmt.Fprintf(errs, "pm-check: %v\n", err)
		return exitUsage
	}
	fmt.Fprint(out, text)
	return 0
}

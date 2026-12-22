// Command quality computes the quality figures of a project's landings from the project's settings: the [quality] table of
// its factory.toml.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/linear"
	"github.com/efi0ng/efiongs-fomo/internal/quality"
)

const exitUsage = 2

const description = "Quality figures of a project's landings, from the [quality] table of its factory.toml."

// suiteVersion is the efiongs-fomo version in build info: the release tag in a released or `go install` binary,
// "(devel)" under `go run`, a pseudo-version for `go build` in a checkout, and "(devel)" when there is none.
func suiteVersion(info *debug.BuildInfo, ok bool) string {
	if !ok || info.Main.Version == "" {
		return "(devel)"
	}
	return info.Main.Version
}

func versionLine() string {
	info, ok := debug.ReadBuildInfo()
	return fmt.Sprintf("quality v%s (efiongs-fomo %s)", Version, suiteVersion(info, ok))
}

func usage(w io.Writer) {
	fmt.Fprintf(w, "usage: quality COMMAND [options]\n       quality --version\n\n%s\n\noptions:\n  --version  print the version\n\ncommands:\n", description)
	fmt.Fprintf(w, "  %-10s%s\n", "landing", "one landing's figures and, for a red run, its cause, as JSON")
	fmt.Fprintf(w, "  %-10s%s\n", "report", "the quality report: text tables, JSON or one HTML page")
	fmt.Fprintf(w, "  %-10s%s\n", "times", "the time gate's report for one timing log (report only)")
	fmt.Fprintf(w, "  %-10s%s\n", "slow", "the slow tests, from the landing runs' timing logs")
	fmt.Fprintf(w, "  %-10s%s\n", "new-tests", "the timing records of the new tests, judged against their caps")
	fmt.Fprintf(w, "  %-10s%s\n", "rerun-ids", "the failed tests a project may rerun after its suite")
	fmt.Fprintf(w, "  %-10s%s\n", "lists", "check the known-flaky list, budgets file and approved-slow list")
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, out, errs io.Writer) int {
	return runEnv(args, out, errs, os.Environ())
}

// runEnv is run with the environment the Linear login is found in.
func runEnv(args []string, out, errs io.Writer, environ []string) int {
	if len(args) > 0 && strings.HasPrefix(args[0], "-") {
		switch args[0] {
		case "--version":
			fmt.Fprintln(out, versionLine())
			return 0
		case "-h", "--help":
			usage(out)
			return 0
		}
		fmt.Fprintf(errs, "quality: unknown option %s\n", args[0])
		usage(errs)
		return exitUsage
	}
	if len(args) == 0 {
		fmt.Fprintln(errs, "quality: a command is needed")
		usage(errs)
		return exitUsage
	}
	switch args[0] {
	case "landing":
		return landing(args[1:], out, errs)
	case "report":
		return report(args[1:], out, errs, environ)
	case "times":
		return times(args[1:], out, errs)
	case "slow":
		return slow(args[1:], out, errs)
	case "new-tests":
		return newTests(args[1:], out, errs)
	case "rerun-ids":
		return rerunIDs(args[1:], out, errs)
	case "lists":
		return lists(args[1:], out, errs)
	}
	fmt.Fprintf(errs, "quality: unknown command %q (run quality --help)\n", args[0])
	return exitUsage
}

// landing prints one landing's figures. It exits 0 whatever it could not find (a figure it lacks is null); only a wrong
// command line or a settings file it cannot use is refused, with exit 2.
func landing(args []string, out, errs io.Writer) int {
	fs := flag.NewFlagSet("landing", flag.ContinueOnError)
	fs.SetOutput(io.Discard) // a wrong option is reported once, below
	fs.Usage = func() {}
	var a quality.LandingArgs
	var config string
	fs.StringVar(&a.Root, "root", "", "the clone to read (required)")
	fs.StringVar(&a.Base, "base", "", "the commit the branch left (required; empty: no branch figures)")
	fs.StringVar(&a.Head, "head", "", "the branch's last commit (required; empty: no branch figures)")
	fs.StringVar(&config, "config", "", "the settings file (default: factory.toml in --root)")
	fs.StringVar(&a.ResultFile, "result", "", "the pod's result.json")
	fs.StringVar(&a.Outcome, "outcome", "", "the run's outcome, in place of the result's")
	fs.StringVar(&a.LogFile, "log", "", "the pod's timing log")
	fs.StringVar(&a.OutFile, "out", "", "the suite's output (the static checks' for a static_red run)")
	fs.StringVar(&a.RunID, "run-id", "", "the run's id (default: the result's)")
	fs.StringVar(&a.FlakyRef, "flaky-ref", "", "the commit whose known-flaky list counts (default: --head)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprintf(out, "usage: quality landing --root DIR --base REF --head REF [options]\n\n")
			fs.SetOutput(out)
			fs.PrintDefaults()
			return 0
		}
		fmt.Fprintf(errs, "quality landing: %v\n", err)
		return exitUsage
	}
	given := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { given[f.Name] = true })
	for _, name := range []string{"root", "base", "head"} {
		if !given[name] {
			fmt.Fprintf(errs, "quality landing: --%s is required\n", name)
			return exitUsage
		}
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(errs, "quality landing: unexpected argument %q\n", fs.Arg(0))
		return exitUsage
	}
	settings, err := quality.Load(a.Root, config)
	if err != nil {
		fmt.Fprintf(errs, "quality landing: %v\n", err)
		return exitUsage
	}
	fmt.Fprintln(out, linear.Encode(settings.Landing(a)))
	return 0
}

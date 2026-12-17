package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/linear"
	"github.com/efi0ng/efiongs-fomo/internal/quality"
)

// report prints the quality report: five measures of a project's landings. It reads a local copy of the run records and
// never syncs it, reads Linear and never writes it. A usage error or settings it cannot use exit 2, a read that fails 1.
func report(args []string, out, errs io.Writer, environ []string) int {
	fs := flag.NewFlagSet("report", flag.ContinueOnError)
	fs.SetOutput(io.Discard) // a wrong option is reported once, below
	fs.Usage = func() {}
	var until, htmlFile, root, ciLogs, target, scope, config string
	var asJSON bool
	fs.StringVar(&until, "until", "", "leave out runs and landings after this day (YYYY-MM-DD)")
	fs.BoolVar(&asJSON, "json", false, "print the figures as JSON")
	fs.StringVar(&htmlFile, "html", "", "write the report as one self-contained HTML page to `FILE` (overwritten) instead of printing it")
	fs.StringVar(&root, "root", "", "the repository to read (default: the git top level of the current directory)")
	fs.StringVar(&ciLogs, "ci-logs", "", "the local copy of ci-logs holding the landing runs (required; never synced here)")
	fs.StringVar(&target, "target", "", "the branch the plans land on (default: origin/<[plan] base> of the settings file)")
	fs.StringVar(&scope, "scope", "full", "the landing scope whose pod times are compared")
	fs.StringVar(&config, "config", "", "the settings file (default: factory.toml in --root)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprintf(out, "usage: quality report --ci-logs FOLDER [options]\n\n")
			fs.SetOutput(out)
			fs.PrintDefaults()
			return 0
		}
		fmt.Fprintf(errs, "quality report: %v\n", err)
		return exitUsage
	}
	given := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { given[f.Name] = true })
	switch {
	case fs.NArg() > 0:
		fmt.Fprintf(errs, "quality report: unexpected argument %q\n", fs.Arg(0))
		return exitUsage
	case ciLogs == "":
		fmt.Fprintln(errs, "quality report: --ci-logs is required")
		return exitUsage
	case asJSON && given["html"]:
		fmt.Fprintln(errs, "quality report: --html cannot be used with --json")
		return exitUsage
	case given["html"] && htmlFile == "":
		fmt.Fprintln(errs, "quality report: --html needs a file")
		return exitUsage
	}
	if until != "" {
		day, err := time.Parse(time.DateOnly, until)
		if err != nil {
			fmt.Fprintf(errs, "quality report: --until %q is not a date (YYYY-MM-DD)\n", until)
			return exitUsage
		}
		until = day.Format(time.DateOnly)
	}
	if root == "" {
		top, err := gitTop()
		if err != nil {
			fmt.Fprintf(errs, "quality report: %v\n", err)
			return exitUsage
		}
		root = top
	}
	settings, err := quality.Load(root, config)
	if err != nil {
		fmt.Fprintf(errs, "quality report: %v\n", err)
		return exitUsage
	}
	if target == "" {
		if settings.PlanBase == "" {
			fmt.Fprintln(errs, "quality report: --target is required: the settings file has no [plan] base to default it from")
			return exitUsage
		}
		target = "origin/" + settings.PlanBase
	}
	today := time.Now().Format(time.DateOnly)
	home, _ := os.UserHomeDir()
	r, err := settings.Collect(quality.Options{Root: root, Target: target, CILogs: ciLogs, Until: until, Scope: scope,
		Today: firstOf(until, today), Env: linear.NewEnv(environ, home, root)})
	if err != nil {
		fmt.Fprintf(errs, "quality report: %v\n", err)
		return 1
	}
	switch {
	case htmlFile != "":
		if err := os.WriteFile(htmlFile, []byte(r.Page(today)), 0o644); err != nil {
			fmt.Fprintf(errs, "quality report: cannot write %s: %v\n", htmlFile, err)
			return 1
		}
		abs, err := filepath.Abs(htmlFile)
		if err != nil {
			abs = htmlFile
		}
		fmt.Fprintf(out, "Wrote %s\n", abs)
	case asJSON:
		fmt.Fprintln(out, linear.Encode(r.JSON()))
	default:
		fmt.Fprintln(out, r.Text())
	}
	return 0
}

func firstOf(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// gitTop is the top level of the git repository the current directory is in.
func gitTop() (string, error) {
	wd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	top, ok := quality.Git(wd, "rev-parse", "--show-toplevel")
	if !ok || strings.TrimSpace(top) == "" {
		return "", errors.New("the current directory is not in a git repository; give --root")
	}
	return strings.TrimSpace(top), nil
}

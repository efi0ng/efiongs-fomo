package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/interrupt"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/queue"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule/check"
)

// scheduledCheck is `landing scheduled-check NAME --dir D [--release R]`: the job of a project's own check. The command
// is the one the installed release's factory.toml lists under that name ([[daemon.check]]), never one from the command
// line; the answer is D/NAME/job.json. Exit 0 once the answer is written (a failed check is an answer), 2 for a wrong
// command line or a name the release does not list, 1 when the answer could not be written.
func scheduledCheck(args []string, errs io.Writer, run landing.Runner, now func() time.Time) int {
	f := flag.NewFlagSet("landing scheduled-check", flag.ContinueOnError)
	f.SetOutput(errs)
	dir := f.String("dir", "", "the job's folder: the check's answer is DIR/NAME/job.json (needed)")
	release := f.String("release", ".", "the installed release, whose factory.toml lists the check")
	// the name comes first, as in the job's command: flags may follow it
	var name string
	if len(args) > 0 && len(args[0]) > 0 && args[0][0] != '-' {
		name, args = args[0], args[1:]
	}
	if err := f.Parse(args); err != nil {
		return landing.ExitUsage
	}
	if name == "" || f.NArg() > 0 || *dir == "" {
		fmt.Fprintln(errs, "landing scheduled-check: give the check's name and --dir")
		return landing.ExitUsage
	}
	root, err := filepath.Abs(*release)
	if err != nil {
		fmt.Fprintf(errs, "landing scheduled-check: %v\n", err)
		return landing.ExitUsage
	}
	facts, err := queue.LoadDaemon(root)
	if err != nil {
		fmt.Fprintf(errs, "landing scheduled-check: %v\n", err)
		return landing.ExitUsage
	}
	for _, c := range facts.Check {
		if c.Name != name {
			continue
		}
		ctx, stop := interrupt.Context()
		defer stop()
		if err := check.Do(ctx, run, c, root, *dir, os.Environ(), now); err != nil {
			fmt.Fprintf(errs, "landing scheduled-check: the answer could not be written: %v\n", err)
			return 1
		}
		return 0
	}
	fmt.Fprintf(errs, "landing scheduled-check: %s lists no [[daemon.check]] named %q\n", filepath.Join(root, "factory.toml"), name)
	return landing.ExitUsage
}

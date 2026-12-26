package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/interrupt"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/boxjob"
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
	boxJobs := f.String("box-jobs", "", "on a product box: the job service's file")
	target := f.String("target", "", "on a product box: the branch whose tip the product's clone is brought to")
	// the name comes first, as in the job's command: flags may follow it
	var name string
	if len(args) > 0 && len(args[0]) > 0 && args[0][0] != '-' {
		name, args = args[0], args[1:]
	}
	if err := f.Parse(args); err != nil {
		return landing.ExitUsage
	}
	if name == "" || f.NArg() > 0 || *dir == "" || (*boxJobs == "") != (*target == "") {
		fmt.Fprintln(errs, "landing scheduled-check: give the check's name and --dir (on a product box, --box-jobs and --target too)")
		return landing.ExitUsage
	}
	root, err := filepath.Abs(*release)
	if err != nil {
		fmt.Fprintf(errs, "landing scheduled-check: %v\n", err)
		return landing.ExitUsage
	}
	ctx, stop := interrupt.Context()
	defer stop()
	environ := os.Environ()
	if *boxJobs != "" { // a product box: the product's clone at the target's tip, and no login for its command
		o := options{boxJobs: *boxJobs, target: *target, release: root}
		box, err := openProductBox(o)
		if err != nil {
			fmt.Fprintf(errs, "landing scheduled-check: %v\n", err)
			return landing.ExitUsage
		}
		leave, err := box.enter(ctx, o, "")
		defer leave()
		if err != nil {
			fmt.Fprintf(errs, "landing scheduled-check: %v\n", err)
			if errors.Is(err, landing.ErrCloneBusy) {
				return boxjob.ExitWait
			}
			return 1
		}
		environ = box.environ(environ, o)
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
		if err := check.Do(ctx, run, c, root, *dir, environ, now); err != nil {
			fmt.Fprintf(errs, "landing scheduled-check: the answer could not be written: %v\n", err)
			return 1
		}
		return 0
	}
	fmt.Fprintf(errs, "landing scheduled-check: %s lists no [[daemon.check]] named %q\n", filepath.Join(root, "factory.toml"), name)
	return landing.ExitUsage
}

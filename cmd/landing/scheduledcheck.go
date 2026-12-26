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

// boxCheckFolder holds the answers of a product box's checks, below --dir: each in a folder of the check's name.
const boxCheckFolder = "scheduled-checks"

// scheduledCheck is `landing scheduled-check NAME --dir D [--release R]`: the job of a project's own check. The command
// is the one the installed release's factory.toml lists under that name ([[daemon.check]]), never one from the command
// line; the answer is D/NAME/job.json. Exit 0 once the answer is written (a failed check is an answer), 2 for a wrong
// command line or a name the release does not list, 1 when the answer could not be written. On a product box the central
// daemon's request travels as --request-NAME=VALUE arguments, the answer is D/scheduled-checks/NAME/job.json and goes to
// the log store too, and the job ends with 40 when it runs nothing (boxscheduled.go).
func scheduledCheck(args []string, errs io.Writer, run landing.Runner, now func() time.Time) int {
	f := flag.NewFlagSet("landing scheduled-check", flag.ContinueOnError)
	f.SetOutput(errs)
	dir := f.String("dir", "", "the job's folder: the check's answer is DIR/NAME/job.json (needed)")
	release := f.String("release", ".", "the installed release, whose factory.toml lists the check")
	var o options
	var secrets stringList
	f.StringVar(&o.boxJobs, "box-jobs", "", "on a product box: the job service's file")
	f.StringVar(&o.target, "target", "", "on a product box: the branch whose tip the product's clone is brought to")
	f.StringVar(&o.factory, "factory", "", "on a product box: the folder holding the box's Factory release")
	f.StringVar(&o.cistore, "cistore", "", "on a product box: the log store's program")
	f.StringVar(&o.cistoreConfig, "cistore-config", "", "on a product box: the log store's settings file")
	f.Var(&secrets, "cistore-secrets", "on a product box: a file of the log store's secrets (repeat)")
	// the name comes first, as in the job's command: flags may follow it
	var name string
	if len(args) > 0 && len(args[0]) > 0 && args[0][0] != '-' {
		name, args = args[0], args[1:]
	}
	args, asked := splitRequest(args)
	if err := f.Parse(args); err != nil {
		return landing.ExitUsage
	}
	onBox := o.boxJobs != ""
	if name == "" || f.NArg() > 0 || *dir == "" || onBox != (o.target != "") || onBox != (o.factory != "") || onBox != (len(asked) > 0) {
		fmt.Fprintln(errs, "landing scheduled-check: give the check's name and --dir (on a product box, --box-jobs, --target, --factory and the request too)")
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
	var box *productBox
	var line boxLine
	if onBox { // the product's clone at the target's tip, and no login for its command
		o.release, o.dir, o.secrets = root, *dir, secrets
		if box, err = openProductBox(o); err != nil {
			fmt.Fprintf(errs, "landing scheduled-check: %v\n", err)
			return landing.ExitUsage
		}
		var code int
		var goOn bool
		line, code, goOn = scheduledLine(box, "scheduled-check", asked, func(said string) { fmt.Fprintln(errs, said) }, errs)
		if !goOn {
			return code
		}
		leave, err := box.enter(ctx, o, "")
		defer leave()
		if errors.Is(err, landing.ErrCloneBusy) {
			return line.wait(boxjob.CloneBusy, err.Error())
		}
		if err != nil {
			fmt.Fprintf(errs, "landing scheduled-check: %v\n", err)
			return 1
		}
		environ = box.environ(environ, o)
	}
	answers := *dir
	if box != nil { // --dir is the box's home: a check's folder is cleared, so a product's name must reach none of the Factory's
		answers = filepath.Join(*dir, boxCheckFolder)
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
		if err := check.Do(ctx, run, c, root, answers, environ, now); err != nil {
			fmt.Fprintf(errs, "landing scheduled-check: the answer could not be written: %v\n", err)
			return 1
		}
		if box != nil {
			box.answered(ctx, o, line, filepath.Join(answers, c.Name, check.AnswerName))
		}
		return 0
	}
	fmt.Fprintf(errs, "landing scheduled-check: %s lists no [[daemon.check]] named %q\n", filepath.Join(root, "factory.toml"), name)
	return landing.ExitUsage
}

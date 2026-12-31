// landing tests a pull request before it merges, or the whole suite of a branch, on a pod it leases, and reports what
// happened. Every fact about the project comes from the [landing] table of the factory.toml of the installed release (the
// current folder, or --release); nothing a pull request changes can alter a setting, the spend ceiling or the author.
//
// `test`, `suite` and `scheduled-check` are jobs of a product box, which holds the product's clone; the central daemon
// starts them with the request as arguments, and they answer as internal/landing/boxjob says. `test` is one pull
// request's, `suite` the scheduled whole-suite run of the target, `scheduled-check NAME` a project's own scheduled check:
// the command its [[daemon.check]] lists under NAME. `pod` is the command the lease runs on the pod it holds; nobody types
// it. `watch` is the pull request watch: one line about the test result of the head, exit 0 landed, 1 closed or not landed,
// 2 still waiting, 3 stopped (its own codes: see landing watch --help).
//
// The last line of the output of test and suite is `result: ` and the result as JSON; the same document is kept in
// ci-logs (jobs/<run id>.json, or scheduled/<run id>/job.json for a whole suite). Exit status: 0 a counted green, or a
// suite that ended; 1 stopped before or instead of a test, or a result that does not count; 2 wrong command line;
// 10 the suite failed; 11 the timing gate failed; 12 the target kept moving; 13 the static checks failed; 14 a git step
// on the pod failed; 15 the branch does not merge into the target; 16 the branch moved after the pinned head; 20 the pod
// could not be set up.
package main

import (
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/interrupt"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
)

func suiteVersion(info *debug.BuildInfo, ok bool) string {
	if !ok || info.Main.Version == "" {
		return "(devel)"
	}
	return info.Main.Version
}

func versionLine() string {
	info, ok := debug.ReadBuildInfo()
	return fmt.Sprintf("landing v%s (efiongs-fomo %s)", Version, suiteVersion(info, ok))
}

const usage = `usage: landing test --dir DIR --target BRANCH --box-jobs F --factory DIR [options] REQUEST
       landing suite --dir DIR --target BRANCH --box-jobs F --factory DIR [options] REQUEST
       landing scheduled-check NAME --dir DIR --target BRANCH --box-jobs F --factory DIR [--release DIR] [options] REQUEST
       landing pod SPEC.json
       landing watch PR [--timeout MINUTES]
       landing daemon run --file FILE [--interval SECONDS] [--once]
       landing daemon check [--dir DIR]
       landing request-release LINE [--repo DIR]
       landing request-full-run [COMMIT] [--repo DIR]
       landing change-files WORKTREE TARGET PLAN | --check PATH...
       landing --version

test    on a product box: the pull request the request names, pinned to its head and base
suite   on a product box: the whole suite of the head of BRANCH, in a clone of its own; the answer is DIR/full-suite/job.json
scheduled-check  on a product box: a project's own check, the command of its [[daemon.check]] NAME, run in the release;
        the answer is DIR/scheduled-checks/NAME/job.json
pod     the lease's command: it runs the pod's steps and is never typed
request-full-run  asks for a run of the whole suite on a commit of the target (landing request-full-run --help)
watch   the test result of a pull request's head: one line, exit 0 landed, 1 closed or not landed, 2 still waiting, 3 stopped (landing watch --help)
change-files  a submit step: the change files a branch needs and lacks, and their format (landing change-files --help)
daemon  the landing loops of a daemon file (run), or what every daemon file on the host would do (check, writes nothing; landing daemon --help)

test, suite and scheduled-check are started by the product box's job service (the set-up writes the options); REQUEST is
the central daemon's, as --request-NAME=VALUE arguments. Each holds the clone at the target's tip (test: the request's
base), keeps its answer in the job's folder of the log store and tells the central daemon it ended.

options (each also from the environment variable named after it):
  --box-jobs F          the job service's file: the box's name and the login that publishes the stages and the end
  --factory DIR         the folder holding the box's Factory release
  --release DIR         the installed release, whose factory.toml holds [landing] (default: the current folder)
  --pool-config F       the pod pool's file                                  LANDING_POOL_CONFIG
  --credentials F       the broker login (default: the pool file's)          LANDING_CREDENTIALS
  --pod-key F           the private key that reaches a pod                   LANDING_POD_KEY
  --cistore F           the log store's program                              LANDING_CISTORE
  --cistore-config F    its settings file                                    LANDING_CISTORE_CONFIG
  --cistore-secrets F   a file of its secrets (repeat; or a list in the variable) LANDING_CISTORE_SECRETS
  --pod-cistore F       its program as the pod runs it (default: --cistore)  LANDING_POD_CISTORE
  --by WHO              session, daemon or schedule: who asks the pool (default daemon; suite: schedule)

scheduled-check takes --box-jobs, --target, --factory, --release, --cistore, --cistore-config and --cistore-secrets of
these. test reaches the log store with the run's job token.
test, suite and scheduled-check end with 40, having run nothing, when the request is of another release or the product's
clone is busy at another commit, or held alone by a full run.
exit status: 0 counted, 1 stopped or not counted, 2 usage, 10-16 and 20 the pod's outcomes (landing --help)`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, os.Getenv))
}

func run(args []string, out, errs io.Writer, getenv func(string) string) int {
	if len(args) == 0 {
		fmt.Fprintln(errs, usage)
		return landing.ExitUsage
	}
	switch args[0] {
	case "--version":
		fmt.Fprintln(out, versionLine())
		return 0
	case "--help", "-h", "help":
		fmt.Fprintln(out, usage)
		return 0
	case "pod":
		ctx, stop := interrupt.Context()
		defer stop()
		return landing.PodMain(ctx, args[1:], getenv, out, errs)
	case "test", "suite":
		return job(args[0], args[1:], out, errs, getenv)
	case "scheduled-check":
		return scheduledCheck(args[1:], errs, landing.ExecRunner, time.Now)
	case "watch":
		return runWatch(args[1:], out, errs)
	case "daemon":
		return runDaemon(args[1:], out, errs, getenv)
	case "request-release":
		return runRequestRelease(args[1:], out, errs)
	case "request-full-run":
		return runRequestFullRun(args[1:], out, errs)
	case "change-files":
		return runChangeFiles(args[1:], out, errs)
	}
	fmt.Fprintf(errs, "landing: unknown command %q\n%s\n", args[0], usage)
	return landing.ExitUsage
}

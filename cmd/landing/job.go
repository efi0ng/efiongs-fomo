package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/interrupt"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/boxjob"
	"github.com/efi0ng/efiongs-fomo/internal/lease"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
	"github.com/efi0ng/efiongs-fomo/internal/pool/client"
)

// suiteFolder is where a whole-suite job leaves its answer, in the daemon's folder.
const suiteFolder = landing.SuiteFolder

type stringList []string

func (l *stringList) String() string     { return strings.Join(*l, ",") }
func (l *stringList) Set(v string) error { *l = append(*l, v); return nil }

// options are what the three job commands are told; each infrastructure one may come from the environment, since the
// job service starts a job with its own command line only.
type options struct {
	dir, target, release, logPrefix      string
	poolConfig, credentials, podKey, by  string
	cistore, cistoreConfig, podCistore   string
	secrets                              stringList
	suite, acceptFlaky                   bool
	plan, branch, head, base, resultJSON string
	boxJobs, factory                     string
	pr                                   int
}

func parse(command string, args []string, errs io.Writer, getenv func(string) string) (options, error) {
	var o options
	f := flag.NewFlagSet("landing "+command, flag.ContinueOnError)
	f.SetOutput(errs)
	f.StringVar(&o.dir, "dir", "", "the job's folder: the request, the clones, the answer (needed)")
	f.StringVar(&o.target, "target", "", "the branch tested against (needed)")
	f.StringVar(&o.release, "release", ".", "the installed release, whose factory.toml holds [landing]")
	f.StringVar(&o.poolConfig, "pool-config", getenv("LANDING_POOL_CONFIG"), "the pod pool's file")
	f.StringVar(&o.credentials, "credentials", getenv("LANDING_CREDENTIALS"), "the broker login (default: the pool file's)")
	f.StringVar(&o.podKey, "pod-key", getenv("LANDING_POD_KEY"), "the private key that reaches a pod")
	f.StringVar(&o.cistore, "cistore", getenv("LANDING_CISTORE"), "the log store's program")
	f.StringVar(&o.cistoreConfig, "cistore-config", getenv("LANDING_CISTORE_CONFIG"), "the log store's settings file")
	f.StringVar(&o.podCistore, "pod-cistore", getenv("LANDING_POD_CISTORE"), "the log store's program as the pod runs it (default: --cistore)")
	f.Var(&o.secrets, "cistore-secrets", "a file of the log store's secrets (repeat)")
	f.StringVar(&o.by, "by", "", "who asks the pool: session, daemon or schedule")
	if command != "run" {
		f.StringVar(&o.logPrefix, "log-prefix", ".", "the project's place in the log store, where jobs/ and scheduled/ are written")
		f.StringVar(&o.boxJobs, "box-jobs", "", "on a product box: the job service's file")
		f.StringVar(&o.factory, "factory", "", "on a product box: the folder holding the box's Factory release")
	}
	if command == "run" {
		f.BoolVar(&o.suite, "suite", false, "the whole suite of --target, not a pull request")
		f.StringVar(&o.plan, "plan", "", "the plan the pull request belongs to")
		f.StringVar(&o.branch, "branch", "", "the pull request's branch")
		f.StringVar(&o.head, "head", "", "the pull request's head commit")
		f.StringVar(&o.base, "base", "", "the target's commit to merge into")
		f.IntVar(&o.pr, "pr", 0, "the pull request's number")
		f.BoolVar(&o.acceptFlaky, "accept-flaky", false, "count a run failing only known-flaky tests as green")
		f.StringVar(&o.resultJSON, "result-json", "", "where to write the result as JSON")
	}
	if err := f.Parse(args); err != nil {
		return o, err
	}
	if len(o.secrets) == 0 {
		if list := getenv("LANDING_CISTORE_SECRETS"); list != "" {
			o.secrets = filepath.SplitList(list)
		}
	}
	if f.NArg() > 0 {
		return o, fmt.Errorf("unexpected argument %q", f.Arg(0))
	}
	if o.dir == "" || o.target == "" {
		return o, fmt.Errorf("--dir and --target are needed")
	}
	if (o.boxJobs == "") != (o.factory == "") {
		return o, fmt.Errorf("--box-jobs and --factory come together")
	}
	if o.by == "" {
		o.by = map[string]string{"test": pool.OriginDaemon, "suite": pool.OriginSchedule, "run": pool.OriginSession}[command]
	}
	return o, nil
}

// job is test, suite and run: the exit status is the document's (suite: 0 once its answer is written).
func job(command string, args []string, out, errs io.Writer, getenv func(string) string) int {
	var asked []string // a product box's request travels as arguments of its own
	if command == "test" {
		args, asked = splitRequest(args)
	}
	o, err := parse(command, args, errs, getenv)
	if err == nil && command == "test" && (len(asked) > 0) != (o.boxJobs != "") {
		err = fmt.Errorf("a request's arguments and --box-jobs come together")
	}
	if err != nil {
		fmt.Fprintf(errs, "landing %s: %v\n", command, err)
		return landing.ExitUsage
	}
	if command == "test" && o.boxJobs != "" {
		return boxTest(o, asked, out, errs)
	}
	var req landing.Request
	if command == "test" {
		var ok bool
		if req, ok, err = landing.ReadRequest(o.dir); err != nil || !ok || req.Target != o.target {
			if err == nil {
				err = fmt.Errorf("no matching PR test request in %s", o.dir)
			}
			fmt.Fprintf(errs, "landing test: %v\n", err)
			return landing.ExitUsage
		}
		_ = os.Remove(req.ResultPath(o.dir)) // an earlier run's answer is no answer to this one
	}
	if command == "run" && !o.suite {
		req = landing.Request{Job: "by-hand", Plan: o.plan, Branch: o.branch, Target: o.target, Head: o.head, Base: o.base, PR: o.pr, AcceptFlaky: o.acceptFlaky}
		if err := req.Check(); err != nil || o.plan == "" {
			fmt.Fprintf(errs, "landing run: give --plan, --branch, --head and --base (full commit ids) or --suite: %v\n", err)
			return landing.ExitUsage
		}
	}
	ctx, stop := interrupt.Context()
	defer stop()
	say := func(line string) { fmt.Fprintln(out, line) }
	started := time.Now().UTC()

	var box *productBox // the suite on a product box: its clone at the target's tip, held for the run
	if o.boxJobs != "" {
		if box, err = openProductBox(o); err != nil {
			fmt.Fprintf(errs, "landing %s: %v\n", command, err)
			return landing.ExitUsage
		}
		var leave func()
		leave, err = box.enter(ctx, o, "")
		defer leave()
		if errors.Is(err, landing.ErrCloneBusy) {
			fmt.Fprintf(errs, "landing %s: %v\n", command, err)
			return boxjob.ExitWait
		}
	}
	var doc landing.Document
	var runner landing.Job
	if err == nil {
		runner, err = newJob(o, command, say, box)
	}
	switch {
	case err != nil:
		doc = unstarted(o, command, req, started, err)
	case command == "suite" || o.suite:
		doc = runner.Suite(ctx, o.target, command == "suite")
	default:
		doc = runner.Test(ctx, req)
	}
	return finish(command, o, req, doc, started, out, errs)
}

// unstarted is the answer of a run whose settings or tools could not be had: stopped, in words.
func unstarted(o options, command string, req landing.Request, started time.Time, err error) landing.Document {
	d := landing.NewDocument(req.Plan, req.Branch, o.target, req.AcceptFlaky, command == "suite" || o.suite, command == "suite", started.Format("2006-01-02T15:04:05Z"))
	if command == "suite" || o.suite {
		d.Plan, d.Branch, d.AcceptFlaky = landing.SuitePlan, o.target, true
	}
	d.Finish("stopped", err.Error())
	return d
}

// finish writes the answer where each command leaves it, prints the result line last and gives the exit status.
func finish(command string, o options, req landing.Request, doc landing.Document, started time.Time, out, errs io.Writer) int {
	var wrote error
	switch {
	case command == "test":
		wrote = os.WriteFile(req.ResultPath(o.dir), doc.Indented(), 0o644)
	case command == "run" && o.resultJSON != "":
		wrote = os.WriteFile(o.resultJSON, doc.Indented(), 0o644)
	case command == "suite":
		wrote = writeSuiteAnswer(o.dir, doc, started)
	}
	if wrote != nil {
		fmt.Fprintf(errs, "landing %s: the result could not be written: %v\n", command, wrote)
	}
	fmt.Fprintln(out, doc.Line())
	if wrote != nil { // whoever asked finds no answer: never a green end
		return landing.ExitStopped
	}
	if command == "suite" {
		fmt.Fprintf(out, "full suite job: the landing job ended: %s\n", doc.Outcome)
		return 0
	}
	return doc.ExitStatus
}

// writeSuiteAnswer clears the job's folder and leaves result.json and job.json there: when it started, the head and
// the result, or the reason nothing ran (a run that never got a run id).
func writeSuiteAnswer(dir string, doc landing.Document, started time.Time) error {
	folder := filepath.Join(dir, suiteFolder)
	if err := os.RemoveAll(folder); err != nil {
		return err
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(folder, "result.json"), doc.Indented(), 0o644); err != nil {
		return err
	}
	done := map[string]any{"started": started.Format("2006-01-02T15:04:05.000000-07:00")}
	if doc.RunID == nil {
		done["not_started"] = doc.Message
	} else {
		done["head"], done["code"], done["result"] = doc.BranchHead, doc.ExitStatus, doc
	}
	data, err := json.MarshalIndent(done, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(folder, "job.json"), append(data, '\n'), 0o644)
}

// newJob is the real job for the options: the settings, the host's tools and, when a pod is asked for, the pool. box is
// nil except on a product box.
func newJob(o options, command string, say func(string), box *productBox) (landing.Job, error) {
	release, err := filepath.Abs(o.release)
	if err != nil {
		return landing.Job{}, err
	}
	settings, err := landing.Load(release)
	if err != nil {
		return landing.Job{}, err
	}
	env := landing.NewEnv(settings, release, o.dir, statusReader(release), say)
	rental := landing.Rental{
		By: o.by, KeyFile: o.podKey,
		Cistore: landing.CistoreSpec{Program: o.cistore, Config: o.cistoreConfig, Secrets: o.secrets, Pod: orElse(o.podCistore, o.cistore)},
	}
	if self, err := os.Executable(); err == nil {
		rental.Command = []string{self, "pod"}
	}
	if command == "test" && box == nil {
		rental.StageFile = filepath.Join(o.dir, landing.RequestName)
	}
	if box != nil {
		box.apply(&env, &rental, o)
	}
	j := landing.NewJob(env, rental, rental.Cistore.Store())
	j.LogPrefix = o.logPrefix
	j.Rent = func(ctx context.Context, p landing.Prepared, r landing.Rental) (landing.Leased, error) {
		deps, closePool, err := leaseDeps(o, env)
		if err != nil {
			return landing.Leased{}, &landing.Stopped{Outcome: "stopped", Reason: err.Error()}
		}
		defer closePool()
		r.Deps = deps
		return env.Rent(ctx, p, r)
	}
	return j, nil
}

func orElse(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// leaseDeps are what a lease reaches: the pool over its broker, the clock and the reader of the pod's host.
func leaseDeps(o options, env landing.Env) (lease.Deps, func(), error) {
	switch {
	case o.poolConfig == "" || o.podKey == "":
		return lease.Deps{}, nil, fmt.Errorf("the pool is not set up here: --pool-config and --pod-key are needed")
	case o.cistore == "" || o.cistoreConfig == "":
		return lease.Deps{}, nil, fmt.Errorf("the log store is not set up here: --cistore and --cistore-config are needed")
	}
	cfg, err := pool.LoadConfig(o.poolConfig)
	if err != nil {
		return lease.Deps{}, nil, fmt.Errorf("the pod pool's file cannot be used: %w", err)
	}
	key, err := os.ReadFile(o.podKey)
	if err != nil {
		return lease.Deps{}, nil, fmt.Errorf("the pod key cannot be read: %w", err)
	}
	reading, err := env.Reading()
	if err != nil {
		return lease.Deps{}, nil, err
	}
	reader, err := lease.SSHReader(key, reading, 2*time.Minute)
	if err != nil {
		return lease.Deps{}, nil, err
	}
	p, closePool, err := client.LeasePool(cfg, o.credentials, "landing")
	if err != nil {
		return lease.Deps{}, nil, fmt.Errorf("the pod pool cannot be reached: %w", err)
	}
	return lease.Deps{Pool: p, Clock: client.RealClock{}, Reader: reader}, closePool, nil
}

// statusReader reads a commit's statuses as the App, made on first use: a run that needs none never asks for the App's login.
func statusReader(release string) func(context.Context, string) ([]githubapp.Status, error) {
	var once sync.Once
	var c *githubapp.Client
	var err error
	return func(ctx context.Context, sha string) ([]githubapp.Status, error) {
		once.Do(func() {
			home, _ := os.UserHomeDir()
			var s githubapp.Settings
			if s, err = githubapp.LoadSettings(release, os.Environ(), home); err != nil {
				return
			}
			var repo string
			if repo, err = githubapp.OriginRepo(ctx, release); err != nil {
				return
			}
			c = &githubapp.Client{ClientID: s.ClientID, KeyFile: s.KeyFile, Repo: repo, Permissions: githubapp.StatusRead}
		})
		if err != nil {
			return nil, err
		}
		return c.Statuses(ctx, sha)
	}
}

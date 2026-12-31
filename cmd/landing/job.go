package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/landing"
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
	dir, target, release, logPrefix     string
	poolConfig, credentials, podKey, by string
	cistore, cistoreConfig, podCistore  string
	secrets                             stringList
	boxJobs, factory                    string
	fullRun                             string // the job id of a requested full run, which its answer carries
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
	f.StringVar(&o.logPrefix, "log-prefix", ".", "the project's place in the log store, where jobs/ and scheduled/ are written")
	f.StringVar(&o.boxJobs, "box-jobs", "", "the job service's file (needed)")
	f.StringVar(&o.factory, "factory", "", "the folder holding the box's Factory release (needed)")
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
	if o.dir == "" || o.target == "" || o.boxJobs == "" || o.factory == "" {
		return o, fmt.Errorf("--dir, --target, --box-jobs and --factory are needed")
	}
	if o.by == "" {
		o.by = map[string]string{"test": pool.OriginDaemon, "suite": pool.OriginSchedule}[command]
	}
	return o, nil
}

// job is test and suite, jobs of a product box: the central daemon's request travels as arguments of its own.
func job(command string, args []string, out, errs io.Writer, getenv func(string) string) int {
	args, asked := splitRequest(args)
	o, err := parse(command, args, errs, getenv)
	if err == nil && len(asked) == 0 {
		err = fmt.Errorf("the request's arguments are needed: the central daemon sends them")
	}
	if err != nil {
		fmt.Fprintf(errs, "landing %s: %v\n", command, err)
		return landing.ExitUsage
	}
	if command == "suite" {
		return boxSuite(o, asked, out, errs)
	}
	return boxTest(o, asked, out, errs)
}

// unstarted is the answer of a run whose settings or tools could not be had: stopped, in words.
func unstarted(o options, command string, req landing.Request, started time.Time, err error) landing.Document {
	suite := command == "suite"
	d := landing.NewDocument(req.Plan, req.Branch, o.target, req.AcceptFlaky, suite, suite, started.Format("2006-01-02T15:04:05Z"))
	if suite {
		d.Plan, d.Branch, d.AcceptFlaky = landing.SuitePlan, o.target, true
	}
	d.Finish("stopped", err.Error())
	return d
}

// finishSuite leaves the suite's answer in the job's folder, prints the result line and gives the exit status.
func finishSuite(o options, doc landing.Document, started time.Time, out, errs io.Writer) int {
	wrote := writeSuiteAnswer(o.dir, o.fullRun, doc, started)
	if wrote != nil {
		fmt.Fprintf(errs, "landing suite: the result could not be written: %v\n", wrote)
	}
	fmt.Fprintln(out, doc.Line())
	if wrote != nil { // whoever asked finds no answer: never a green end
		return landing.ExitStopped
	}
	fmt.Fprintf(out, "full suite job: the landing job ended: %s\n", doc.Outcome)
	return 0
}

// writeSuiteAnswer clears the job's folder and leaves result.json and job.json there: when it started, the head and
// the result, or the reason nothing ran (a run that never got a run id). A full run's answer also names its job.
func writeSuiteAnswer(dir, job string, doc landing.Document, started time.Time) error {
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
	if job != "" {
		done["job"] = job
	}
	data, err := json.MarshalIndent(done, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(folder, "job.json"), append(data, '\n'), 0o644)
}

// newJob is the real job for the options on the product box: the settings, the host's tools and, when a pod is asked
// for, the pool.
func newJob(o options, say func(string), box *productBox) (landing.Job, error) {
	release, err := filepath.Abs(o.release)
	if err != nil {
		return landing.Job{}, err
	}
	settings, err := landing.Load(release)
	if err != nil {
		return landing.Job{}, err
	}
	env := landing.NewEnv(settings, release, o.dir, nil, say)
	rental := landing.Rental{
		By: o.by, KeyFile: o.podKey,
		Cistore: landing.CistoreSpec{Program: o.cistore, Config: o.cistoreConfig, Secrets: o.secrets, Pod: orElse(o.podCistore, o.cistore)},
	}
	if self, err := os.Executable(); err == nil {
		rental.Command = []string{self, "pod"}
	}
	box.apply(&env, &rental, o)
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

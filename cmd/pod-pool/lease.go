package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/interrupt"
	"github.com/efi0ng/efiongs-fomo/internal/lease"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
	"github.com/efi0ng/efiongs-fomo/internal/pool/client"
	"github.com/efi0ng/efiongs-fomo/internal/pool/rounds"
)

// exitError is a command that ended with a status of its own, which the report holds too.
type exitError int

func (e exitError) Error() string { return fmt.Sprintf("exit status %d", int(e)) }

// stringList is a flag given more than once.
type stringList []string

func (l *stringList) String() string     { return strings.Join(*l, ",") }
func (l *stringList) Set(v string) error { *l = append(*l, v); return nil }

// The limits of the time a pod has to be fit after it began to run.
const (
	minReady = 30 * time.Second
	maxReady = 15 * time.Minute
)

// leaseDeps are what `lease` reaches out to; a test replaces them.
var (
	leaseContext = interrupt.Context
	leasePool    = func(cfg pool.Config, credentials string) (lease.Pool, func(), error) {
		nc, err := connect(cfg, credentials)
		if err != nil {
			return nil, nil, err
		}
		return client.NATS{Conn: nc}, nc.Close, nil
	}
	leaseReader = lease.SSHReader
	leaseClock  = realClock{}
)

type realClock struct{}

func (realClock) Now() time.Time                         { return time.Now() }
func (realClock) After(d time.Duration) <-chan time.Time { return time.After(d) }

var _ rounds.Clock = realClock{}

// leaseCommand holds a landing's pod while COMMAND runs: the pool's landing pod, checked, with COMMAND run as a child
// that is given the pod's address, port, user and key path in its environment. See the usage text for the settings.
func leaseCommand(args []string, _, errs io.Writer) error {
	var (
		credentials, plan, branch, run, forPR, by, key, reportPath, progressPath, reading, check *string
		maxPrice, minFree, maxSlow                                                               *float64
		ready, renting, capTime, renew, poll, grace                                              *time.Duration
		failedStarts, removed                                                                    *int
		cards, exclude                                                                           stringList
	)
	flags, config, err := flagsFor("lease", args, errs, func(f *flag.FlagSet) {
		credentials = f.String("credentials", "", "the broker login (default: broker.credentials_file)")
		plan, branch = f.String("plan", "", "the plan the pod is for"), f.String("branch", "", "the branch the pod is for")
		run, forPR = f.String("run", "", "the run's id, for the pool's record"), f.String("for", "", "the pull request the pod is for")
		by = f.String("by", pool.OriginDaemon, "who asks: session, daemon or schedule")
		maxPrice = f.Float64("max-price", 0, "the highest price an hour the rental may cost (0: the pool file's cap)")
		f.Var(&cards, "card", "a card to try first, as the provider spells it (repeat for each, preferred first)")
		f.Var(&exclude, "exclude-provider", "a provider to leave out (repeat for each)")
		ready = f.Duration("ready", 5*time.Minute, "how long after it began to run a pod has to be fit (30s to 15m)")
		renting = f.Duration("renting", 15*time.Minute, "renting stops after this long in all")
		failedStarts = f.Int("max-failed-starts", 5, "the run stops at this many failed starts")
		removed = f.Int("removed-before-use", 2, "a provider with this many pods removed before use is left out")
		capTime = f.Duration("cap", 0, "a pod is removed this long after it began to run (needed)")
		renew = f.Duration("renew", 5*time.Minute, "how often the lease is renewed")
		poll = f.Duration("poll", 5*time.Second, "between tries to reach a pod that does not answer yet")
		grace = f.Duration("grace", 20*time.Second, "after a stop, how long COMMAND has to end before it is killed")
		minFree = f.Float64("min-free-cpus", 8, "a host with fewer free CPUs is too busy")
		maxSlow = f.Float64("max-slowdown", 2, "a host that slows CPU work more than this is too busy")
		reading = f.String("reading-command", "pod-check reading", "what is run on the pod to read its host (split at spaces)")
		check = f.String("check", "", "the project's own check of a pod, run here before COMMAND (split at spaces)")
		key = f.String("key-file", "", "the private key's path: COMMAND is given the path, never the key (needed)")
		reportPath = f.String("report", "", "where the report (JSON) goes (needed)")
		progressPath = f.String("progress", "", "where one JSON line goes for each renting event")
	})
	if err != nil {
		return err
	}
	switch {
	case flags.NArg() == 0:
		return usageError("a COMMAND after -- is needed")
	case *plan == "" || *branch == "" || *forPR == "" || *key == "" || *reportPath == "" || *capTime <= 0:
		return usageError("--plan, --branch, --for, --key-file, --report and --cap are needed")
	case *ready < minReady || *ready > maxReady:
		return usageError("--ready is from 30s to 15m")
	case *failedStarts < 1 || *removed < 1 || *renting <= 0 || *renew <= 0 || *poll <= 0 || *grace < 0:
		return usageError("--max-failed-starts, --removed-before-use, --renting, --renew and --poll must be above 0")
	}
	// What fails from here to the end of the run is the lease's own failure (exit 6, a report that says so), never COMMAND's.
	failed := func(err error) error {
		rep := lease.Report{End: lease.EndError, Reason: err.Error(), Pods: []lease.PodReport{}, FailedStarts: []lease.FailedStart{}}
		if werr := rep.Write(*reportPath); werr != nil {
			err = fmt.Errorf("%w (and the report cannot be written: %v)", err, werr)
		}
		fmt.Fprintf(errs, "pod-pool: %v\n", err)
		return exitError(lease.ExitLeaseFailed)
	}
	cfg, err := pool.LoadConfig(*config)
	if err != nil {
		return failed(err)
	}
	keyData, err := os.ReadFile(*key)
	if err != nil {
		return failed(fmt.Errorf("the key file cannot be read: %w", err))
	}
	reader, err := leaseReader(keyData, *reading, 2*time.Minute)
	if err != nil {
		return failed(err)
	}
	var progress io.Writer
	if *progressPath != "" {
		f, err := os.OpenFile(*progressPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return failed(fmt.Errorf("the progress file cannot be opened: %w", err))
		}
		defer f.Close()
		progress = f
	}
	p, closePool, err := leasePool(cfg, *credentials)
	if err != nil {
		return failed(err)
	}
	defer closePool()
	ctx, stop := leaseContext()
	defer stop()
	machine, _ := os.Hostname()
	report := lease.Run(ctx, lease.Deps{Pool: p, Clock: leaseClock, Reader: reader, Progress: progress}, lease.Settings{
		Plan: *plan, Branch: *branch, Run: *run, By: *by, Machine: machine, For: *forPR,
		MaxPricePerHour: *maxPrice, Cards: cards, ExcludeProviders: exclude,
		Ready: *ready, Renting: *renting, MaxFailedStarts: *failedStarts, RemovedBeforeUse: *removed, Cap: *capTime,
		Renew: *renew, Poll: *poll, Grace: *grace, MinFreeCPUs: *minFree, MaxSlowdown: *maxSlow,
		KeyFile: *key, Check: strings.Fields(*check), Command: flags.Args(), Stdout: os.Stdout, Stderr: errs,
	})
	if err := report.Write(*reportPath); err != nil {
		fmt.Fprintf(errs, "pod-pool: the report cannot be written: %v\n", err)
		return exitError(lease.ExitLeaseFailed)
	}
	if report.End == lease.EndNoPod && report.Reason != "" {
		fmt.Fprintf(errs, "pod-pool: no pod: %s\n", report.Reason)
	}
	if code := report.ExitCode(); code != 0 {
		return exitError(code)
	}
	return nil
}

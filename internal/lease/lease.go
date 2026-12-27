// Package lease holds a landing's pod while the project's command runs. It asks the pool for a landing pod, drops a pod
// that is unfit or late, keeps the lease while the command runs on a pod it passes in the command's environment, and
// removes the pod when the command ends, when the run is stopped and when the spend cap comes. Every limit is a setting.
package lease

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"time"

	starter "github.com/efi0ng/efiongs-fomo/command"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
	"github.com/efi0ng/efiongs-fomo/internal/pool/rounds"
)

// releaseWait is how long the release of a pod is tried; it is made even when the run was interrupted.
const releaseWait = time.Minute

// Clock is time that a test moves by hand.
type Clock = rounds.Clock

// Pool is the pool's lease services.
type Pool interface {
	rounds.Requester
	Renew(ctx context.Context, in pool.LeaseIn) (pool.Reply, error)
	Release(ctx context.Context, in pool.LeaseIn) (pool.Reply, error)
}

// Settings are what a run is told. Durations are the project's rules; none is hard-coded here.
type Settings struct {
	Plan, Branch, Run string
	By, Machine, For  string // who asks, from where, and the pull request the pod is for
	MaxPricePerHour   float64
	Cards             []string
	ExcludeProviders  []string
	CPU               bool   // ask for a CPU pod; where the pool gives none the run goes on with a card pod, and says so
	Repository        string // the repository the pod is for, owner/name; "": none is named

	Ready            time.Duration // a pod must be fit this long after it began to run
	Renting          time.Duration // renting stops after this long in all
	MaxFailedStarts  int           // the run stops at this many failed starts
	RemovedBeforeUse int           // a provider with this many pods removed before use is left out
	Cap              time.Duration // a pod is removed this long after it began to run
	Renew            time.Duration // how often the lease is renewed
	Poll             time.Duration // between tries to read a pod that is not reachable yet
	Grace            time.Duration // after a stop, how long COMMAND has to end before it is killed
	MinFreeCPUs      float64
	MaxSlowdown      float64

	KeyFile  string   // the path COMMAND is given; the key itself is never read here
	Check    []string // the project's own check of a pod, run before COMMAND; empty: none
	CheckDir string   // the folder Check runs in; empty: this process's
	CheckEnv []string // what Check's environment is made from, before the pod's facts; nil: this process's
	Command  []string

	Stdout, Stderr io.Writer
}

// Deps are what a run calls out to.
type Deps struct {
	Pool     Pool
	Clock    Clock
	Reader   Reader
	Progress io.Writer // one JSON line for each event; nil: none
}

// Run asks for pods until COMMAND has run on one, or the rules end the run.
func Run(ctx context.Context, d Deps, s Settings) Report {
	r := &run{d: d, s: s, prog: progress{d.Progress, d.Clock}, started: d.Clock.Now(), removed: map[string]int{}, cpu: s.CPU}
	r.rep.Pods, r.rep.FailedStarts = []PodReport{}, []FailedStart{}
	r.exclude = slices.Clone(s.ExcludeProviders)
	r.loop(ctx)
	for _, p := range r.rep.Pods {
		r.rep.TotalUSD += p.CostUSD
	}
	r.rep.TotalUSD = round(r.rep.TotalUSD)
	return r.rep
}

type run struct {
	d       Deps
	s       Settings
	prog    progress
	rep     Report
	started time.Time
	removed map[string]int // provider: pods removed before use
	exclude []string
	say     string // the last thing rounds said
	gaveUp  bool   // the pool gave up a rental during the last round
	cpu     bool   // a CPU pod is asked for
	refusal string // the words of an outright refusal during the last round
	warned  bool   // the line about the pool's default image was printed
}

func (r *run) loop(ctx context.Context) {
	for {
		left := r.s.Renting - r.d.Clock.Now().Sub(r.started)
		switch {
		case len(r.rep.FailedStarts) >= r.s.MaxFailedStarts:
			r.noPod(fmt.Sprintf("%d starts failed", len(r.rep.FailedStarts)))
			return
		case left <= 0:
			r.noPod(fmt.Sprintf("renting went on for %s without a fit pod", r.s.Renting))
			return
		}
		r.prog.say(event{Event: "waiting", Cards: r.s.Cards, FailedStarts: len(r.rep.FailedStarts)})
		in := pool.RequestIn{V: pool.ProtocolVersion, Plan: r.s.Plan, Branch: r.s.Branch, Run: r.s.Run, Kind: pool.KindLanding,
			CPU: r.cpu, Origin: &pool.Origin{By: r.s.By, Machine: r.s.Machine, For: r.s.For},
			MaxPricePerHour: r.s.MaxPricePerHour, Cards: r.s.Cards, ExcludeProviders: slices.Clone(r.exclude), Repository: r.s.Repository}
		r.refusal = ""
		reply, outcome := rounds.Ask(ctx, watcher{r.d.Pool, r}, r.d.Clock, in, left, 0, func(m string) { r.say = m })
		switch {
		case outcome == rounds.Granted:
			if r.use(ctx, reply) {
				return
			}
		case r.gaveUp:
			r.gaveUp = false
		case ctx.Err() != nil:
			r.rep.End = EndStopped
			return
		case r.cpu && r.refusal != "": // a pool of an older release refuses a landing that asks for a CPU pod
			r.cardPod("the pool refused one (" + r.refusal + ")")
		default:
			r.noPod(r.say)
			return
		}
	}
}

func (r *run) noPod(why string) { r.rep.End, r.rep.Reason = EndNoPod, why }

// cardPod goes on with a card pod where a CPU pod was asked for, and says why.
func (r *run) cardPod(why string) {
	r.cpu = false
	r.prog.say(event{Event: "card_pod", Why: why, FailedStarts: len(r.rep.FailedStarts)})
}

// watcher sees each reply, to count a rental the pool gave up (a "no pod" naming its provider) as a failed start and
// end its round, so the next round asks with that provider counted. A "no pod" naming none (no card on offer, no place
// free) is no failed start: it is a "waiting" line, and the round's rest is waited out within the renting limit.
type watcher struct {
	Pool
	r *run
}

func (w watcher) Request(ctx context.Context, in pool.RequestIn) (pool.Reply, error) {
	reply, err := w.Pool.Request(ctx, in)
	switch {
	case err == nil && reply.NoPod && reply.Provider != "":
		w.r.failedStart(reply.Provider, "the pool gave up the rental: "+reply.Error)
		w.r.gaveUp = true
		reply.NoPod = false
	case err == nil && reply.NoPod: // no card on offer or no place yet: nothing was rented, the rounds go on
		w.r.prog.say(event{Event: "waiting", Cards: w.r.s.Cards, Why: reply.Error, FailedStarts: len(w.r.rep.FailedStarts)})
	case err == nil && !reply.OK:
		w.r.refusal = reply.Error
	}
	return reply, err
}

func (r *run) failedStart(provider, why string) {
	r.rep.FailedStarts = append(r.rep.FailedStarts, FailedStart{Provider: provider, Why: why})
	r.removed[provider]++
	if provider != "" && r.removed[provider] == r.s.RemovedBeforeUse {
		r.exclude = append(r.exclude, provider)
	}
	r.prog.say(event{Event: "failed_start", Provider: provider, Why: why, FailedStarts: len(r.rep.FailedStarts)})
}

// use runs COMMAND on a granted pod and reports whether the run is over; false: the pod was dropped, ask again.
func (r *run) use(ctx context.Context, grant pool.Reply) bool {
	access := *grant.Pod
	running := grant.RunningSince
	if running.IsZero() {
		running = r.d.Clock.Now()
	}
	pod := PodReport{Name: access.Name, Provider: access.Provider, Card: grant.Card, PricePerHour: grant.PricePerH}
	if r.cpu && !grant.CPU {
		r.cardPod("the pool rents none for this request")
	}
	if line := pool.DefaultImageLine(r.s.Repository, grant); line != "" && !r.warned && r.s.Stderr != nil {
		r.warned = true
		fmt.Fprintln(r.s.Stderr, "warning: "+line)
	}
	r.prog.say(event{Event: "running", Provider: access.Provider, Card: grant.Card, PricePerHour: grant.PricePerH, FailedStarts: len(r.rep.FailedStarts)})

	work, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	go r.renew(work, cancel, grant.Lease)
	env := r.env(access, grant, os.Environ())
	checkEnv := env
	if r.s.CheckEnv != nil {
		checkEnv = r.env(access, grant, r.s.CheckEnv)
	}

	kind, why := r.fit(work, access, running, checkEnv)
	switch {
	case ctx.Err() != nil:
		r.end(ctx, grant, &pod, running, EndStopped)
		r.rep.End = EndStopped
	case context.Cause(work) != nil:
		r.end(ctx, grant, &pod, running, "lease lost")
		r.rep.End, r.rep.Reason = EndStopped, context.Cause(work).Error()
	case kind != "":
		r.end(ctx, grant, &pod, running, kind)
		r.prog.say(event{Event: "dropped", Provider: access.Provider, Card: grant.Card, Why: why, FailedStarts: len(r.rep.FailedStarts)})
		r.failedStart(access.Provider, why)
		return false
	default:
		r.command(ctx, work, grant, &pod, running, env)
	}
	return true
}

var errLeaseLost = errors.New("the lease could not be renewed")

// renew keeps the lease until ctx ends; a renewal the pool refuses ends the work.
func (r *run) renew(ctx context.Context, cancel context.CancelCauseFunc, lease string) {
	tick := time.NewTicker(r.s.Renew)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		rep, err := r.d.Pool.Renew(ctx, pool.LeaseIn{V: pool.ProtocolVersion, Lease: lease})
		switch {
		case ctx.Err() != nil:
			return
		case err != nil:
			cancel(fmt.Errorf("%w (%v)", errLeaseLost, err))
			return
		case !rep.OK:
			cancel(fmt.Errorf("%w (%s)", errLeaseLost, rep.Error))
			return
		}
	}
}

// Why a pod is dropped before use.
const (
	kindUnfit = "unfit"
	kindLate  = "late"
)

// fit waits for the pod to be reachable and checks it, within Ready of the moment it began to run. It returns what is
// wrong with the pod, or "" when it is fit (or when ctx ended, which the caller sees).
func (r *run) fit(ctx context.Context, access pool.PodAccess, running time.Time, env []string) (kind, why string) {
	limit := running.Add(r.s.Ready)
	fctx, cancel := context.WithTimeout(ctx, max(limit.Sub(r.d.Clock.Now()), 0))
	defer cancel()
	late := func(what string) (string, string) {
		return kindLate, fmt.Sprintf("the pod was not fit %s after it began to run: %s", r.s.Ready, what)
	}
	var failed error // the last read that ended on its own: one the limit cut off says only that the time was up
	for {
		rd, err := r.d.Reader(fctx, access)
		if err == nil {
			if why := busy(rd, r.s); why != "" {
				return kindUnfit, why
			}
			break
		}
		if ctx.Err() != nil {
			return "", ""
		}
		if fctx.Err() == nil || failed == nil {
			failed = err
		}
		if fctx.Err() != nil || r.d.Clock.Now().After(limit) {
			return late(failed.Error())
		}
		select {
		case <-fctx.Done():
		case <-time.After(r.s.Poll):
		}
	}
	if len(r.s.Check) == 0 {
		return "", ""
	}
	cmd := starter.Context(fctx, r.s.Check[0], r.s.Check[1:]...)
	cmd.Dir, cmd.Env, cmd.Stdout, cmd.Stderr = r.s.CheckDir, env, r.s.Stdout, r.s.Stderr
	err := cmd.Run()
	switch {
	case err == nil:
		return "", ""
	case ctx.Err() != nil:
		return "", ""
	case fctx.Err() != nil:
		return late("the project's check did not end in time")
	}
	return kindUnfit, "the project's check refused the pod (" + err.Error() + ")"
}

// env is the environment COMMAND and the check run in: base and the pod's address, port, user and the path of the
// key, never the key and never the lease.
func (r *run) env(a pool.PodAccess, grant pool.Reply, base []string) []string {
	return append(slices.Clip(base),
		"POD_NAME="+a.Name, "POD_PROVIDER="+a.Provider, "POD_CARD="+grant.Card, "POD_ADDRESS="+a.Address,
		"POD_PORT="+strconv.Itoa(a.Port), "POD_USER="+a.User, "POD_HOST_KEY="+a.HostKey, "POD_KEY_FILE="+r.s.KeyFile)
}

// command runs COMMAND until it ends, the cap comes, or the work is stopped, and releases the pod.
func (r *run) command(ctx, work context.Context, grant pool.Reply, pod *PodReport, running time.Time, env []string) {
	cmd := starter.New(r.s.Command[0], r.s.Command[1:]...)
	cmd.Env, cmd.Stdout, cmd.Stderr = env, r.s.Stdout, r.s.Stderr
	if err := cmd.Start(); err != nil {
		r.end(ctx, grant, pod, running, EndDone)
		minus := -1
		r.rep.End, r.rep.Reason, r.rep.CommandExit = EndDone, "COMMAND could not be started: "+err.Error(), &minus
		return
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	capTimer := time.NewTimer(max(running.Add(r.s.Cap).Sub(r.d.Clock.Now()), 0))
	defer capTimer.Stop()
	select {
	case err := <-exited:
		if ctx.Err() != nil { // the stop reached COMMAND too, and it ended first
			r.end(ctx, grant, pod, running, EndStopped)
			r.rep.End = EndStopped
			return
		}
		code := exitStatus(err)
		r.end(ctx, grant, pod, running, EndDone)
		r.rep.End, r.rep.CommandExit = EndDone, &code
	case <-capTimer.C:
		r.end(ctx, grant, pod, running, EndCap)
		r.rep.End = EndCap
		_ = cmd.Process.Kill()
		<-exited
	case <-work.Done():
		why := EndStopped
		if ctx.Err() == nil {
			why = "lease lost"
		}
		r.end(ctx, grant, pod, running, why) // the pod goes first: COMMAND may ignore the stop
		r.rep.End = EndStopped
		if ctx.Err() == nil {
			r.rep.Reason = context.Cause(work).Error()
		}
		select {
		case <-exited:
		case <-time.After(r.s.Grace):
			_ = cmd.Process.Kill()
			<-exited
		}
	}
}

func exitStatus(err error) int {
	var exit *exec.ExitError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &exit):
		return exit.ExitCode()
	}
	return -1
}

// end releases the pod with removal and notes it, with its cost, in the report. It is done even when the run was
// interrupted, so a stopped landing never leaves its pod to the lease's lapse.
func (r *run) end(ctx context.Context, grant pool.Reply, pod *PodReport, running time.Time, why string) {
	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), releaseWait)
	defer cancel()
	rel, err := r.d.Pool.Release(rctx, pool.LeaseIn{V: pool.ProtocolVersion, Lease: grant.Lease, Remove: true})
	if err == nil && !rel.OK {
		err = errors.New(rel.Error)
	}
	pod.Ended = why
	switch {
	case err != nil:
		pod.ReleaseError = err.Error()
		pod.CostUSD = round(grant.PricePerH * r.d.Clock.Now().Sub(running).Hours())
	case rel.Cost != nil:
		pod.CostUSD, pod.CostKnown = round(rel.Cost.Total), true
	}
	r.rep.Pods = append(r.rep.Pods, *pod)
}

func round(x float64) float64 { return math.Round(x*1e6) / 1e6 }

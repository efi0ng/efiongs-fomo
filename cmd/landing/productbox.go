package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/nats-io/nats.go"

	"github.com/efi0ng/efiongs-fomo/internal/interrupt"
	"github.com/efi0ng/efiongs-fomo/internal/jobs"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/boxjob"
	"github.com/efi0ng/efiongs-fomo/internal/pool/client"
)

// A job on a product box runs that product's code from the release folder, the product's clone. The box has no GitHub
// key and no bucket key: what the central daemon and it share travels as internal/landing/boxjob says.

// cloneWait is how long a job waits for the clone another job holds at another commit, or alone.
var cloneWait = 10 * time.Minute

// recordLimit is what keeping the record of an interrupted run may take.
const recordLimit = 20 * time.Second

type productBox struct {
	jobsFile string
	jobs     jobs.Config
	release  string          // the Factory release of the box
	request  *boxjob.Request // the test's; nil for the box's scheduled jobs
	tokens   string          // where the run's job tokens are kept until the job ends
}

// splitRequest is args without those of a request, and those.
func splitRequest(args []string) (rest, request []string) {
	for _, a := range args {
		if boxjob.IsArg(a) {
			request = append(request, a)
		} else {
			rest = append(rest, a)
		}
	}
	return rest, request
}

func openProductBox(o options) (*productBox, error) {
	cfg, err := jobs.LoadConfig(o.boxJobs)
	if err != nil {
		return nil, err
	}
	if cfg.Box == "" {
		return nil, fmt.Errorf("%s names no box: it is not a product box's", o.boxJobs)
	}
	b := &productBox{jobsFile: o.boxJobs, jobs: cfg}
	if o.factory != "" {
		b.release = landing.FactoryRelease(o.factory)
	}
	return b, nil
}

// enter makes the folder for the job's tokens (none for a job with no folder) and brings the product's clone to commit of
// the target ("" is its tip), which it holds until leave, with no other job beside it when alone. leave is never nil,
// whatever err says.
func (b *productBox) enter(ctx context.Context, o options, commit string, alone bool) (leave func(), err error) {
	release := func() {}
	leave = func() {
		if b.tokens != "" {
			os.RemoveAll(b.tokens)
		}
		release()
	}
	if o.dir != "" {
		if b.tokens, err = os.MkdirTemp(o.dir, "job-tokens-"); err != nil {
			return leave, err
		}
	}
	root, err := filepath.Abs(o.release)
	if err != nil {
		return leave, err
	}
	held, err := landing.HoldClone(ctx, landing.ExecGit, root, o.target, commit, alone, cloneWait)
	if err == nil {
		release = held
	}
	return leave, err
}

// environ is what the product's commands get, with the settings keep names.
func (b *productBox) environ(environ []string, o options, keep ...string) []string {
	files := append([]string{b.jobsFile, b.jobs.Broker.CredentialsFile, o.poolConfig, o.credentials, o.podKey, o.cistoreConfig}, o.secrets...)
	clone, _ := filepath.Abs(o.release)
	return landing.WithoutLogins(environ, clone, keep, files...)
}

// apply makes a job a product box's: no login for the product's commands, no App key (the request says what the parent
// commit passed), the log store by the run's token, pods of the release the request names, and the pod-check the box's
// own Factory release pins.
func (b *productBox) apply(env *landing.Env, rental *landing.Rental, o options) {
	env.Environ = b.environ(env.Environ, o, env.Settings.SpendKey, env.Settings.ReadyKey) // the box's settings.env, as the job service gave it
	env.Factory = o.factory
	release := b.release
	if b.request != nil {
		env.Statuses = b.request.Statuses(env.Settings.BotLogin)
		release = b.request.Release
	}
	rental.HostPackage = &release
	rental.Cistore.TokenDir = b.tokens
}

// boxLine is the job's line to the central daemon: its stages and its end, on the box's subjects, with the job service's
// login. With no connection they are dropped: the daemon reads the end from the job service and the log store.
type boxLine struct {
	nc       *nats.Conn
	box, job string
	say      func(string)
}

func (b *productBox) line(job string, say func(string)) boxLine {
	nc, err := client.Connect(b.jobs.Broker.URL, b.jobs.Broker.CredentialsFile, "landing")
	if err != nil {
		say(fmt.Sprintf("The central daemon cannot be told how this job goes (%v).", err))
	}
	return boxLine{nc: nc, box: b.jobs.Box, job: job, say: say}
}

func (l boxLine) publish(subject string, message any) bool {
	data, err := json.Marshal(message)
	if err != nil || l.nc == nil {
		return false
	}
	return l.nc.Publish(subject, data) == nil
}

func (l boxLine) stages() landing.StageFunc {
	return landing.NewStages(time.Now, func(s landing.StageState) bool {
		return l.publish(jobs.StageSubject(l.box, l.job), boxjob.NewStage(l.job, s.Stage, s.Started, s.Percent))
	})
}

func (l boxLine) end(e boxjob.End) {
	e.V, e.Job = boxjob.Version, l.job
	if l.nc == nil {
		return
	}
	defer l.nc.Close()
	if !l.publish(jobs.EndSubject(l.box, l.job), e) || l.nc.FlushTimeout(10*time.Second) != nil {
		l.say("The central daemon was not told that this job ended.")
	}
}

// wait is the end of a job that runs nothing and is no failure of the pull request's.
func (l boxLine) wait(word, why string) int {
	l.say(fmt.Sprintf("wait: %s: %s. Nothing was run.", word, why))
	l.end(boxjob.End{Wait: word})
	return boxjob.ExitWait
}

// boxTest is `landing test` on a product box: the request is its arguments, the stages and the end go to the central
// daemon over the broker, and the record is kept in the run's own folder of the log store.
func boxTest(o options, args []string, out, errs io.Writer) int {
	box, err := openProductBox(o)
	if err != nil {
		fmt.Fprintf(errs, "landing test: %v\n", err)
		return landing.ExitUsage
	}
	req, bad := boxjob.ParseArgs(args)
	other := errors.Is(bad, boxjob.ErrOtherVersion)
	if bad == nil && req.Target != o.target {
		bad = fmt.Errorf("the request is for %s, and this box tests %s", req.Target, o.target)
	}
	if req.Job == "" || (bad != nil && !other) {
		fmt.Fprintf(errs, "landing test: %v\n", bad)
		return landing.ExitUsage
	}
	ctx, stop := interrupt.Context()
	defer stop()
	say := func(line string) { fmt.Fprintln(out, line) }
	line := box.line(req.Job, say)
	switch {
	case other:
		return line.wait(boxjob.OtherRelease, bad.Error())
	case req.Refusal(box.release) != "":
		return line.wait(req.Refusal(box.release), fmt.Sprintf("the request is of Factory release %s and this box runs %q", req.Release, box.release))
	}
	started := time.Now().UTC()
	box.request = &req
	leave, err := box.enter(ctx, o, req.Base, false) // before the settings are read: they are the commit's
	defer leave()
	if errors.Is(err, landing.ErrCloneBusy) {
		return line.wait(boxjob.CloneBusy, err.Error())
	}
	var runner landing.Job
	if err == nil {
		runner, err = newJob(o, say, box)
	}
	var doc landing.Document
	if err != nil {
		doc = unstarted(o, "test", req.Request, started, err)
	} else {
		runner.RunID, runner.KeepNoRecord = req.RunID(), true
		runner.Rental.Stage = line.stages()
		doc = runner.Test(ctx, req.Request)
	}
	saved := box.keepRecord(ctx, o, doc, req.RunID(), say)
	end := boxjob.End{RunID: req.RunID()}
	if !saved || doc.RunID == nil {
		if result := doc.Indented(); boxjob.CheckResult(result) == nil {
			end.Result = result
		} else {
			say("The result is too long to send to the central daemon.")
		}
	}
	line.end(end)
	fmt.Fprintln(out, doc.Line())
	return doc.ExitStatus
}

// keepRecord puts the run's document, one that never started too, where a daemon that missed the end reads it.
func (b *productBox) keepRecord(ctx context.Context, o options, doc landing.Document, runID string, say func(string)) bool {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordLimit) // an interrupted run still leaves it
	defer cancel()
	store := landing.CistoreSpec{Program: o.cistore, Config: o.cistoreConfig, Secrets: o.secrets, TokenDir: b.tokens}.Store()
	if err := doc.SaveAt(ctx, store, o.dir, boxjob.RecordKey(runID)); err != nil {
		say(fmt.Sprintf("the job record could not be written to ci-logs: %v", err))
		return false
	}
	return true
}

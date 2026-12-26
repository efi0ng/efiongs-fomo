// Package daemon is one project's landing loop: it collects a finished test, settles merges, then updates a branch or
// starts one test, and keeps the one test slot across passes and restarts. A Loop holds only its own project's folder,
// GitHub client, settings and job kind, so a daemon can run one for each project it serves.
package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/command"
	"github.com/efi0ng/efiongs-fomo/internal/jobs"
)

// The three things a caller of the job service tells apart: Refused (the service or this host says no, with its
// reason), Unknown (the service has no record of the id: only this may make a run lost) and NoAnswer (nothing came
// back in time: nothing is known, ask again).
type (
	Refused  struct{ Reason string }
	Unknown  struct{ Reason string }
	NoAnswer struct{ Reason string }
)

func (e Refused) Error() string  { return e.Reason }
func (e Unknown) Error() string  { return e.Reason }
func (e NoAnswer) Error() string { return e.Reason }

// Job is the job service's record of a job.
type Job struct {
	ID       string
	Kind     string
	State    string // running, ended, killed, stopped or unknown
	ExitCode *int   // only for ended; -1 when a signal ended it
	Error    string // the reason for killed, stopped and unknown
	Started  time.Time
	Log      string   // the file the job's output goes to, on the service's box
	Args     []string // the arguments the start added
	// Waited is why an ended job ran nothing and is to be tried again: a product box that could not run it. "" otherwise.
	Waited string
}

// JobService is the daemon's one seam to the job service: start, read and list jobs.
type JobService interface {
	// Start starts the kind's job; args are the arguments the kind lists, and only those pass.
	Start(ctx context.Context, id, kind string, args ...string) (Job, error)
	Get(ctx context.Context, id string) (Job, error)
	// Running is the jobs the service says are running.
	Running(ctx context.Context) ([]Job, error)
}

const (
	callTimeout    = 10 // what job-runner waits for the service's answer (its limit is 1 to 30)
	processTimeout = 25 * time.Second

	noService = "no job service on this box: remake the box"
	noClient  = "the job-runner client is not on this box: remake the box"
)

var jobStates = map[string]bool{"running": true, "ended": true, "killed": true, "stopped": true, "unknown": true}

// ExecFunc runs a command and gives its standard output and error and its exit code; err is set only when it did not
// run to an end.
type ExecFunc func(ctx context.Context, name string, args ...string) (stdout, stderr string, code int, err error)

// JobRunner asks the job service through the job-runner command line as it is: the command and folder of a kind belong
// to the service's config, so a caller never gives them.
type JobRunner struct {
	Binary      string // the job-runner program
	Config      string
	Credentials string
	Exec        ExecFunc // exec of the real program unless a test sets it
}

var _ JobService = JobRunner{}

// Unavailable says why the service cannot be asked from this box (it has no config or login, or no client), "" when it can.
// A caller that must not use up a day on a start that cannot be made asks this first.
func (r JobRunner) Unavailable() string {
	switch {
	case !isFile(r.Config) || !isFile(r.Credentials):
		return noService
	case !isFile(r.Binary):
		return noClient
	}
	return ""
}

func (r JobRunner) Start(ctx context.Context, id, kind string, args ...string) (Job, error) {
	return r.job(ctx, "start", append([]string{id, kind}, args...)...)
}

func (r JobRunner) Get(ctx context.Context, id string) (Job, error) { return r.job(ctx, "get", id) }

func (r JobRunner) Running(ctx context.Context) ([]Job, error) {
	reply, err := r.ask(ctx, "list")
	if err != nil {
		return nil, err
	}
	return runningOf(reply)
}

// runningOf is the running jobs of the service's reply to a list, however it was asked.
func runningOf(reply jobs.Reply) ([]Job, error) {
	if !reply.OK {
		return nil, NoAnswer{orDefault(reply.Error, "the job service refused")}
	}
	var running []Job
	for _, j := range reply.Jobs {
		job, err := jobOf(j)
		if err != nil {
			return nil, NoAnswer{"job-runner list gave a list it could not be read from"}
		}
		if job.State == "running" {
			running = append(running, job)
		}
	}
	return running, nil
}

func orDefault(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

func jobOf(j jobs.Job) (Job, error) {
	if !jobStates[j.State] {
		return Job{}, fmt.Errorf("job state %q is not one the service has", j.State)
	}
	return Job{ID: j.ID, Kind: j.Kind, State: j.State, ExitCode: j.ExitCode, Error: j.Error, Started: j.Started, Log: j.Log, Args: j.Args}, nil
}

func (r JobRunner) job(ctx context.Context, verb string, words ...string) (Job, error) {
	reply, err := r.ask(ctx, verb, words...)
	if err != nil {
		return Job{}, err
	}
	return replyJob(verb, reply)
}

// replyJob is the job of the service's reply to a start or a get, or which of the three kinds of no it is.
func replyJob(verb string, reply jobs.Reply) (Job, error) {
	if reply.OK && reply.Job != nil {
		job, err := jobOf(*reply.Job)
		if err != nil {
			return Job{}, NoAnswer{fmt.Sprintf("job-runner %s gave a job it could not be read from", verb)}
		}
		return job, nil
	}
	if reply.Unknown {
		return Job{}, Unknown{orDefault(reply.Error, "the service has no record of the job")}
	}
	reason := orDefault(reply.Error, "the job service refused")
	if verb == "start" {
		return Job{}, Refused{reason}
	}
	return Job{}, NoAnswer{reason}
}

// ask is the service's reply to the verb; a start that cannot be asked is refused, any other call has no answer.
func (r JobRunner) ask(ctx context.Context, verb string, words ...string) (jobs.Reply, error) {
	refuse := func(reason string) (jobs.Reply, error) {
		if verb == "start" {
			return jobs.Reply{}, Refused{reason}
		}
		return jobs.Reply{}, NoAnswer{reason}
	}
	if why := r.Unavailable(); why != "" {
		return refuse(why)
	}
	ctx, cancel := context.WithTimeout(ctx, processTimeout)
	defer cancel()
	run := r.Exec
	if run == nil {
		run = execProgram
	}
	args := append([]string{verb, "--config", r.Config, "--credentials", r.Credentials, "--json", "--timeout", strconv.Itoa(callTimeout)}, words...)
	stdout, stderr, code, err := run(ctx, r.Binary, args...)
	if err != nil {
		return jobs.Reply{}, NoAnswer{fmt.Sprintf("job-runner %s did not run (%v)", verb, err)}
	}
	reply, ok := lastReply(stdout)
	if !ok { // exit 1 with no JSON line: the service did not answer
		lines := strings.Split(strings.TrimSpace(stderr), "\n")
		why := fmt.Sprintf("job-runner %s gave no answer (exit %d)", verb, code)
		if last := strings.TrimSpace(lines[len(lines)-1]); last != "" {
			why += ": " + last
		}
		return jobs.Reply{}, NoAnswer{why}
	}
	return reply, nil
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func lastReply(text string) (jobs.Reply, bool) {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	var reply jobs.Reply
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &reply); err != nil {
		return jobs.Reply{}, false
	}
	return reply, true
}

func execProgram(ctx context.Context, name string, args ...string) (string, string, int, error) {
	var out, errs bytes.Buffer
	cmd := command.Context(ctx, name, args...)
	cmd.Stdout, cmd.Stderr = &out, &errs
	err := cmd.Run()
	if exit, ok := err.(*exec.ExitError); ok {
		return out.String(), errs.String(), exit.ExitCode(), nil
	}
	return out.String(), errs.String(), 0, err
}

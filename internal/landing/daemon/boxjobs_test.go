package daemon

import (
	"context"
	"errors"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/efi0ng/efiongs-fomo/internal/jobs"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/boxjob"
)

// The daemon reads what a product box's real job service answers: a request's arguments start the test kind and come back
// on its record, a job that waits ends with the wait's exit code, an argument the kind does not allow is refused in the
// words the daemon waits on, and a job it has no record of is unknown, not silent.
func TestTheDaemonReadsAProductBoxsRealJobService(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the job here is a shell command")
	}
	b := newBoxRig(t)
	b.box.down() // the real service answers instead
	ctx, cancel := context.WithCancel(context.Background())
	js, err := jetstream.New(b.box.nc)
	if err != nil {
		t.Fatal(err)
	}
	service, err := jobs.Open(ctx, jobs.Options{JS: js, Config: jobs.Config{Box: productBoxName, GraceSeconds: 1, LogDir: t.TempDir(), Kinds: map[string]jobs.Kind{
		jobKind: {Command: []string{"sh", "-c", "exit 40"}, Dir: t.TempDir(), TimeLimitSeconds: 10, ArgsMatch: boxjob.ArgsMatch},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	stop, err := service.Serve(b.box.nc)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { stop(); cancel(); service.Wait() })

	args := boxjob.Request{Request: landing.Request{Job: job7, Try: 1, Head: head7, Base: sha('b'), Branch: "wip/plan-7", PR: 7, Plan: "plan-7", Target: "main"}, Started: t0}.Args()
	if _, err := b.jobs.Start(ctx, job7, jobKind, args...); err != nil {
		t.Fatal(err)
	}
	run, err := b.jobs.Get(ctx, job7)
	for until := time.Now().Add(5 * time.Second); err == nil && run.State == jobs.StateRunning && time.Now().Before(until); {
		run, err = b.jobs.Get(ctx, job7)
	}
	if err != nil || run.State != jobs.StateEnded || run.ExitCode == nil || *run.ExitCode != boxjob.ExitWait || !slices.Equal(run.Args, args) {
		t.Fatalf("%+v: %v", run, err)
	}
	if running, err := b.jobs.Running(ctx); err != nil || len(running) != 0 {
		t.Errorf("running %v: %v", running, err)
	}
	var refused Refused
	if _, err := b.jobs.Start(ctx, job7+"-w1", jobKind, "--request-new=1"); !errors.As(err, &refused) || !strings.Contains(refused.Reason, jobs.ArgumentNotAllowed) {
		t.Errorf("an argument the kind does not allow: %v", err)
	}
	var unknown Unknown
	if _, err := b.jobs.Get(ctx, job7+"-w1"); !errors.As(err, &unknown) {
		t.Errorf("a job never started: %v", err)
	}
}

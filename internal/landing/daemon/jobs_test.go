package daemon

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestJobRunnerTellsRefusedUnknownAndNoAnswerApart(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"config", "login", "job-runner"} {
		write(t, filepath.Join(dir, name), "x")
	}
	var argv []string
	reply := func(out, errText string, code int) ExecFunc {
		return func(_ context.Context, name string, args ...string) (string, string, int, error) {
			argv = append([]string{name}, args...)
			return out, errText, code, nil
		}
	}
	runner := func(exec ExecFunc) JobRunner {
		return JobRunner{Binary: filepath.Join(dir, "job-runner"), Config: filepath.Join(dir, "config"), Credentials: filepath.Join(dir, "login"), Exec: exec}
	}
	ctx := context.Background()
	ended := `{"v":1,"ok":true,"job":{"id":"j1","kind":"k","state":"ended","exit_code":3}}`

	job, err := runner(reply(ended+"\n", "", 0)).Start(ctx, "j1", "k")
	if err != nil || job.State != "ended" || job.ExitCode == nil || *job.ExitCode != 3 {
		t.Fatalf("job %+v err %v", job, err)
	}
	want := []string{filepath.Join(dir, "job-runner"), "start", "--config", filepath.Join(dir, "config"), "--credentials", filepath.Join(dir, "login"), "--json", "--timeout", "10", "j1", "k"}
	if !slices.Equal(argv, want) {
		t.Fatalf("command %v", argv)
	}

	var refused Refused
	var unknown Unknown
	var silent NoAnswer
	if _, err := runner(reply(`{"ok":false,"error":"no such kind"}`, "", 1)).Start(ctx, "j1", "k"); !errors.As(err, &refused) || err.Error() != "no such kind" {
		t.Fatalf("a refused start: %v", err)
	}
	if _, err := runner(reply(`{"ok":false,"unknown":true,"error":"no record"}`, "", 3)).Get(ctx, "j1"); !errors.As(err, &unknown) {
		t.Fatalf("an unknown job: %v", err)
	}
	if _, err := runner(reply("", "dial failed\n", 1)).Get(ctx, "j1"); !errors.As(err, &silent) || err.Error() != "job-runner get gave no answer (exit 1): dial failed" {
		t.Fatalf("no answer: %v", err)
	}
	if _, err := runner(reply(`{"ok":true,"job":{"id":"j1","state":"sleeping"}}`, "", 0)).Get(ctx, "j1"); !errors.As(err, &silent) {
		t.Fatalf("a state the service does not have: %v", err)
	}
	list := `{"ok":true,"jobs":[{"id":"a","kind":"k","state":"running"},{"id":"b","kind":"k","state":"ended"}]}`
	if running, err := runner(reply(list, "", 0)).Running(ctx); err != nil || len(running) != 1 || running[0].ID != "a" {
		t.Fatalf("running %+v err %v", running, err)
	}

	// A box with no config is no service: a start is refused, anything else has no answer.
	missing := runner(reply(ended, "", 0))
	missing.Config = filepath.Join(dir, "none")
	if _, err := missing.Start(ctx, "j1", "k"); !errors.As(err, &refused) || err.Error() != noService {
		t.Fatalf("start with no config: %v", err)
	}
	if _, err := missing.Get(ctx, "j1"); !errors.As(err, &silent) {
		t.Fatalf("get with no config: %v", err)
	}
	if err := os.Remove(filepath.Join(dir, "job-runner")); err != nil {
		t.Fatal(err)
	}
	if _, err := runner(reply(ended, "", 0)).Start(ctx, "j1", "k"); err == nil || err.Error() != noClient {
		t.Fatalf("start with no client: %v", err)
	}
}

func TestAJobCarriesItsStartTimeAndLogAndTheRunnerSaysWhyItCannotBeAsked(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"config", "login", "job-runner"} {
		write(t, filepath.Join(dir, name), "x")
	}
	reply := `{"ok":true,"job":{"id":"j1","kind":"k","state":"running","started":"2026-12-19T03:00:01Z","log":"/var/log/j1.log"}}`
	runner := JobRunner{Binary: filepath.Join(dir, "job-runner"), Config: filepath.Join(dir, "config"), Credentials: filepath.Join(dir, "login"),
		Exec: func(context.Context, string, ...string) (string, string, int, error) { return reply, "", 0, nil }}
	job, err := runner.Get(context.Background(), "j1")
	if err != nil || job.Log != "/var/log/j1.log" || job.Started.Format("2006-01-02T15:04:05Z") != "2026-12-19T03:00:01Z" {
		t.Fatalf("job %+v err %v", job, err)
	}
	if why := runner.Unavailable(); why != "" {
		t.Errorf("a box with the service: %q", why)
	}
	runner.Config = filepath.Join(dir, "none")
	if runner.Unavailable() != noService {
		t.Errorf("no config: %q", runner.Unavailable())
	}
	runner.Config, runner.Binary = filepath.Join(dir, "config"), filepath.Join(dir, "none")
	if runner.Unavailable() != noClient {
		t.Errorf("no client: %q", runner.Unavailable())
	}
}

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/lease"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
)

const testLeaseID = "the-other-marker"

// busyPool grants a pod to every request and counts the releases.
type busyPool struct {
	requests, releases int
	repositories       []string
	progress           string // the progress file: its lines at each request are kept in seen
	seen               []int
}

func (p *busyPool) Request(_ context.Context, in pool.RequestIn) (pool.Reply, error) {
	p.requests++
	p.repositories = append(p.repositories, in.Repository)
	data, _ := os.ReadFile(p.progress)
	p.seen = append(p.seen, strings.Count(string(data), "\n"))
	return pool.Reply{V: 1, OK: true, Lease: testLeaseID, PricePerH: 1, RunningSince: time.Now(),
		Pod: &pool.PodAccess{Name: "pod", Provider: "prov", Address: "10.0.0.1", Port: 22, User: "runner", HostKey: "k"}}, nil
}
func (p *busyPool) Renew(context.Context, pool.LeaseIn) (pool.Reply, error) {
	return pool.Reply{V: 1, OK: true}, nil
}
func (p *busyPool) Release(context.Context, pool.LeaseIn) (pool.Reply, error) {
	p.releases++
	return pool.Reply{V: 1, OK: true, Cost: &pool.Cost{Total: 0.1}}, nil
}

func leaseFiles(t *testing.T) (config, key, report, progress string) {
	t.Helper()
	dir := t.TempDir()
	config = filepath.Join(dir, "pool.toml")
	text := "prefix = \"x-review-\"\nmax_pods = 2\nlease_minutes = 25\nidle_minutes = 5\nbackstop_minutes = 15\n"
	for path, data := range map[string]string{config: text, filepath.Join(dir, "key"): "key"} {
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return config, filepath.Join(dir, "key"), filepath.Join(dir, "report.json"), filepath.Join(dir, "progress.jsonl")
}

// Claim: with the settings left at their defaults the 5th failed start stops the run ("no pod", exit 5), every pod is
// released, and neither the output, the report nor the progress file shows the lease id. Each request carries --repository,
// and grants that do not name it give one line for the whole run.
func TestTheFifthFailedStartStopsTheLeaseAndNothingShowsTheLeaseID(t *testing.T) {
	config, key, report, progress := leaseFiles(t)
	p := &busyPool{progress: progress}
	oldPool, oldReader := leasePool, leaseReader
	leasePool = func(pool.Config, string) (lease.Pool, func(), error) { return p, func() {}, nil }
	leaseReader = func([]byte, string, time.Duration) (lease.Reader, error) {
		return func(context.Context, pool.PodAccess) (lease.Reading, error) {
			return lease.Reading{Free: 2, Slowdown: 1}, nil
		}, nil
	}
	t.Cleanup(func() { leasePool, leaseReader = oldPool, oldReader })

	var out, errs bytes.Buffer
	code := run([]string{"lease", "--config", config, "--plan", "p", "--branch", "b", "--for", "PR-1", "--cap", "1h", "--repository", "acme/one",
		"--key-file", key, "--report", report, "--progress", progress, "--", os.Args[0], "-test.run=NONE"}, &out, &errs)
	if code != lease.ExitNoPod {
		t.Fatalf("exit %d, want %d: %s", code, lease.ExitNoPod, errs.String())
	}
	if p.requests != 5 || p.releases != 5 {
		t.Errorf("%d requests and %d releases, want 5 each", p.requests, p.releases)
	}
	if want := slices.Repeat([]string{"acme/one"}, 5); !slices.Equal(p.repositories, want) || strings.Count(errs.String(), "the pod has the pool's default image") != 1 {
		t.Errorf("asked for %v, said:\n%s", p.repositories, errs.String())
	}
	// each event is in the file as it happens: before the 2nd request the 1st waiting, running, dropped and failed start
	if want := []int{1, 5, 9, 13, 17}; !slices.Equal(p.seen, want) {
		t.Errorf("progress lines in the file at each request: %v, want %v", p.seen, want)
	}
	data, err := os.ReadFile(report)
	if err != nil {
		t.Fatal(err)
	}
	var rep lease.Report
	if err := json.Unmarshal(data, &rep); err != nil || rep.End != lease.EndNoPod || len(rep.FailedStarts) != 5 || len(rep.Pods) != 5 {
		t.Fatalf("report %s (%v)", data, err)
	}
	lines, _ := os.ReadFile(progress)
	for name, text := range map[string]string{"the output": out.String(), "the errors": errs.String(), "the report": string(data), "the progress": string(lines)} {
		if strings.Contains(text, testLeaseID) {
			t.Errorf("%s shows the lease id", name)
		}
	}
}

// Claim: a lease with no COMMAND, no cap or a ready time outside 30 s to 15 min is a wrong command line (exit 2), and
// nothing is asked of the pool.
func TestALeaseWithMissingOrOutOfRangeSettingsIsAUsageError(t *testing.T) {
	p := &busyPool{}
	old := leasePool
	leasePool = func(pool.Config, string) (lease.Pool, func(), error) { return p, func() {}, nil }
	t.Cleanup(func() { leasePool = old })
	config, key, report, _ := leaseFiles(t)
	base := []string{"lease", "--config", config, "--plan", "p", "--branch", "b", "--for", "PR-1", "--key-file", key, "--report", report}
	for name, extra := range map[string][]string{
		"no command": {"--cap", "1h"},
		"no cap":     {"--", "true"},
		"ready low":  {"--cap", "1h", "--ready", "10s", "--", "true"},
		"ready high": {"--cap", "1h", "--ready", "20m", "--", "true"},
	} {
		var out, errs bytes.Buffer
		if code := run(append(append([]string{}, base...), extra...), &out, &errs); code != 2 {
			t.Errorf("%s: exit %d: %s", name, code, errs.String())
		}
	}
	if p.requests != 0 {
		t.Errorf("the pool was asked %d times", p.requests)
	}
}

// Claim: a lease's own failure (the pool cannot be reached) is exit 6, apart from COMMAND's failure (1), and leaves a
// report that says so.
func TestALeaseThatCannotReachThePoolExitsSixWithAReport(t *testing.T) {
	oldPool, oldReader := leasePool, leaseReader
	leasePool = func(pool.Config, string) (lease.Pool, func(), error) {
		return nil, nil, errors.New("connection refused")
	}
	leaseReader = func([]byte, string, time.Duration) (lease.Reader, error) { return nil, nil }
	t.Cleanup(func() { leasePool, leaseReader = oldPool, oldReader })
	config, key, report, _ := leaseFiles(t)
	var out, errs bytes.Buffer
	code := run([]string{"lease", "--config", config, "--plan", "p", "--branch", "b", "--for", "PR-1", "--cap", "1h",
		"--key-file", key, "--report", report, "--", "true"}, &out, &errs)
	if code != lease.ExitLeaseFailed || !strings.Contains(errs.String(), "connection refused") {
		t.Fatalf("exit %d: %s", code, errs.String())
	}
	data, err := os.ReadFile(report)
	var rep lease.Report
	if err != nil || json.Unmarshal(data, &rep) != nil || rep.End != lease.EndError || !strings.Contains(rep.Reason, "connection refused") {
		t.Fatalf("report %s (%v)", data, err)
	}
}

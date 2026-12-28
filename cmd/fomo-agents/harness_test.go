package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/agentpkg/agentpkgtest"
)

// The test binary plays two parts in the real-process tests of `run`: the tool (env toolRole, first argument run) and
// the harness the tool starts (any other start while fakeOut is set). The harness records its process id and
// arguments in the file fakeOut names, then exits with the status in fakeExit; with fakeWaitInterrupt it first says
// ready on stdout and waits for an interrupt (Windows: Ctrl-Break), which it records and answers with status 7.
const (
	toolRole          = "FOMO_AGENTS_TEST_TOOL"
	fakeOut           = "FOMO_AGENTS_FAKE_OUT"
	fakeExit          = "FOMO_AGENTS_FAKE_EXIT"
	fakeWaitInterrupt = "FOMO_AGENTS_FAKE_WAIT_INTERRUPT"
	holdRole          = "FOMO_AGENTS_TEST_HOLD" // a program that says ready and runs until its standard input closes
)

type fakeRecord struct {
	Pid         int
	Args        []string
	Interrupted bool
}

func TestMain(m *testing.M) {
	switch {
	case os.Getenv(holdRole) == "1":
		fmt.Println("ready")
		io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	case os.Getenv(toolRole) == "1" && len(os.Args) > 1 && os.Args[1] == "run":
		e := environment()
		e.hostFiles = nil // the machine that runs the tests may be a Factory host; the test's project is not on one
		os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, e))
	case os.Getenv(fakeOut) != "":
		os.Exit(fakeHarness())
	}
	os.Exit(m.Run())
}

func fakeHarness() int {
	rec := fakeRecord{Pid: os.Getpid(), Args: os.Args[1:]}
	code, _ := strconv.Atoi(os.Getenv(fakeExit))
	if os.Getenv(fakeWaitInterrupt) == "1" {
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, os.Interrupt)
		fmt.Println("ready")
		<-sig
		rec.Interrupted, code = true, 7
	}
	data, _ := json.Marshal(rec)
	if os.WriteFile(os.Getenv(fakeOut), data, 0o644) != nil {
		return 99
	}
	return code
}

// realRun is a `run` in a separate process: the test binary as the tool, in a project that has its .fomo placed, with
// the harness's record going to the returned file. The environment adds to the machine's.
type realRun struct {
	cmd *exec.Cmd
	out string
}

func (s setup) realRun(t *testing.T, harness string, env []string, args ...string) realRun {
	t.Helper()
	if _, errs, code := s.run("install"); code != 0 {
		t.Fatalf("placing .fomo: exit %d\n%s", code, errs)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "harness.json")
	own := []string{"run", harness, "--repo", s.repo, "--cache", s.e.cache}
	cmd := exec.Command(self, append(own, args...)...)
	cmd.Dir = s.project
	cmd.Env = append(os.Environ(), append([]string{toolRole + "=1", fakeOut + "=" + out}, env...)...)
	return realRun{cmd, out}
}

func (r realRun) record(t *testing.T) fakeRecord {
	t.Helper()
	data, err := os.ReadFile(r.out)
	if err != nil {
		t.Fatalf("the harness left no record: %v", err)
	}
	var rec fakeRecord
	if err := json.Unmarshal(data, &rec); err != nil {
		t.Fatal(err)
	}
	return rec
}

// exitCode waits for a started command and returns its exit status.
func exitCode(t *testing.T, cmd *exec.Cmd) int {
	t.Helper()
	err := cmd.Wait()
	if err == nil {
		return 0
	}
	if exit, ok := err.(*exec.ExitError); ok {
		return exit.ExitCode()
	}
	t.Fatal(err)
	return -1
}

func placedProject(t *testing.T, factory string) setup {
	t.Helper()
	s := newSetup(t, factory, agentpkgtest.Commit{Tag: "v1.0.0", Files: release(nil)})
	gitProject(t, s)
	return s
}

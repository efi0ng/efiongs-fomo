package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/landing"
)

func noEnv(string) string { return "" }

// A job with no folder or no target, and a command nobody has, is a wrong command line (2) and writes nothing.
func TestAJobWithNoFolderOrAnUnknownCommandIsAUsageError(t *testing.T) {
	box := []string{"--box-jobs", "jobs.toml", "--factory", t.TempDir(), "--request-v=1"}
	for _, args := range [][]string{append([]string{"test", "--target", "main"}, box...), append([]string{"suite", "--dir", t.TempDir()}, box...), {"nonsense"}, {}} {
		var out, errs bytes.Buffer
		if code := run(args, &out, &errs, noEnv); code != landing.ExitUsage || out.Len() != 0 || errs.Len() == 0 {
			t.Errorf("%v: exit %d, out %q, errors %q", args, code, out.String(), errs.String())
		}
	}
}

// test, suite and a scheduled check run on a product box only: a command line without --box-jobs and --factory, or one
// that would have run beside the daemon, is a wrong one (2), runs nothing and writes nothing.
func TestAJobWithoutTheProductBoxsOptionsRunsNothing(t *testing.T) {
	dir := t.TempDir()
	request := `{"job":"j1","try":1,"head":"` + strings.Repeat("a", 40) + `","base":"` + strings.Repeat("b", 40) + `","branch":"feat","pr":3,"plan":"p","target":"main","accept_flaky":false}`
	if err := os.WriteFile(filepath.Join(dir, landing.RequestName), []byte(request), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"test", "--dir", dir, "--target", "main"},
		{"suite", "--dir", dir, "--target", "main"},
		{"suite", "--dir", dir, "--target", "main", "--box-jobs", "jobs.toml", "--request-v=1"},
		{"test", "--dir", dir, "--target", "main", "--factory", dir, "--request-v=1"},
		{"scheduled-check", "downloads", "--dir", dir},
		{"run", "--dir", dir, "--target", "main", "--suite"},
	} {
		var out, errs bytes.Buffer
		if code := run(args, &out, &errs, noEnv); code != landing.ExitUsage || out.Len() != 0 || errs.Len() == 0 {
			t.Errorf("%v: exit %d, out %q, errors %q", args, code, out.String(), errs.String())
		}
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Fatalf("the folder was written to: %v", entries)
	}
}

func TestTheVersionNamesTheSuiteRelease(t *testing.T) {
	var out bytes.Buffer
	if code := run([]string{"--version"}, &out, &out, noEnv); code != 0 || !strings.HasPrefix(out.String(), "landing v") || !strings.Contains(out.String(), "(efiongs-fomo ") {
		t.Fatalf("exit %d: %q", code, out.String())
	}
}

// The whole-suite job's answer: its folder is cleared, and job.json says when it started and either the head, the exit
// status and the result, or why nothing ran.
func TestTheSuiteAnswerHoldsTheResultOrTheReasonNothingRan(t *testing.T) {
	dir := t.TempDir()
	stale := filepath.Join(dir, suiteFolder, "old.txt")
	if err := os.MkdirAll(filepath.Dir(stale), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stale, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	started := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	read := func() map[string]any {
		var done map[string]any
		data, err := os.ReadFile(filepath.Join(dir, suiteFolder, "job.json"))
		if err != nil || json.Unmarshal(data, &done) != nil {
			t.Fatalf("job.json: %v", err)
		}
		return done
	}
	d := landing.NewDocument(landing.SuitePlan, "main", "main", true, true, true, "2026-12-18T10:00:00Z")
	d.Finish("stopped", "the clone failed")
	if err := writeSuiteAnswer(dir, "", d, started); err != nil {
		t.Fatal(err)
	}
	if done := read(); done["not_started"] != "the clone failed" || done["result"] != nil || done["started"] != "2026-12-18T10:00:00.000000+00:00" {
		t.Fatalf("%v", done)
	}
	if _, err := os.Stat(stale); err == nil {
		t.Fatal("the earlier run's file was kept")
	}
	run, head := "20261218-100000-scheduled-aaaaaaa", strings.Repeat("a", 40)
	d.RunID, d.BranchHead = &run, &head
	d.Finish("suite_red", "NOT landed")
	if err := writeSuiteAnswer(dir, "", d, started); err != nil {
		t.Fatal(err)
	}
	done := read()
	result, _ := done["result"].(map[string]any)
	if done["head"] != head || done["code"] != float64(10) || result["outcome"] != "suite_red" || done["not_started"] != nil {
		t.Fatalf("%v", done)
	}
	if _, err := os.Stat(filepath.Join(dir, suiteFolder, "result.json")); err != nil {
		t.Fatal(err)
	}
}

// A suite answer the daemon will not find is no counted run: the job does not end as a green one.
func TestAResultThatCannotBeWrittenIsNotAGreenEnd(t *testing.T) {
	d := landing.NewDocument("p", "feat", "main", false, false, false, "2026-12-18T10:00:00Z")
	d.Finish("tested", "tested")
	var out, errs bytes.Buffer
	taken := filepath.Join(t.TempDir(), "a-file") // no folder can be made in it
	if err := os.WriteFile(taken, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	code := finishSuite(options{dir: taken}, d, time.Now(), &out, &errs)
	if code != landing.ExitStopped || !strings.Contains(errs.String(), "could not be written") || !strings.HasPrefix(out.String(), landing.ResultPrefix) {
		t.Fatalf("exit %d, out %q, errors %q", code, out.String(), errs.String())
	}
}

// `landing daemon` with a wrong command line is a usage error; check of a folder with no daemon file says so, exits 1
// and writes nothing.
func TestTheDaemonCommandRefusesAWrongCommandLineAndCheckOfAnEmptyFolderWritesNothing(t *testing.T) {
	for _, args := range [][]string{{"daemon"}, {"daemon", "start"}, {"daemon", "run"}, {"daemon", "run", "--file", "f", "--interval", "0"}, {"daemon", "check", "extra"}} {
		var out, errs bytes.Buffer
		if code := run(args, &out, &errs, noEnv); code != landing.ExitUsage || out.Len() != 0 {
			t.Errorf("%v: exit %d, out %q", args, code, out.String())
		}
	}
	dir := t.TempDir()
	var out, errs bytes.Buffer
	if code := run([]string{"daemon", "check", "--dir", dir}, &out, &errs, noEnv); code != 1 || !strings.Contains(out.String(), "holds no daemon file") {
		t.Fatalf("exit %d, out %q", code, out.String())
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("check wrote %v", entries)
	}
}

func TestTestAndSuiteTakeTheLogPlaceAsAnOptionThatDefaultsToTheRoot(t *testing.T) {
	for _, command := range []string{"test", "suite"} {
		box := []string{"--dir", "d", "--target", "main", "--box-jobs", "j", "--factory", "f"}
		o, err := parse(command, box, &bytes.Buffer{}, noEnv)
		if err != nil || o.logPrefix != "." {
			t.Errorf("%s: %q %v", command, o.logPrefix, err)
		}
		if o, err = parse(command, append(box, "--log-prefix", "proj"), &bytes.Buffer{}, noEnv); err != nil || o.logPrefix != "proj" {
			t.Errorf("%s: %q %v", command, o.logPrefix, err)
		}
	}
}

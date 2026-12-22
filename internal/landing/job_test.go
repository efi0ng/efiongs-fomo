package landing

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/lease"
)

const (
	headSHA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	baseSHA = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	mergeID = "cccccccccccccccccccccccccccccccccccccccc"
)

// Every key the job's result has always had; a daemon, the comment on the pull request and the scheduler read them.
var documentKeys = []string{"outcome", "exit_status", "message", "plan", "branch", "target", "kind", "accept_flaky", "verify_only", "scheduled",
	"started_utc", "run_id", "branch_head", "commit", "tree", "base", "cost_usd", "slow_tests_filed", "measures", "cause", "static_findings",
	"rerun_rc", "rerun_s", "pod", "result_read", "fitness", "unfit_stop", "scope", "selected_tests", "scope_uncovered", "scope_note", "ci_logs",
	"failed_tests", "flaky_accepted", "flaky_expired", "rerun_passed", "rerun_failed", "failed_starts", "pods"}

// recordStore is ci-logs: it keeps what a folder put there held, by key.
type recordStore struct {
	Store
	files map[string]string
	fail  error
}

func (f *recordStore) PutDir(_ context.Context, prefix, folder string) error {
	if f.fail != nil {
		return f.fail
	}
	entries, err := os.ReadDir(folder)
	if err != nil {
		return err
	}
	for _, e := range entries {
		data, _ := os.ReadFile(filepath.Join(folder, e.Name()))
		f.files[prefix+"/"+e.Name()] = string(data)
	}
	return nil
}

// harness is a run with no git, no pod and no program of the project's: Prepare and Rent answer what a case says.
type harness struct {
	t        *testing.T
	said     []string
	store    *recordStore
	ran      [][]string // the project's commands that were run
	afterRC  int
	prepared Prepared
	prepErr  error
	leased   Leased
	rentErr  error
	results  string // the pod's results folder when a case fills one; else an empty one
	job      Job
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{t: t, store: &recordStore{files: map[string]string{}}}
	env := Env{Settings: Settings{Limits: Limits{Command: 5}, AfterPass: []string{"after-pass"}}, Release: t.TempDir(), Dir: t.TempDir(),
		Environ: []string{"PATH=x"}, Say: func(line string) { h.said = append(h.said, line) },
		Run: func(_ context.Context, c Command) Result {
			h.ran = append(h.ran, c.Argv)
			return Result{Code: h.afterRC}
		}}
	h.prepared = Prepared{Request: Request{Job: "j1", Plan: "plan-x", Branch: "feat", Target: "main", Head: headSHA, Base: baseSHA}, Work: t.TempDir(),
		Head: headSHA, Base: baseSHA, Merge: mergeID, Scope: Scope{Key: Full, Static: true}}
	h.job = Job{Env: env, Store: h.store, Now: func() time.Time { return time.Date(2026, 12, 18, 10, 30, 0, 0, time.UTC) },
		Prepare:      func(context.Context, Request) (Prepared, error) { return h.prepared, h.prepErr },
		PrepareSuite: func(context.Context, string) (Prepared, error) { return h.prepared, h.prepErr },
		Rent: func(context.Context, Prepared, Rental) (Leased, error) {
			h.leased.Close = func() {}
			h.leased.Results = orElseText(h.results, t.TempDir())
			return h.leased, h.rentErr
		}}
	return h
}

// podSays is the pod's end: its exit status and its result.json as written.
func (h *harness) podSays(code int, result any) {
	raw, _ := json.Marshal(result)
	h.leased = Leased{Report: lease.Report{TotalUSD: 0.1234, Pods: []lease.PodReport{{Name: "pod-1", Provider: "prov", Ended: "done"}}},
		Outcome: Outcome{Code: &code, Result: raw, Fitness: json.RawMessage(`{"free":16}`)}}
}

func (h *harness) test() (Document, map[string]json.RawMessage) {
	h.t.Helper()
	return decoded(h.t, h.job.Test(context.Background(), h.prepared.Request))
}

func decoded(t *testing.T, d Document) (Document, map[string]json.RawMessage) {
	t.Helper()
	var keys map[string]json.RawMessage
	if err := json.Unmarshal([]byte(strings.TrimPrefix(d.Line(), ResultPrefix)), &keys); err != nil {
		t.Fatalf("the result line is not JSON: %v", err)
	}
	return d, keys
}

// passResult is what a pod writes for a pass of the pinned commits; a case changes it.
func passResult(change map[string]any) map[string]any {
	r := map[string]any{"outcome": "tested", "suite_rc": 0, "static_rc": 0, "gate_rc": 0, "commit": mergeID, "tree": mergeID,
		"branch_head": headSHA, "base": baseSHA, "failed_tests": []string{}}
	for k, v := range change {
		if v == nil {
			delete(r, k)
			continue
		}
		r[k] = v
	}
	return r
}

// Claims 1, 2 and 6, which must catch a red change merging: a result counts only with the same exit status, the pinned
// commits and figures that fit; one that does not stays red and is no verdict, and green never stands on it.
func TestAResultCountsOnlyWithItsExitStatusItsPinsAndFittingFigures(t *testing.T) {
	flaky := map[string]any{"suite_rc": 1, "failed_tests": []string{"t::a"}, "rerun_passed": []string{"t::a"}, "rerun_rc": 0}
	cases := []struct {
		name    string
		code    *int
		result  any
		scope   string
		outcome string
		read    bool
		exit    int
	}{
		{"a pass", ip(18), passResult(nil), Full, "tested", true, 0},
		{"a pass read after a lost connection", nil, passResult(nil), Full, "tested", true, 0},
		{"a pass whose only failure passed its rerun", ip(18), passResult(flaky), Full, "tested", true, 0},
		{"the exit status says tested, the result a red suite", ip(18), passResult(map[string]any{"outcome": "suite_red", "suite_rc": 1}), Full, "result_unreadable", false, 1},
		{"a pass of another head", ip(18), passResult(map[string]any{"branch_head": baseSHA}), Full, "result_unreadable", false, 1},
		{"a pass on another base", ip(18), passResult(map[string]any{"base": headSHA}), Full, "result_unreadable", false, 1},
		{"a pass with a failing suite no rerun excuses", ip(18), passResult(map[string]any{"suite_rc": 1, "failed_tests": []string{"t::a"}}), Full, "result_unreadable", false, 1},
		{"a pass with no tree", ip(18), passResult(map[string]any{"tree": nil}), Full, "result_unreadable", false, 1},
		{"a pass that skipped the static checks of a static-only retest", ip(18), passResult(map[string]any{"static_rc": -1}), StaticOnly, "result_unreadable", true, 1},
		{"a pass whose suite_rc is a string", ip(18), passResult(map[string]any{"suite_rc": "0"}), Full, "result_unreadable", false, 1},
		{"a pass with no result", ip(18), nil, Full, "result_unreadable", false, 1},
		{"a pass with an unreadable result", ip(18), Unreadable, Full, "result_unreadable", false, 1},
		{"a pod that says it landed", ip(0), passResult(map[string]any{"outcome": "landed"}), Full, "result_unreadable", true, 1},
		{"a red suite that counts", ip(10), passResult(map[string]any{"outcome": "suite_red", "suite_rc": 1, "failed_tests": []string{"t::a"}, "tree": nil}), Full, "suite_red", true, 10},
		{"a red suite of another head stays red and is no verdict", ip(10), passResult(map[string]any{"outcome": "suite_red", "suite_rc": 1, "failed_tests": []string{"t::a"}, "branch_head": baseSHA}), Full, "suite_red", false, 10},
		{"a red exit with no result stays red", ip(13), nil, Full, "static_red", false, 13},
		{"an exit status nobody knows is a failed setup", ip(99), nil, Full, "setup_failed", false, 20},
		{"no exit status and no result", nil, nil, Full, "setup_failed", false, 20},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t)
			h.prepared.Scope = Scope{Key: c.scope, Static: true}
			h.podSays(0, c.result)
			h.leased.Outcome.Code = c.code
			doc, keys := h.test()
			if doc.Outcome != c.outcome || doc.ExitStatus != c.exit {
				t.Fatalf("outcome %q exit %d, want %q %d (%s)", doc.Outcome, doc.ExitStatus, c.outcome, c.exit, doc.Message)
			}
			if got := string(keys["result_read"]); got != map[bool]string{true: "true", false: "false"}[c.read] {
				t.Fatalf("result_read %s, want %v", got, c.read)
			}
			if doc.Outcome == "tested" && len(doc.Tree) == 0 {
				t.Fatal("a counted pass has no tree")
			}
		})
	}
}

func ip(n int) *int { return &n }

// Claim 3: a failed suite is excused only when every failure passed its rerun or is accepted, the rerun ended as a rerun of tests
// does and some test excuses it.
func TestAFailedSuiteIsExcusedOnlyWhenEveryFailurePassedItsRerunOrIsAccepted(t *testing.T) {
	cases := []struct {
		name   string
		change map[string]any
		excuse bool
	}{
		{"every failure passed its rerun", map[string]any{"failed_tests": []string{"a", "b"}, "rerun_passed": []string{"a", "b"}, "rerun_rc": 0}, true},
		{"every failure is accepted", map[string]any{"failed_tests": []string{"a"}, "flaky_accepted": []string{"a"}}, true},
		{"one failure passed, one is accepted", map[string]any{"failed_tests": []string{"a", "b"}, "rerun_passed": []string{"a"}, "flaky_accepted": []string{"b"}, "rerun_rc": 0}, true},
		{"the rerun failed on an accepted test only", map[string]any{"failed_tests": []string{"a", "b"}, "rerun_passed": []string{"a"}, "rerun_failed": []string{"b"}, "flaky_accepted": []string{"b"}, "rerun_rc": 1}, true},
		{"a failure is left", map[string]any{"failed_tests": []string{"a", "b"}, "rerun_passed": []string{"a"}, "rerun_rc": 0}, false},
		{"the rerun failed again on a test not accepted", map[string]any{"failed_tests": []string{"a"}, "rerun_passed": []string{"x"}, "rerun_failed": []string{"a"}, "rerun_rc": 1}, false},
		{"the rerun crashed", map[string]any{"failed_tests": []string{"a"}, "rerun_passed": []string{"a"}, "rerun_rc": 3}, false},
		{"the rerun failed and names nothing", map[string]any{"failed_tests": []string{"a"}, "rerun_passed": []string{"a"}, "rerun_rc": 1}, false},
		{"no failed test is named", map[string]any{"failed_tests": []string{}}, false},
		{"rerun results with no rerun status", map[string]any{"failed_tests": []string{"a"}, "rerun_passed": []string{"a"}}, false},
	}
	pins := Pins{Head: headSHA, Target: baseSHA}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			raw, _ := json.Marshal(passResult(mergeMaps(map[string]any{"suite_rc": 1}, c.change)))
			problem := Uncounted("tested", raw, pins)
			if excused := problem == ""; excused != c.excuse {
				t.Fatalf("excused %v, want %v (%s)", excused, c.excuse, problem)
			}
		})
	}
}

func mergeMaps(a, b map[string]any) map[string]any {
	for k, v := range b {
		a[k] = v
	}
	return a
}

// Claim 4: a malformed reporting field is left out, said once, and changes no verdict.
func TestAMalformedReportingFieldIsLeftOutSaidOnceAndChangesNoVerdict(t *testing.T) {
	h := newHarness(t)
	h.podSays(18, passResult(map[string]any{"rerun_s": "slow", "flaky_expired": []any{"x"}, "cpu": "many", "workers": 4}))
	doc, keys := h.test()
	if doc.Outcome != "tested" || doc.ExitStatus != 0 || string(keys["result_read"]) != "true" {
		t.Fatalf("the verdict changed: %s %d %s", doc.Outcome, doc.ExitStatus, keys["result_read"])
	}
	if doc.RerunS != nil || string(keys["flaky_expired"]) != "[]" {
		t.Fatalf("a malformed field was reported: %v %s", doc.RerunS, keys["flaky_expired"])
	}
	for _, name := range []string{"rerun_s", "flaky_expired"} {
		notes := 0
		for _, line := range h.said {
			if strings.Contains(line, "malformed "+name) {
				notes++
			}
		}
		if notes != 1 {
			t.Fatalf("%s was said %d times: %q", name, notes, h.said)
		}
	}
	if string(doc.Pod) != `{"workers":4}` {
		t.Fatalf("the good part of the reading is lost: %v", doc.Pod)
	}
}

// Claims 5 and 6, which must catch a daemon that rejects every result: each way a run can end gives the document with
// every key, the exit status the pod's script has always given and a record in the folder of its kind, also when it stops;
// a run that stopped before it had a run id leaves none.
func TestEveryOutcomeGivesItsDocumentExitStatusAndRecord(t *testing.T) {
	red := func(outcome string, change map[string]any) map[string]any {
		return passResult(mergeMaps(map[string]any{"outcome": outcome, "tree": nil}, change))
	}
	cases := []struct {
		name     string
		suite    bool
		code     int
		result   any
		rentErr  error
		prepErr  error
		outcome  string
		exit     int
		recordAt string // under the run id: the key of the record, "" for none
	}{
		{"tested", false, 18, passResult(nil), nil, nil, "tested", 0, "jobs/%s.json"},
		{"verified suite", true, 17, passResult(map[string]any{"outcome": "verified", "tree": nil, "branch_head": headSHA, "base": headSHA, "commit": headSHA}), nil, nil, "verified", 0, "scheduled/%s/job.json"},
		{"suite_red", false, 10, red("suite_red", map[string]any{"suite_rc": 1, "failed_tests": []string{"t::a"}}), nil, nil, "suite_red", 10, "jobs/%s.json"},
		{"gate_red", false, 11, red("gate_red", map[string]any{"gate_rc": 1}), nil, nil, "gate_red", 11, "jobs/%s.json"},
		{"static_red", false, 13, red("static_red", map[string]any{"static_rc": 1, "suite_rc": nil}), nil, nil, "static_red", 13, "jobs/%s.json"},
		{"master_moved", false, 12, red("master_moved", nil), nil, nil, "master_moved", 12, "jobs/%s.json"},
		{"git_failed", false, 14, nil, nil, nil, "git_failed", 14, "jobs/%s.json"},
		{"head_moved", false, 16, nil, nil, nil, "head_moved", 16, "jobs/%s.json"},
		{"setup_failed", false, 20, nil, nil, nil, "setup_failed", 20, "jobs/%s.json"},
		{"no pod", false, 0, nil, &Stopped{Outcome: "stopped", Reason: "No pod was leased: none fit."}, nil, "stopped", 1, "jobs/%s.json"},
		{"no pod for a suite", true, 0, nil, &Stopped{Outcome: "stopped", Reason: "No pod was leased: none fit."}, nil, "stopped", 1, "scheduled/%s/job.json"},
		{"merge conflict", false, 0, nil, nil, &Stopped{Outcome: "merge_conflict", Reason: "a.txt conflicts"}, "merge_conflict", 15, ""},
		{"stopped before the pod", false, 0, nil, nil, &Stopped{Outcome: "stopped", Reason: "the clone failed"}, "stopped", 1, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t)
			h.prepErr, h.rentErr = c.prepErr, c.rentErr
			if c.suite {
				h.prepared.Request = Request{Target: "main", Branch: "main", Head: headSHA, Base: headSHA}
				h.prepared.Base = headSHA
			}
			if c.result != nil || c.code != 0 {
				h.podSays(c.code, c.result)
			}
			if c.rentErr != nil {
				h.leased = Leased{Report: lease.Report{End: lease.EndNoPod, TotalUSD: 0.02, FailedStarts: []lease.FailedStart{{Provider: "prov", Why: "unfit"}}}}
			}
			var doc Document
			var keys map[string]json.RawMessage
			if c.suite {
				doc, keys = decoded(t, h.job.Suite(context.Background(), "main", true))
			} else {
				doc, keys = h.test()
			}
			if doc.Outcome != c.outcome || doc.ExitStatus != c.exit {
				t.Fatalf("outcome %q exit %d, want %q %d (%s)", doc.Outcome, doc.ExitStatus, c.outcome, c.exit, doc.Message)
			}
			for _, key := range documentKeys {
				if _, has := keys[key]; !has {
					t.Fatalf("the result has no %q", key)
				}
			}
			if len(keys) != len(documentKeys) {
				t.Fatalf("the result has %d keys, today's has %d", len(keys), len(documentKeys))
			}
			if c.recordAt == "" {
				if len(h.store.files) != 0 || doc.RunID != nil {
					t.Fatalf("a run with no run id left a record: %v", h.store.files)
				}
				return
			}
			if doc.RunID == nil || !strings.HasSuffix(*doc.RunID, "-"+doc.Plan+"-aaaaaaa") || !strings.HasPrefix(*doc.RunID, "20261218-103000") {
				t.Fatalf("run id %v", doc.RunID)
			}
			saved, has := h.store.files[strings.Replace(c.recordAt, "%s", *doc.RunID, 1)]
			if !has || len(h.store.files) != 1 {
				t.Fatalf("no record at %s: %v", c.recordAt, h.store.files)
			}
			var onFile, last map[string]any
			if json.Unmarshal([]byte(saved), &onFile) != nil || json.Unmarshal([]byte(strings.TrimPrefix(doc.Line(), ResultPrefix)), &last) != nil || onFile["outcome"] != last["outcome"] ||
				onFile["exit_status"] != last["exit_status"] {
				t.Fatalf("the record is not the printed result:\n%s\n%s", saved, doc.Line())
			}
			if c.rentErr != nil && (doc.CostUSD == nil || *doc.CostUSD != 0.02 || len(doc.FailedStarts) != 1 || string(keys["unfit_stop"]) != "true") {
				t.Fatalf("a stop lost the lease's report: %v %v %s", doc.CostUSD, doc.FailedStarts, keys["unfit_stop"])
			}
			if strings.Contains(doc.Line(), "\n") || !strings.HasPrefix(doc.Line(), "result: {") {
				t.Fatalf("the result line is not one line: %q", doc.Line())
			}
		})
	}
}

// A failed save is one line and changes nothing of the outcome or the exit status.
func TestAFailedSaveIsOneLineAndChangesNoOutcome(t *testing.T) {
	h := newHarness(t)
	h.store.fail = errors.New("no program")
	h.podSays(18, passResult(nil))
	doc, _ := h.test()
	if doc.Outcome != "tested" || doc.ExitStatus != 0 {
		t.Fatalf("the failed save changed the outcome: %s %d", doc.Outcome, doc.ExitStatus)
	}
	saves := 0
	for _, line := range h.said {
		if strings.Contains(line, "job record could not be written") {
			saves++
		}
	}
	if saves != 1 {
		t.Fatalf("said %d times: %q", saves, h.said)
	}
}

// Claim 7: after_pass runs after a test the pod passed and only reports: its failure changes no verdict.
func TestAfterPassRunsOnlyAfterTestedAndItsFailureChangesNothing(t *testing.T) {
	cases := []struct {
		name    string
		code    int
		result  any
		afterRC int
		ran     int
		filed   string // slow_tests_filed
		outcome string
	}{
		{"after a pass", 18, passResult(nil), 0, 1, "true", "tested"},
		{"after a pass whose after_pass fails", 18, passResult(nil), 1, 1, "false", "tested"},
		{"after a red suite", 10, passResult(map[string]any{"outcome": "suite_red", "suite_rc": 1, "failed_tests": []string{"a"}, "tree": nil}), 0, 0, "null", "suite_red"},
		{"after a result that does not count", 18, passResult(map[string]any{"branch_head": baseSHA}), 0, 0, "null", "result_unreadable"},
		{"after a setup that failed", 20, nil, 0, 0, "null", "setup_failed"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t)
			h.afterRC = c.afterRC
			h.podSays(c.code, c.result)
			doc, keys := h.test()
			if len(h.ran) != c.ran || string(keys["slow_tests_filed"]) != c.filed || doc.Outcome != c.outcome {
				t.Fatalf("after_pass ran %d times, slow_tests_filed %s, outcome %s; want %d %s %s", len(h.ran), keys["slow_tests_filed"], doc.Outcome, c.ran, c.filed, c.outcome)
			}
			if c.outcome == "tested" && doc.ExitStatus != 0 {
				t.Fatalf("after_pass changed the exit status to %d", doc.ExitStatus)
			}
		})
	}
	t.Run("a change that needs no tests rents no pod and runs no after_pass", func(t *testing.T) {
		h := newHarness(t)
		h.prepared.Scope = Scope{Key: None, Note: CardsOnly}
		h.job.Rent = func(context.Context, Prepared, Rental) (Leased, error) {
			t.Fatal("a pod was rented")
			return Leased{}, nil
		}
		doc, keys := h.test()
		if doc.Outcome != "tested" || doc.ExitStatus != 0 || len(h.ran) != 0 || string(keys["result_read"]) != "true" || string(keys["tree"]) != "null" ||
			string(doc.Base) != `"`+baseSHA+`"` || string(keys["scope"]) != `"none"` {
			t.Fatalf("%s %d ran %d %s", doc.Outcome, doc.ExitStatus, len(h.ran), doc.Line())
		}
	})
}

// A verify-only run is no pull request's test: a pod's "tested" there is no green.
func TestAWholeSuiteRunNeverEndsTested(t *testing.T) {
	h := newHarness(t)
	h.prepared.Request = Request{Target: "main", Branch: "main", Head: headSHA, Base: headSHA}
	h.prepared.Base = headSHA
	h.podSays(18, passResult(map[string]any{"base": headSHA, "commit": headSHA}))
	doc, _ := decoded(t, h.job.Suite(context.Background(), "main", false))
	if doc.Outcome != "result_unreadable" || doc.ExitStatus != 1 || !doc.VerifyOnly || doc.Scheduled || doc.Plan != SuitePlan || !doc.AcceptFlaky {
		t.Fatalf("%s %d %+v", doc.Outcome, doc.ExitStatus, doc)
	}
}

// The tables the old job's readers rely on keep their statuses, including the ones nothing produces any more.
func TestExitStatusesAreTheOldJobs(t *testing.T) {
	want := map[string]int{"tested": 0, "verified": 0, "landed": 0, "suite_red": 10, "gate_red": 11, "master_moved": 12, "static_red": 13, "git_failed": 14,
		"merge_conflict": 15, "head_moved": 16, "setup_failed": 20, "stopped": 1, "result_unreadable": 1, "unconfirmed": 1, "unknown": 1}
	for outcome, code := range want {
		if got := ExitStatus(outcome); got != code {
			t.Errorf("%s exits %d, not %d", outcome, got, code)
		}
	}
	if ExitSlowTestsNotFiled != 30 || ExitCodes["verified"] != 17 || ExitCodes["tested"] != 18 {
		t.Fatal("the pod's tables moved")
	}
}

// A project's whole-suite artifacts go under its place in the log store, as the job's own record does.
func TestASuiteRunsPodArtifactsGoUnderTheProjectsLogPrefix(t *testing.T) {
	j := NewJob(Env{Say: func(string) {}}, Rental{}, nil)
	j.LogPrefix = "widgets"
	j.Now = func() time.Time { return time.Date(2026, 12, 19, 3, 0, 0, 0, time.UTC) }
	var recordPath string
	j.PrepareSuite = func(context.Context, string) (Prepared, error) {
		return Prepared{Head: headSHA, Scope: Scope{Key: Full}}, nil
	}
	j.Rent = func(_ context.Context, p Prepared, r Rental) (Leased, error) {
		recordPath = j.Env.StartEnvironment(p, r, "")["RECORD_PATH"]
		return Leased{}, errors.New("no pod in test")
	}
	j.Suite(context.Background(), "main", true)
	if !strings.HasPrefix(recordPath, "widgets/scheduled/") {
		t.Fatalf("suite artifacts go to %q", recordPath)
	}
}

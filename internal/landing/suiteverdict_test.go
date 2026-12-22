package landing

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/gitfixture"
	"github.com/efi0ng/efiongs-fomo/internal/quality"
)

const today = "2026-12-22"

// logOf is a suite's timing log: the run line's count, the failed tests, the passed ones.
func logOf(failures *int, failed []string, passed ...string) *quality.TimingLog {
	log := &quality.TimingLog{Run: &quality.RunLine{Failures: failures}}
	for _, id := range failed {
		log.Tests = append(log.Tests, quality.TestRecord{ID: id, Outcome: quality.TestFailed})
	}
	for _, id := range passed {
		log.Tests = append(log.Tests, quality.TestRecord{ID: id, Outcome: quality.TestPassed})
	}
	return log
}

func entry(test, date string) quality.Flaky {
	return quality.Flaky{Test: test, Reason: "r", ApprovedBy: "owner", Date: date, FollowUp: "f"}
}

// A suite's verdict, over the facts a pod leaves, with what today's pod would have written for the same run. Claim 1
// (no run the pod's own verdict calls red is green here) is each row's last check; claim 4 is the rows with no status.
func TestTheSuiteIsJudgedByTheRuleAndNoRunThePodCallsRedIsGreen(t *testing.T) {
	flakyA := []quality.Flaky{entry("a", "2026-12-10")}
	expiredA := []quality.Flaky{entry("a", "2026-10-01")}
	many := make([]string, 16)
	for i := range many {
		many[i] = fmt.Sprintf("t%d", i)
	}
	// pod: the members today's pod writes for the run (nil: a case today's pod cannot produce).
	cases := []struct {
		name    string
		f       suiteFacts
		green   bool
		expired []expiredEntry
		pod     map[string]any
	}{
		{"a clean run", suiteFacts{SuiteRC: ip(0), Suite: logOf(ip(0), nil, "a")}, true, nil, map[string]any{"suite_rc": 0}},
		{"a run whose only failure is known flaky, with the label", suiteFacts{SuiteRC: ip(1), Suite: logOf(ip(1), []string{"a"}), Flaky: flakyA, Accept: true}, true, nil,
			map[string]any{"suite_rc": 1, "failed_tests": []string{"a"}, "flaky_accepted": []string{"a"}}},
		{"it failed twice and is known flaky, with the label", suiteFacts{SuiteRC: ip(1), Suite: logOf(ip(1), []string{"a"}), RerunRC: ip(1), RerunLogPresent: true,
			Rerun: logOf(ip(1), []string{"a"}), Flaky: flakyA, Accept: true}, true, nil,
			map[string]any{"suite_rc": 1, "failed_tests": []string{"a"}, "flaky_accepted": []string{"a"}, "rerun_failed": []string{"a"}, "rerun_rc": 1}},
		{"a failure passes on its rerun", suiteFacts{SuiteRC: ip(1), Suite: logOf(ip(1), []string{"a"}), RerunRC: ip(0), RerunLogPresent: true, Rerun: logOf(ip(0), nil, "a")}, true, nil,
			map[string]any{"suite_rc": 1, "failed_tests": []string{"a"}, "rerun_passed": []string{"a"}, "rerun_rc": 0}},
		{"an unknown failure", suiteFacts{SuiteRC: ip(1), Suite: logOf(ip(1), []string{"a"}), RerunRC: ip(1), RerunLogPresent: true, Rerun: logOf(ip(1), []string{"a"}), Accept: true}, false, nil,
			map[string]any{"suite_rc": 1, "failed_tests": []string{"a"}, "rerun_failed": []string{"a"}, "rerun_rc": 1}},
		{"a failure the runner counted and the log does not record", suiteFacts{SuiteRC: ip(1), Suite: logOf(ip(2), []string{"a"}), Flaky: flakyA, Accept: true}, false, nil,
			map[string]any{"suite_rc": 1, "failed_tests": []string{"a", "b"}, "flaky_accepted": []string{}}},
		{"a known-flaky failure without the label", suiteFacts{SuiteRC: ip(1), Suite: logOf(ip(1), []string{"a"}), Flaky: flakyA}, false, nil,
			map[string]any{"suite_rc": 1, "failed_tests": []string{"a"}}},
		{"an expired entry", suiteFacts{SuiteRC: ip(1), Suite: logOf(ip(1), []string{"a"}), Flaky: expiredA, Accept: true}, false, []expiredEntry{{"a", "2026-10-29"}},
			map[string]any{"suite_rc": 1, "failed_tests": []string{"a"}}},
		{"status 2 with no record", suiteFacts{SuiteRC: ip(2), Flaky: flakyA, Accept: true}, false, nil,
			map[string]any{"suite_rc": 2, "failed_tests": []string{}}},
		{"a suite stopped by its time limit after one recorded known-flaky failure", suiteFacts{SuiteRC: ip(124), Suite: logOf(ip(1), []string{"a"}), Flaky: flakyA, Accept: true}, false, nil,
			map[string]any{"suite_rc": 124, "failed_tests": []string{"a"}}},
		{"a rerun stopped by its limit with the stuck test recorded passed", suiteFacts{SuiteRC: ip(1), Suite: logOf(ip(1), []string{"a"}), RerunRC: ip(124), RerunLogPresent: true,
			Rerun: logOf(nil, nil, "a")}, false, nil,
			map[string]any{"suite_rc": 1, "failed_tests": []string{"a"}, "rerun_rc": 124}},
		{"16 failures", suiteFacts{SuiteRC: ip(1), Suite: logOf(ip(16), many), Accept: true}, false, nil,
			map[string]any{"suite_rc": 1, "failed_tests": many}},
		{"a failure only the rerun has", suiteFacts{SuiteRC: ip(1), Suite: logOf(ip(1), []string{"a"}), RerunRC: ip(1), RerunLogPresent: true, Rerun: logOf(ip(1), []string{"b"}, "a"), Flaky: flakyA, Accept: true}, false, nil,
			map[string]any{"suite_rc": 1, "failed_tests": []string{"a"}, "rerun_passed": []string{"a"}, "rerun_failed": []string{"b"}, "rerun_rc": 1}},
		{"no status", suiteFacts{Suite: logOf(ip(0), nil, "a")}, false, nil, nil},
		{"a rerun log with no status", suiteFacts{SuiteRC: ip(1), Suite: logOf(ip(1), []string{"a"}), RerunLogPresent: true, Rerun: logOf(ip(0), nil, "a")}, false, nil, nil},
		{"a rerun with status 0 whose log records a failure the suite did not", suiteFacts{SuiteRC: ip(1), Suite: logOf(ip(1), []string{"a"}), RerunRC: ip(0), RerunLogPresent: true,
			Rerun: logOf(ip(1), []string{"b"}, "a"), Flaky: flakyA, Accept: true}, false, nil, nil},
		{"a rerun with status 0 whose log records the test as failed", suiteFacts{SuiteRC: ip(1), Suite: logOf(ip(1), []string{"a"}), RerunRC: ip(0), RerunLogPresent: true,
			Rerun: logOf(ip(1), []string{"a"})}, false, nil, nil},
		{"a rerun that says it passed with no log", suiteFacts{SuiteRC: ip(1), Suite: logOf(ip(1), []string{"a"}), RerunRC: ip(0), RerunLogPresent: false}, false, nil, nil},
		{"the suite's log is missing", suiteFacts{SuiteRC: ip(1), Flaky: flakyA, Accept: true}, false, nil, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			c.f.TestsFailed, c.f.Today = 1, today
			v := judgeSuite(c.f)
			if v.Green != c.green {
				t.Fatalf("green %v, want %v: %+v", v.Green, c.green, v)
			}
			if c.expired != nil && !reflect.DeepEqual(v.Expired, c.expired) {
				t.Fatalf("expired %v, want %v", v.Expired, c.expired)
			}
			if c.pod == nil {
				return
			}
			raw, _ := json.Marshal(passResult(mergeMaps(map[string]any{}, c.pod)))
			podGreen := Uncounted("tested", raw, Pins{Head: headSHA, Target: baseSHA}) == ""
			if v.Green && !podGreen {
				t.Fatalf("today's pod calls this run red and it is green")
			}
			if podGreen != c.green {
				t.Fatalf("today's pod verdict %v differs from the row's %v", podGreen, c.green)
			}
		})
	}
	if got := judgeSuite(suiteFacts{SuiteRC: ip(5), TestsFailed: 5, Suite: logOf(ip(1), []string{"a"}), Flaky: flakyA, Accept: true, Today: today}); !got.Green {
		t.Fatal("the project's own tests-failed status is not the tests-failed status")
	}
}

// Quality settings and a known-flaky list in a real repository, for a landing that reads them at the merged commit.
func projectAt(t *testing.T, flaky string) (release, merge string) {
	t.Helper()
	files := map[string]string{"factory.toml": `linear_team = "TST"
linear_label = "demo"

[quality]
test_dir = "tests"
test_suffix = ".t"
code_suffixes = [".rs"]
test_definition = 'test "'
suite_output = "suite.out"
static_output = "static.out"
failed_test = '^FAIL (\S+)'
test_file = '^([^:]+)::'
error_line = '^! .*$'
static_failed = '^(\S+): failed'
causes_labels = "meta/causes.toml"
known_flaky = "tests/flaky.toml"
merge_titles = ['Land (?P<slug>\S+)']
`, "meta/causes.toml": "", "tests/x.t": "x\n"}
	if flaky != "" {
		files["tests/flaky.toml"] = flaky
	}
	p := gitfixture.New(t, files, nil)
	return p.Main, gitfixture.Git(t, p.Main, "rev-parse", "HEAD")
}

func flakyList(test, date string) string {
	return fmt.Sprintf("[[flaky]]\ntest = %q\nreason = \"r\"\napproved_by = \"owner\"\ndate = %q\nfollow_up = \"f\"\n", test, date)
}

func timingText(failures int, outcomes map[string]string, order ...string) string {
	lines := []string{fmt.Sprintf(`{"type":"run","failures":%d}`, failures)}
	for _, id := range order {
		lines = append(lines, fmt.Sprintf(`{"type":"test","id":%q,"outcome":%q,"setup":0,"call":0.1,"teardown":0}`, id, outcomes[id]))
	}
	return strings.Join(lines, "\n") + "\n"
}

// newPod is a harness whose pod left a results folder in the new way (judged_by) with these files and result members.
func newPod(t *testing.T, flaky string, files map[string]string, code int, result map[string]any) (*harness, Document, map[string]json.RawMessage) {
	t.Helper()
	h := newHarness(t)
	release, merge := projectAt(t, flaky)
	h.job.Env.Release, h.prepared.Work, h.prepared.Merge = release, release, merge
	h.results = t.TempDir()
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(h.results, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	h.podSays(code, passResult(mergeMaps(map[string]any{"judged_by": "landing", "failed_tests": nil}, result)))
	h.prepared.Request.AcceptFlaky = true
	doc, keys := h.test()
	return h, doc, keys
}

// Claims 1, 3, 4 and 5 as the job meets them: the landing writes today's members from the pod's files, a failure that passed on
// its rerun gives a counted green with the members and the rerun's figures, and a list it cannot read excuses nothing.
func TestTheLandingWritesTheMembersFromThePodsFilesAndAnUnreadableListExcusesNothing(t *testing.T) {
	suite := timingText(2, map[string]string{"a": "failed", "b": "error", "c": "passed"}, "a", "b", "c")
	rerun := timingText(0, map[string]string{"a": "passed", "b": "passed"}, "a", "b")
	files := map[string]string{SuiteLogName: suite, RerunLogName: rerun}
	got := func(keys map[string]json.RawMessage, name string) string { return string(keys[name]) }

	h, doc, keys := newPod(t, "", files, 10, map[string]any{"suite_rc": 1, "rerun_rc": 0, "rerun_s": 4.5})
	if stored := h.store.files["runs/"+*doc.RunID+"/result.json"]; !strings.Contains(stored, `"rerun_passed":["a","b"]`) {
		t.Errorf("the judged result is not what ci-logs holds under runs/: %s", stored)
	}
	if doc.Outcome != "tested" || doc.ExitStatus != 0 || got(keys, "result_read") != "true" {
		t.Fatalf("a failure that passed its rerun: %s %d %s (%s)", doc.Outcome, doc.ExitStatus, got(keys, "result_read"), doc.Message)
	}
	for name, want := range map[string]string{"failed_tests": `["a","b"]`, "rerun_passed": `["a","b"]`, "rerun_failed": `[]`, "flaky_accepted": `[]`,
		"flaky_expired": `[]`, "rerun_rc": `0`, "rerun_s": `4.5`} {
		if got(keys, name) != want {
			t.Errorf("%s is %s, want %s", name, got(keys, name), want)
		}
	}

	// The rerun failed again on one test, which the merged commit's list accepts (and one entry that ran out).
	files[RerunLogName] = timingText(1, map[string]string{"a": "passed", "b": "failed"}, "a", "b")
	_, doc, keys = newPod(t, flakyList("b", "2026-12-10"), files, 10, map[string]any{"suite_rc": 1, "rerun_rc": 1})
	if doc.Outcome != "tested" || got(keys, "flaky_accepted") != `["b"]` || got(keys, "rerun_failed") != `["b"]` || got(keys, "rerun_passed") != `["a"]` {
		t.Fatalf("an accepted failure: %s %v", doc.Outcome, string(doc.Message))
	}

	// The list at the merged commit has the entry expired: red, and the entry is named.
	_, doc, keys = newPod(t, flakyList("b", "2026-10-01"), files, 10, map[string]any{"suite_rc": 1, "rerun_rc": 1})
	if doc.Outcome != "suite_red" || doc.ExitStatus != ExitCodes["suite_red"] || got(keys, "flaky_expired") != `[{"test":"b","expired":"2026-10-29"}]` {
		t.Fatalf("an expired entry: %s %d %s", doc.Outcome, doc.ExitStatus, got(keys, "flaky_expired"))
	}

	// A list that cannot be read excuses nothing (claim 5): a line that is no TOML in the merged commit.
	h, doc, _ = newPod(t, "[[flaky]\n", files, 10, map[string]any{"suite_rc": 1, "rerun_rc": 1})
	if doc.Outcome != "suite_red" || !strings.Contains(strings.Join(h.said, "\n"), "known-flaky list could not be read") {
		t.Fatalf("an unreadable list: %s %q", doc.Outcome, h.said)
	}

	// A green status with a result of another outcome is never made to agree: it is not counted (the exit status of a clean
	// suite is the suite's own, and the result says gate_red).
	_, doc, _ = newPod(t, "", map[string]string{SuiteLogName: timingText(0, nil)}, ExitCodes["tested"], map[string]any{"suite_rc": 0, "outcome": "gate_red"})
	if doc.Outcome == "tested" {
		t.Fatalf("a result that disagrees with its green status counted: %s", doc.Outcome)
	}

	// A status that is missing is red, never 0 (claim 4), and a pod's own suite_excused is no excuse.
	_, doc, _ = newPod(t, "", files, 10, map[string]any{"suite_rc": nil, "suite_excused": true})
	if doc.Outcome != "suite_red" {
		t.Fatalf("a lost status: %s", doc.Outcome)
	}
}

// A pod that judges itself (no judged_by) is read as it always was, whatever files it left, and its own suite_excused is dropped.
func TestAPodThatJudgesItselfGivesTodaysOutcome(t *testing.T) {
	own := map[string]any{"suite_rc": 1, "failed_tests": []string{"a"}, "rerun_passed": []string{"a"}, "rerun_rc": 0}
	h := newHarness(t)
	h.podSays(18, passResult(own))
	doc, keys := h.test()
	if doc.Outcome != "tested" || string(keys["rerun_passed"]) != `["a"]` || string(keys["result_read"]) != "true" {
		t.Fatalf("an old-style pass: %s %s", doc.Outcome, doc.Message)
	}
	h = newHarness(t)
	h.podSays(10, passResult(mergeMaps(map[string]any{"outcome": "suite_red", "tree": nil, "suite_excused": true}, map[string]any{"suite_rc": 1, "failed_tests": []string{"a"}})))
	if doc, _ = h.test(); doc.Outcome != "suite_red" || doc.ExitStatus != 10 {
		t.Fatalf("an old-style red: %s %d", doc.Outcome, doc.ExitStatus)
	}
}

// Claim 2: the suite's log is taken by its fixed name, so a rerun's log is never the run's, in the figures and in after_pass.
func TestTheSuiteLogIsTakenByItsNameNeverTheRerunsForTheFiguresAndAfterPass(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a-first.jsonl", RerunLogName, SuiteLogName} {
		os.WriteFile(filepath.Join(dir, name), []byte("{}\n"), 0o644)
	}
	if got := filepath.Base(quality.SuiteLog(dir)); got != SuiteLogName {
		t.Fatalf("the suite's log is %s", got)
	}
	os.Remove(filepath.Join(dir, SuiteLogName))
	os.Remove(filepath.Join(dir, "a-first.jsonl"))
	if got := quality.SuiteLog(dir); got != "" {
		t.Fatalf("with only the rerun's log the run has none, got %s", got)
	}

	h := newHarness(t)
	h.results = t.TempDir()
	os.WriteFile(filepath.Join(h.results, RerunLogName), []byte("{}\n"), 0o644)
	os.WriteFile(filepath.Join(h.results, SuiteLogName), []byte("{}\n"), 0o644)
	var env []string
	h.job.Env.Run = func(_ context.Context, c Command) Result { env = c.Env; return Result{} }
	h.podSays(18, passResult(nil))
	h.test()
	want := "LANDING_LOG=" + filepath.Join(h.results, SuiteLogName)
	found := false
	for _, e := range env {
		found = found || e == want
	}
	if !found {
		t.Fatalf("after_pass got %q, want %s", env, want)
	}
}

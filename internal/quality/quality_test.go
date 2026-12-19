package quality

import (
	"context"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/gitfixture"
	"github.com/efi0ng/efiongs-fomo/internal/linear"
)

// settingsText is an invented project: tests under tests/ in .t files, each defined by a line starting `test "`.
const settingsText = `linear_team = "TST"
linear_label = "demo"

[quality]
test_dir = "tests"
test_suffix = ".t"
code_suffixes = [".rs", ".sh"]
test_definition = '\s*(?:async\s+)?test "'
suite_output = "suite.out"
static_output = "static.out"
failed_test = '^(?:FAIL|ERR) (tests/\S+)'
test_file = '^([^:]+)::'
error_line = '^! .*$'
static_failed = '^(\S+): (?:\d+ new|failed|not updated)'
causes_labels = "meta/causes.toml"
known_flaky = "tests/flaky.toml"
scope_family = "picked"
merge_titles = ['Land (?P<slug>\S+?)(?: \(run (?P<run>\S+)\))?']

[[quality.downloads]]
lines = ["lint: failed: exit 2", "fmt: failed: exit 2"]
then = '^  fetch failed: '

[[quality.error_rules]]
pattern = 'timed out|deadline'
cause = "load or timing"
reason = "a timeout in the failures"
[[quality.error_rules]]
pattern = 'WinError|\\\\[A-Za-z]'
cause = "portability"
reason = "a Windows-only name or path in the failures"
[[quality.error_rules]]
pattern = 'card refused the encoder'
cause = "pod trouble"
reason = "the pod's card refused the encoder"
`

func load(t *testing.T, text string) *Settings {
	t.Helper()
	root := t.TempDir()
	gitfixture.Write(t, root, "factory.toml", text)
	s, err := Load(root, "")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSettingsRefusedByName(t *testing.T) {
	cases := map[string]struct{ text, want string }{
		"no table":           {`linear_team = "X"`, "has no [quality] table"},
		"no team":            {strings.Replace(settingsText, `linear_team = "TST"`, "", 1), "linear_team is missing"},
		"unknown key":        {strings.Replace(settingsText, `test_dir = "tests"`, "bogus = 1\ntest_dir = \"tests\"", 1), "unknown key quality.bogus"},
		"missing key":        {strings.Replace(settingsText, `suite_output = "suite.out"`, "", 1), "[quality] suite_output is missing"},
		"bad pattern":        {strings.Replace(settingsText, `error_line = '^! .*$'`, `error_line = '('`, 1), "[quality] error_line is not a pattern"},
		"no group":           {strings.Replace(settingsText, `(tests/\S+)`, `tests/\S+`, 1), "[quality] failed_test needs a group"},
		"test file no group": {strings.Replace(settingsText, `'^([^:]+)::'`, `'^[^:]+::'`, 1), "[quality] test_file needs a group"},
		"test file missing":  {strings.Replace(settingsText, "test_file = '^([^:]+)::'", "", 1), "[quality] test_file is missing"},
		"outside":            {strings.Replace(settingsText, `"tests/flaky.toml"`, `"../flaky.toml"`, 1), "[quality] known_flaky"},
		"cause not named":    {strings.Replace(settingsText, `cause = "portability"`, `cause = "bad luck"`, 1), `error_rules[1].cause "bad luck" is not one of`},
		"merge no slug":      {strings.Replace(settingsText, `(?P<slug>\S+?)`, `\S+?`, 1), "merge_titles[0] has no (?P<slug>...) group"},
	}
	for name, c := range cases {
		root := t.TempDir()
		gitfixture.Write(t, root, "factory.toml", c.text)
		if _, err := Load(root, ""); err == nil || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), "factory.toml") {
			t.Errorf("%s: got %v, want an error naming the file and %q", name, err, c.want)
		}
	}
	if _, err := Load(t.TempDir(), ""); err == nil {
		t.Error("a missing file is refused")
	}
	s := load(t, settingsText)
	if s.LinearTeam != "TST" || s.LinearLabel != "demo" || !s.IsTestFile("tests/a.t") || s.IsTestFile("tests/a.rs") || !s.IsCodeFile("src/a.rs") || s.IsCodeFile("tests/a.rs") {
		t.Errorf("settings read wrong: %+v", s)
	}
	if !s.SameScope("picked+x", "picked+y") || s.SameScope("full", "picked") || !s.SameScope("full", "full") {
		t.Error("scopes of the family are one, others compare by key")
	}
}

const gate, static, suite = "gate_red", "static_red", "suite_red"

func testRun(outcome, id, out string) *Run {
	r := linear.NewObject()
	r.Set("outcome", outcome)
	r.Set("run_id", id)
	return &Run{ID: id, Result: r, Out: out}
}

func TestCauseRulesApplyInTheFactorysOrder(t *testing.T) {
	s := load(t, settingsText)
	const id = "20261125-100000-x"
	window := map[string]string{"tests/a.t::one": "2026-11-25", "tests/b.t::two": "2026-11-24"} // last days
	changed := map[string]bool{"tests/a.t": true}
	downloadOut := "lint: failed: exit 2\n  fetch failed: https://x\nfmt: failed: exit 2\n  fetch failed: https://y\n"
	cases := []struct {
		name       string
		run        *Run
		failed     []string
		touched    map[string]bool
		labels     map[string]string
		cause, why string
	}{
		{"a label beats the gate", testRun(gate, id, ""), nil, nil, map[string]string{id: "test defect"}, CauseTestDefect, "labelled"},
		{"the gate beats a changed file", testRun(gate, id, ""), []string{"tests/a.t::one"}, changed, nil, CauseGate, "the time gate failed"},
		{"a static failure is the branch's", testRun(static, id, "lint: failed: exit 1\nfmt: 3 new\nok: ok\n"), nil, nil, nil, CauseStatic, "lint, fmt"},
		{"all failed lines downloads is pod trouble", testRun(static, id, downloadOut), nil, nil, nil, CausePod, "the lint and fmt download failed"},
		{"one other failed line keeps it static", testRun(static, id, downloadOut+"vet: failed: exit 1\n"), nil, nil, nil, CauseStatic, "lint, fmt, vet"},
		{"a download wording under another check is no download", testRun(static, id, "vet: failed: exit 2\n  fetch failed: z\n"), nil, nil, nil, CauseStatic, "vet"},
		{"a changed file beats a timeout and the list", testRun(suite, id, "! timed out\n"), []string{"tests/a.t::one"}, changed, nil, CauseBranch, "a failing test is in a file the branch changed"},
		{"no failing test named", testRun(suite, id, ""), nil, changed, nil, CausePod, "no failing test named"},
		{"every failure on the list, in its window", testRun(suite, id, ""), []string{"tests/a.t::one"}, map[string]bool{}, nil, CauseLoad, "every failure is on the known-flaky list"},
		{"the list beats an error rule", testRun(suite, id, "! WinError 5\n"), []string{"tests/a.t::one"}, map[string]bool{}, nil, CauseLoad, "every failure is on the known-flaky list"},
		{"an entry past its last day is a plain failure", testRun(suite, id, ""), []string{"tests/b.t::two"}, map[string]bool{}, nil, CauseUnclassified, "no rule matched"},
		{"one failure off the list", testRun(suite, id, ""), []string{"tests/a.t::one", "tests/c.t::x"}, map[string]bool{}, nil, CauseUnclassified, "no rule matched"},
		{"a timeout", testRun(suite, id, "ok\n! deadline passed\n"), []string{"tests/c.t::x"}, map[string]bool{}, nil, CauseLoad, "a timeout in the failures"},
		{"a timeout outside an error line is no timeout", testRun(suite, id, "timed out\n"), []string{"tests/c.t::x"}, map[string]bool{}, nil, CauseUnclassified, "no rule matched"},
		{"a Windows-only name", testRun(suite, id, "! WinError 5\n"), []string{"tests/c.t::x"}, map[string]bool{}, nil, CausePortability, "a Windows-only name or path in the failures"},
		{"a card refusal", testRun(suite, id, "! card refused the encoder\n"), []string{"tests/c.t::x"}, map[string]bool{}, nil, CausePod, "the pod's card refused the encoder"},
		{"an unknown diff skips the branch rule", testRun(suite, id, "! timed out\n"), []string{"tests/a.t::one", "tests/c.t::x"}, nil, nil, CauseLoad, "a timeout in the failures"},
	}
	for _, c := range cases {
		got := s.Classify(c.run, c.failed, c.touched, window, c.labels)
		if got.Cause != c.cause || got.Why != c.why {
			t.Errorf("%s: got %v, want %s: %s", c.name, got, c.cause, c.why)
		}
	}
}

func TestFileOfAFailedTestID(t *testing.T) {
	s := load(t, settingsText)
	for id, want := range map[string][2]any{"a/b.py": {"a/b.py", false}, "a/b.py::T::name": {"a/b.py", true}} {
		if file, isTest := s.FileOf(id); file != want[0] || isTest != want[1] {
			t.Errorf("%s: got %q %v, want %v", id, file, isTest, want)
		}
	}
}

func TestFailedTestsFromTheResultElseTheOutput(t *testing.T) {
	s := load(t, settingsText)
	run := testRun(suite, "20261125-100000-x", "FAIL tests/b.t::two - boom\nERR tests/a.t\nnoise FAIL tests/z.t::no\n")
	if got := strings.Join(s.FailedTests(run), " "); got != "tests/a.t tests/b.t::two" {
		t.Errorf("from the output: %q", got)
	}
	result, err := ParseResult(`{"outcome":"suite_red","run_id":"20261125-100000-x","failed_tests":["tests/b.t::two","other/x"],"flaky_accepted":["tests/a.t::one"],"rerun_passed":["tests/b.t::two"]}`)
	if err != nil {
		t.Fatal(err)
	}
	run.Result = result
	if got := strings.Join(s.FailedTests(run), " "); got != "tests/a.t::one tests/b.t::two" {
		t.Errorf("a rerun that passed still counts, ids outside the test folder do not: %q", got)
	}
}

func TestLabelsWithAnUnknownCauseAreRefused(t *testing.T) {
	s := load(t, settingsText)
	root := t.TempDir()
	if labels, err := s.LoadLabels(root); err != nil || len(labels) != 0 {
		t.Errorf("no file: %v %v", labels, err)
	}
	gitfixture.Write(t, root, "meta/causes.toml", "# why\n\"20261125-100000-x\" = \"portability\"\n")
	if labels, err := s.LoadLabels(root); err != nil || labels["20261125-100000-x"] != "portability" {
		t.Errorf("a valid label: %v %v", labels, err)
	}
	gitfixture.Write(t, root, "meta/causes.toml", "\"20261125-100000-x\" = \"bad luck\"\n")
	if _, err := s.LoadLabels(root); err == nil || !strings.Contains(err.Error(), `"20261125-100000-x" has cause "bad luck"`) {
		t.Errorf("an unknown cause is refused by name: %v", err)
	}
}

func TestReaderFindsLandingsAndSoakFolders(t *testing.T) {
	s := load(t, settingsText)
	copy := t.TempDir()
	put := func(name, text string) { gitfixture.Write(t, copy, name, text) }
	put("runs/20261125-100000-a/result.json", `{"outcome":"suite_red","run_id":"20261125-100000-a","setup_s":70}`)
	put("runs/20261125-100000-a/suite.out", "FAIL tests/a.t::one\r\n")
	put("runs/20261125-100000-a/static.out", "not read\n")
	put("runs/20261125-100000-a/1-1.jsonl", `{"type":"run"}`+"\n"+`{"type":"test","id":"tests/a.t::one","setup":1,"call":2,"teardown":1,"outcome":"passed"}`+"\n")
	put("runs/20261126-100000-soak/r01/result.json", `{"outcome":"soak_green","run_id":"20261126-100000-soak"}`)
	put("runs/20261127-100000-bad/result.json", `{"outcome":"suite_red","run_id":"nope"}`)
	put("runs/20261127-110000-badlog/result.json", `{"outcome":"static_red","run_id":"20261127-110000-badlog"}`)
	put("runs/20261127-110000-badlog/static.out", "lint: failed: exit 1\n")
	put("runs/20261127-110000-badlog/1-1.jsonl", "{oops\n")
	runs, skipped, err := s.LoadRuns(copy, "2026-11-26")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, r := range runs {
		names = append(names, r.Folder)
	}
	if got := strings.Join(names, " "); got != "20261125-100000-a 20261126-100000-soak/r01" {
		t.Errorf("runs up to the day, soak repeats by their folder: %q", got)
	}
	if a := runs[0]; a.Out != "FAIL tests/a.t::one\n" || len(a.Log) != 1 || a.Soak() || !runs[1].Soak() || a.Date() != "2026-11-25" || a.Scope() != "full" {
		t.Errorf("run a: %+v", a)
	}
	if got := strings.Join(skipped, " "); got != "runs/20261127-100000-bad/result.json runs/20261127-110000-badlog/1-1.jsonl" {
		t.Errorf("a bad result is skipped, a bad timing log is named and its run kept; both are named even past the day: %q", got)
	}
	if _, _, err := s.LoadRuns(t.TempDir(), ""); err == nil {
		t.Error("a copy with no runs folder is refused")
	}

	put("jobs/a.json", `{"run_id":"20261125-100000-a","outcome":"tested","branch_head":"h1"}`)
	put("jobs/b.json", `{"run_id":"20261125-120000-b","outcome":"tested","branch_head":"h1"}`)
	put("jobs/c.json", `{"run_id":"20261125-130000-c","outcome":"suite_red","branch_head":"h1"}`)
	put("jobs/d.json", `[1]`)
	if got := SuccessfulByHead(JobRecords(copy)); len(got) != 1 || got["h1"] != "20261125-120000-b" {
		t.Errorf("the newest passing run per head: %v", got)
	}
}

func TestKnownFlakyListAtARef(t *testing.T) {
	s := load(t, settingsText)
	p := gitfixture.New(t, map[string]string{"a.txt": "1"}, nil)
	if got, err := s.KnownFlakyAt(p.Main, "HEAD"); err != nil || len(got) != 0 {
		t.Errorf("a ref without the file has an empty list: %v %v", got, err)
	}
	stopped, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.KnownFlakyAtCtx(stopped, p.Main, "HEAD"); err == nil {
		t.Errorf("a read under a context that is done ran git")
	}
	if _, err := s.KnownFlakyAt(p.Main, "nope"); err == nil || !strings.Contains(err.Error(), "could not read nope") {
		t.Errorf("an unknown ref: %v", err)
	}
	entry := func(by string) string {
		return "[[flaky]]\ntest = \"tests/a.t::one\"\nreason = \"r\"\napproved_by = \"" + by + "\"\ndate = \"2026-11-25\"\nfollow_up = \"TST-1\"\n"
	}
	gitfixture.Write(t, p.Main, "tests/flaky.toml", entry("owner"))
	gitfixture.Git(t, p.Main, "add", "-A")
	gitfixture.Git(t, p.Main, "commit", "-m", "list")
	got, err := s.KnownFlakyAt(p.Main, "HEAD")
	if err != nil || len(got) != 1 {
		t.Fatalf("%v %v", got, err)
	}
	if days := LastDays(got); days["tests/a.t::one"] != "2026-12-23" {
		t.Errorf("an entry excuses through its date plus 28 days: %v", days)
	}
	gitfixture.Write(t, p.Main, "tests/flaky.toml", entry("an agent"))
	gitfixture.Git(t, p.Main, "commit", "-am", "unsigned")
	if _, err := s.KnownFlakyAt(p.Main, "HEAD"); err == nil || !strings.Contains(err.Error(), `entry "tests/a.t::one" needs approved_by = "owner"`) {
		t.Errorf("an entry the owner did not sign is refused by name: %v", err)
	}
	if got, err := s.KnownFlakyAt(p.Main, "HEAD~1"); err != nil || len(got) != 1 {
		t.Errorf("the list is the ref's own, not the checkout's: %v %v", got, err)
	}
}

func TestFiguresFollowPythonsNumberRules(t *testing.T) {
	s := load(t, settingsText)
	// 1 test line over 8 code lines is 0.125, which rounds half to even: 0.12, not 0.13
	d := s.PlanDiff("1\t0\ttests/a.t\n4\t4\tsrc/x.rs\n-\t-\timg.sh\n", "+test \"a\" {\n+  test \"b\" {\n-test \"c\" {\n+++ b/tests/a.t\n+text\n")
	if d.TestsAdded != 2 || d.TestsRemoved != 1 || d.NetTests() != 1 || d.TestLines() != 1 || d.CodeLines() != 8 {
		t.Errorf("diff %+v", d)
	}
	if v := d.TestsPerCodeLine(); v == nil || *v != 0.12 {
		t.Errorf("ratio %v", v)
	}
	if got := linear.Encode(pyFloat(0.12)) + linear.Encode(pyFloat(14)) + linear.Encode(pyFloat(1e-5)); got != "0.1214.01e-05" {
		t.Errorf("floats print as Python prints them: %q", got)
	}
	if v := (Diff{settings: s}).TestsPerCodeLine(); v != nil {
		t.Error("no code lines: no ratio")
	}

	result, _ := ParseResult(`{"outcome":"landed","run_id":"20261125-100000-x","setup_s":70,"suite_s":200.5}`)
	log := []TestTime{{"a", 0.5, 1.5, 0.25}, {"b", 0, 0, 0.5}}
	p, err := PodFigures(result, log)
	if err != nil || p.BringUp != "70" || p.Suite != "200.5" || p.FixtureShare == nil || *p.FixtureShare != 0.455 {
		t.Errorf("pod %+v %v", p, err)
	}
	result, _ = ParseResult(`{"outcome":"setup_failed","run_id":"20261125-100000-x","setup_s":0}`)
	if p, _ := PodFigures(result, nil); p.BringUp != "" || p.Suite != "" || p.FixtureShare != nil {
		t.Errorf("a time of 0 is unknown, never 0: %+v", p)
	}
	result, _ = ParseResult(`{"outcome":"landed","run_id":"20261125-100000-x","setup_s":"slow"}`)
	if _, err := PodFigures(result, nil); err == nil {
		t.Error("a time that is not a number fails the pod part")
	}
}

package quality

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/gitfixture"
	"github.com/efi0ng/efiongs-fomo/internal/linear"
)

const timingKeys = `
time_budgets = "t/budgets.toml"
slow_approved = "t/approved.toml"
timing_dir = "t/logs"
`

const budgetsText = "tiers = [2, 3, 5, 8, 13, 21]\n\n[budgets]\nordinary = 3\nmedia = 8\nbrowser = 13\n"

func approvedEntry(test string, seconds int, followUp string) string {
	return fmt.Sprintf("[[approved]]\ntest = %q\nseconds = %d\nreason = \"real work\"\napproved_by = \"owner\"\ndate = \"2026-12-01\"\nfollow_up = %q\n\n", test, seconds, followUp)
}

// project is an invented project whose settings name the timing files, with its budgets and approved lists written.
func project(t *testing.T, approved string) (*Settings, string) {
	t.Helper()
	root := t.TempDir()
	gitfixture.Write(t, root, "factory.toml", strings.Replace(settingsText, "[quality]", "[quality]"+timingKeys, 1))
	gitfixture.Write(t, root, "t/budgets.toml", budgetsText)
	gitfixture.Write(t, root, "t/approved.toml", approved)
	s, err := Load(root, "")
	if err != nil {
		t.Fatal(err)
	}
	return s, root
}

type spec struct {
	id      string
	markers []string
	calls   []float64 // one per run, in order; a run past the end does not have the test
}

// logText is a timing log in the shape of a runner that writes more than the contract needs.
func logText(host, scope, selection string, run int, tests []spec) string {
	head := map[string]any{"type": "run", "started": "2026-12-01T10:00:00", "wall": 120.5, "workers": 4, "mark_expr": selection,
		"full_suite": true, "commit": "abc", "dirty": false, "host": host, "landing": true}
	if scope != "" {
		head["scope"] = scope
	}
	lines := []any{head}
	for _, s := range tests {
		if run < len(s.calls) {
			lines = append(lines, map[string]any{"type": "test", "id": s.id, "file": "f", "setup": 0.1, "call": s.calls[run], "teardown": 0.0,
				"outcome": "passed", "worker": "gw0", "markers": append([]string{}, s.markers...)})
		}
	}
	lines = append(lines, map[string]any{"type": "test", "id": "suite/test_s.py::test_skip", "setup": 0, "call": 0, "teardown": 0, "outcome": "skipped"})
	var b strings.Builder
	for _, l := range lines {
		raw, _ := json.Marshal(l)
		b.Write(raw)
		b.WriteString("\n")
	}
	return b.String()
}

var timedSuite = []spec{
	{"suite/test_a.py::test_encode", []string{"media"}, []float64{9, 10, 11, 8.5}},
	{"suite/test_b.py::test_page", []string{"browser"}, []float64{12, 14, 15, 16}},
	{"suite/test_c.py::test_plain", nil, []float64{4, 4.5, 6, 3.2}},
	{"suite/test_d.py::test_rare", nil, []float64{1, 1.5}},
	{"suite/test_e.py::test_both", []string{"media", "browser"}, []float64{12, 12.5, 13.5, 12}},
	{"suite/test_f.py::test_ok", nil, []float64{0.2, 0.2, 0.3, 0.2}},
}

// landings writes four landing runs on pod-a, one on pod-b and one scoped, and a rerun's log beside the last timedSuite log.
func landings(t *testing.T) string {
	t.Helper()
	ci := t.TempDir()
	for n, r := range []struct{ tag, host, scope string }{{"a", "pod-a", ""}, {"b", "pod-a", ""}, {"c", "pod-a", ""}, {"d", "pod-a", ""},
		{"e", "pod-b", ""}, {"f", "pod-a", "picked+x"}} {
		id := fmt.Sprintf("2026120%d-100000-%s", n+1, r.tag)
		gitfixture.Write(t, ci, "runs/"+id+"/result.json", fmt.Sprintf(`{"outcome":"tested","run_id":%q,"host":%q}`, id, r.host))
		gitfixture.Write(t, ci, "runs/"+id+fmt.Sprintf("/2026120%d-100000-1.jsonl", n+1), logText("", r.scope, "sel", min(n, 3), timedSuite))
	}
	// a landing's sibling rerun log, and a run whose log says it was not the whole suite, are no runs of the history
	gitfixture.Write(t, ci, "runs/20261204-100000-d/rerun.jsonl", logText("pod-a", "", "", 0, timedSuite[:1]))
	gitfixture.Write(t, ci, "runs/20261207-100000-g/suite.jsonl", `{"type":"run","host":"pod-a","full":false}`+"\n"+
		`{"type":"test","id":"suite/test_a.py::test_encode","outcome":"passed","setup":0,"call":99,"teardown":0,"markers":["media"]}`+"\n")
	gitfixture.Write(t, ci, "runs/20261204-100000-d/rerun-timings/20261204-110000-9.jsonl", logText("pod-a", "", "", 0, timedSuite[:1]))
	return ci
}

func TestSlowListMatchesThePythonChecksFiguresOnARunnersOwnLogShape(t *testing.T) {
	s, root := project(t, approvedEntry("suite/test_c.py::test_plain", 5, "lean-tests"))
	ci := landings(t)
	hosts, err := s.SlowTests(root, ci, "", "full", "")
	if err != nil {
		t.Fatal(err)
	}
	// Figures from the Python check on the same logs: test_e takes its larger marker's budget (13) and is not slow, test_c
	// is held to its approved 5, test_d is in 2 runs only, the pod-b run, the scoped run and the rerun's log never count.
	want := `[{"test":"suite/test_b.py::test_page","median":14.5,"limit":13,"runs":4},{"test":"suite/test_a.py::test_encode","median":9.5,"limit":8,"runs":4}]`
	if enc := linear.Encode(hosts[0].JSON()); hosts[0].Host != "pod-a" || strings.ReplaceAll(strings.ReplaceAll(enc, "\n", ""), " ", "") != want {
		t.Errorf("pod-a: %s", enc)
	}
	if len(hosts) != 2 || hosts[1].Host != "pod-b" || len(hosts[1].Tests) != 0 {
		t.Errorf("one list per host seen, the scoped run left out: %+v", hosts)
	}
	if only, _ := s.SlowTests(root, ci, "pod-a", "full", ""); len(only) != 1 || len(only[0].Tests) != 2 {
		t.Errorf("--host: %+v", only)
	}
	// --until cuts the history at that day: two runs are under the minimum
	if cut, _ := s.SlowTests(root, ci, "pod-a", "full", "2026-12-02"); len(cut) != 1 || len(cut[0].Tests) != 0 {
		t.Errorf("until: %+v", cut)
	}
	// Scopes of one family compare with each other; a scoped run is never a full one.
	if scoped, _ := s.SlowTests(root, ci, "", "picked+y", ""); len(scoped) != 1 || scoped[0].Host != "pod-a" || len(scoped[0].Tests) != 0 {
		t.Errorf("the family's own run, one run, is under the minimum: %+v", scoped)
	}
	if loose, err := s.SlowTests(root, ci, "", "full", ""); err != nil || len(loose[0].Tests) != 2 {
		t.Errorf("%v %+v", err, loose)
	}
}

func TestTimesReportsOverBudgetStaleApprovalsAndTheSelection(t *testing.T) {
	approved := approvedEntry("suite/test_c.py::test_plain", 5, "lean-tests") + approvedEntry("suite/test_gone.py::test_removed", 8, "lean-tests") +
		approvedEntry("suite/test_f.py::test_ok", 3, "other-work")
	s, root := project(t, approved)
	log := filepath.Join(root, "t", "logs", "20261204-100000-1.jsonl") // the system's own path, as LatestLog gives it
	gitfixture.Write(t, root, "t/logs/20261204-100000-1.jsonl", logText("pod-a", "", "(not ops)", 3, timedSuite))
	want := strings.Join([]string{"timing gate: 5 tests from " + log + ", host pod-a, scope full", "budgets (call seconds): ordinary 3, media 8, browser 13",
		"  warning  over budget: suite/test_a.py::test_encode: 8.50 s, allowed 8.00 s",
		"  warning  over budget: suite/test_b.py::test_page: 16.00 s, allowed 13.00 s",
		"  warning  stale approval, test now 0.20 s: suite/test_f.py::test_ok (allowed 3.00 s)",
		"reminder: 3 approved slow tests wait on follow-ups: lean-tests 2, other-work 1", "timing gate (report only): passed"}, "\n")
	if got, err := s.Times(root, log); err != nil || strings.Join(got, "\n") != want {
		t.Errorf("a run that chose its tests by mark leaves out the removed test's approval:\n%s\n%v", strings.Join(got, "\n"), err)
	}
	latest, _ := s.LatestLog(root)
	gitfixture.Write(t, root, "t/logs/20261205-100000-1.jsonl", logText("", "", "", 3, timedSuite)) // no selection, no host: local
	if latest != log {
		t.Errorf("latest: %s", latest)
	}
	got, _ := s.Times(root, root+"/t/logs/20261205-100000-1.jsonl")
	if text := strings.Join(got, "\n"); !strings.Contains(text, "host local, scope full") ||
		!strings.Contains(text, "stale approval, test not in this run: suite/test_gone.py::test_removed") {
		t.Errorf("a full run reports an approval for a test it lacks:\n%s", text)
	}
}

func TestEveryLogItReadsTodayStillParses(t *testing.T) {
	for name, text := range map[string]string{
		"no run line or markers": `{"type":"test","id":"a","setup":1,"call":2,"teardown":1,"outcome":"passed"}` + "\n",
		"a bare run line":        `{"type":"run"}` + "\n" + `{"type":"test","id":"a","outcome":"skipped"}` + "\n",
		"an old runner's log":    logText("h", "", "sel", 0, timedSuite),
	} {
		if _, err := ParseLog(text); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	log, err := ParseTiming(logText("h", "s", "sel", 0, timedSuite))
	if err != nil || log.Run.Selection != "sel" || log.Run.Scope != "s" || log.Tests[0].Markers[0] != "media" || log.Tests[len(log.Tests)-1].Outcome != TestSkipped {
		t.Errorf("%+v %v", log, err)
	}
	if _, err := ParseLog(`{"type":"test","id":"a","outcome":"passed"}`); err == nil {
		t.Error("a test line without its times is still refused")
	}
	for name, line := range map[string]string{"an outcome nobody knows": `{"type":"test","id":"a","setup":0,"call":1,"teardown":0,"outcome":"xfailed"}`,
		"a call time of null": `{"type":"test","id":"a","setup":0,"call":null,"teardown":0,"outcome":"passed"}`} {
		if _, err := ParseLog(line); err == nil {
			t.Errorf("%s passes as a record", name)
		}
	}
}

func failedLog(failures *int, ids ...string) *TimingLog {
	log := &TimingLog{Run: &RunLine{Failures: failures}}
	for _, id := range ids {
		log.Tests = append(log.Tests, TestRecord{ID: id, Outcome: TestFailed})
	}
	log.Tests = append(log.Tests, TestRecord{ID: "ok", Outcome: TestPassed})
	return log
}

func TestRerunIDsNeedTheFailedStatusEveryFailureRecordedAndNoMoreThanTheCap(t *testing.T) {
	n := func(v int) *int { return &v }
	many := make([]string, 16)
	for i := range many {
		many[i] = fmt.Sprintf("t%d", i)
	}
	for name, c := range map[string]struct {
		log    *TimingLog
		status int
		want   int
	}{
		"recorded":                     {failedLog(n(2), "a", "b"), 1, 2},
		"no count: not shown recorded": {failedLog(nil, "a"), 1, 0},
		"no run line":                  {&TimingLog{Tests: []TestRecord{{ID: "a", Outcome: TestFailed}}}, 1, 0},
		"another status":               {failedLog(n(1), "a"), 2, 0},
		"an unrecorded failure":        {failedLog(n(2), "a"), 1, 0},
		"16 failures":                  {failedLog(n(16), many...), 1, 0},
		"15 failures":                  {failedLog(n(15), many[:15]...), 1, 15},
		"none":                         {failedLog(n(0)), 1, 0},
	} {
		if got := RerunIDs(c.log, c.status, 1, RerunCap); len(got) != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
	if got := RerunIDs(failedLog(n(1), "a"), 5, 5, RerunCap); len(got) != 1 {
		t.Errorf("the project's own tests-failed status: %v", got)
	}
}

func TestNewTestsAreJudgedByTheirCapAndAFailureStandsUnlessTheRerunPasses(t *testing.T) {
	s, root := project(t, approvedEntry("suite/test_c.py::test_plain", 5, "lean-tests"))
	limits, err := s.LoadLimits(root)
	if err != nil {
		t.Fatal(err)
	}
	rec := func(id, outcome string, call float64, markers ...string) TestRecord {
		return TestRecord{ID: id, Outcome: outcome, Call: call, Markers: markers}
	}
	log := &TimingLog{Tests: []TestRecord{rec("t::fast", TestPassed, 0.5), rec("t::slow", TestPassed, 3.5), rec("suite/test_c.py::test_plain", TestPassed, 4.9),
		rec("t::media", TestPassed, 7, "media"), rec("t::flaky", TestFailed, 0.1), rec("t::broken", TestFailed, 0.1), rec("t::skip", TestSkipped, 0), rec("t::cases[1]", TestPassed, 0.2)}}
	rerun := &TimingLog{Tests: []TestRecord{rec("t::flaky", TestPassed, 0.2), rec("t::broken", TestError, 0.2)}}
	ids := []string{"t::fast", "t::slow", "suite/test_c.py::test_plain", "t::media", "t::flaky", "t::broken", "t::skip", "t::cases", "t::missing"}
	res := s.JudgeNewTests(limits, ids, log, rerun)
	for _, want := range []string{"new test ok        0.50 s of 3 s  t::fast", "new test OVER      3.50 s of 3 s  t::slow",
		"new test ok        4.90 s of 5 s  suite/test_c.py::test_plain", "new test ok        7.00 s of 8 s  t::media", "new test ok        0.20 s of 3 s  t::flaky",
		"new test failed    0.20 s of 3 s  t::broken", "new test not run   0.00 s of 3 s  t::skip", "new test ok        0.20 s of 3 s  t::cases[1]"} {
		if !strings.Contains(strings.Join(res.Lines, "\n"), want) {
			t.Errorf("no line %q in\n%s", want, strings.Join(res.Lines, "\n"))
		}
	}
	if got := strings.Join(res.Problems, "\n"); got != "t::missing was not collected: no timing record (is it deselected or in a file the runner does not collect?)\n"+
		"t::broken failed on the rerun too: fix it\n"+
		"t::slow ran 3.50 s, over its 3 s cap: make it faster, or ask the owner to approve an exception in t/approved.toml" {
		t.Errorf("problems:\n%s", got)
	}
	if res := s.JudgeNewTests(limits, []string{"t::flaky"}, log, nil); len(res.Problems) != 1 || !strings.Contains(res.Problems[0], "t::flaky failed: fix it") {
		t.Errorf("without a rerun: %v", res.Problems)
	}
}

func TestListsNameTheFileAndEntryOfAMalformedEntryInEachList(t *testing.T) {
	s, root := project(t, approvedEntry("a::ok", 5, "x"))
	gitfixture.Write(t, root, "tests/flaky.toml", "[[flaky]]\ntest = \"a::flaky\"\nreason = \"r\"\napproved_by = \"owner\"\ndate = \"2026-12-01\"\nfollow_up = \"f\"\n")
	if faults := s.CheckLists(root); len(faults) != 0 {
		t.Fatalf("all parse: %v", faults)
	}
	for file, c := range map[string]struct{ text, want string }{
		"tests/flaky.toml": {"[[flaky]]\ntest = \"a::flaky\"\nreason = \"r\"\napproved_by = \"agent\"\ndate = \"2026-12-01\"\nfollow_up = \"f\"\n", `tests/flaky.toml: entry "a::flaky" needs approved_by = "owner"`},
		"t/budgets.toml":   {"tiers = [2, 3]\n[budgets]\nordinary = 3\nmedia = 4\n", "budget media = 4 is not a tier (2, 3)"},
		"t/approved.toml":  {approvedEntry("a::slow", 7, "x"), `entry "a::slow" has seconds = 7, not a tier (2, 3, 5, 8, 13, 21)`},
	} {
		gitfixture.Write(t, root, file, c.text)
		faults := s.CheckLists(root)
		if len(faults) != 1 || !strings.Contains(faults[0].Error(), file) || !strings.Contains(faults[0].Error(), c.want) {
			t.Errorf("%s: %v", file, faults)
		}
		gitfixture.Write(t, root, file, map[string]string{"tests/flaky.toml": "", "t/budgets.toml": budgetsText, "t/approved.toml": ""}[file])
	}
	gitfixture.Write(t, root, "t/approved.toml", "[[approved]]\ntest = \"a::b\"\nseconds = 5\napproved_by = \"owner\"\n")
	if faults := s.CheckLists(root); len(faults) != 1 || !strings.Contains(faults[0].Error(), `entry "a::b" needs reason, date, follow_up`) {
		t.Errorf("a missing field: %v", faults)
	}
}

func TestTheReportsSlowSectionAgreesWithTheSlowList(t *testing.T) {
	s, root := project(t, approvedEntry("suite/test_c.py::test_plain", 5, "lean-tests"))
	hosts, err := s.SlowTests(root, landings(t), "", "full", "")
	if err != nil {
		t.Fatal(err)
	}
	r := s.Build(Inputs{Scope: "full", Today: "2026-12-05", Flaky: map[string]string{}, Labels: map[string]string{}})
	if strings.Contains(r.Text(), "Slow tests") || r.JSON().Get("slow_tests") != nil {
		t.Error("a project with no budgets file has no section")
	}
	r.Slow, r.SlowOn = hosts, true
	text, page := r.Text(), r.Page("2026-12-05")
	for _, want := range []string{"host pod-a", "host pod-b", "suite/test_b.py::test_page        14.5       13     4", "none"} {
		if !strings.Contains(text, want) {
			t.Errorf("the text lacks %q:\n%s", want, text)
		}
	}
	if !strings.Contains(page, "<h3>host pod-a</h3>") || !strings.Contains(page, "<td>14.5</td><td>13</td><td>4</td>") {
		t.Errorf("the page lacks the table")
	}
	slow, _ := r.JSON().Get("slow_tests").(*linear.Object)
	if slow == nil || linear.Encode(slow.Get("hosts")) != linear.Encode(SlowJSON(hosts)) {
		t.Errorf("slow_tests: %v", slow)
	}
}

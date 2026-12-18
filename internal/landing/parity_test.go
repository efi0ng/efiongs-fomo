package landing

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/lease"
)

// The job's document is what the Python job wrote, and a pod's result counts by the same rules: each case below is a
// difference the two judges had on one input, found by running both on recorded and altered results.

// A result with a null where a number or text is expected is no result: Go would read null as 0 or "", and a run
// with `"merges": null` or a null among its failed tests must not count.
func TestAResultWithANullWhereANumberOrTextIsExpectedIsNoResult(t *testing.T) {
	pins := Pins{Head: headSHA, Target: baseSHA}
	cases := []struct {
		name   string
		change map[string]any
		want   string // what Uncounted says
	}{
		{"merges null", map[string]any{"merges": nil}, ""},
		{"a null among the failed tests", map[string]any{"failed_tests": []any{"t::a", nil}}, "failed_tests is not a list of test ids"},
		{"a null among the rerun's tests", map[string]any{"rerun_passed": []any{nil}, "rerun_rc": 0}, "rerun_passed is not a list of test ids"},
		{"a number among the accepted tests", map[string]any{"flaky_accepted": []any{1}}, "flaky_accepted is not a list of test ids"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			raw := resultWith(t, c.change)
			problem := Uncounted("tested", raw, pins)
			if problem == "" || (c.want != "" && problem != c.want) {
				t.Fatalf("the result counts or says %q, want %q", problem, c.want)
			}
		})
	}
}

// resultWith is the pod's passing result with the keys changed; a nil value is JSON null.
func resultWith(t *testing.T, change map[string]any) json.RawMessage {
	t.Helper()
	r := passResult(nil)
	for k, v := range change {
		r[k] = v
	}
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// A result.json that is there and is no result makes the run result_unreadable whatever the exit status says, as the
// Python did: the pod's script said red, but what the run was is unknown.
func TestAnUnreadableResultMakesTheRunUnreadableWhateverTheStatusSays(t *testing.T) {
	for _, code := range []int{10, 11, 13, 14, 16, 18, 20} {
		h := newHarness(t)
		h.podSays(code, Unreadable)
		doc, keys := h.test()
		if doc.Outcome != "result_unreadable" || doc.ExitStatus != 1 || string(keys["result_read"]) != "false" {
			t.Errorf("status %d: %s %d result_read %s", code, doc.Outcome, doc.ExitStatus, keys["result_read"])
		}
	}
	h := newHarness(t) // no result file at all is another thing: the red status stands
	h.podSays(10, nil)
	if doc, _ := h.test(); doc.Outcome != "suite_red" {
		t.Errorf("a red status with no result file is %s", doc.Outcome)
	}
}

// The document says what the pod wrote as it wrote it: a tree or base of any type, a whole number as a decimal, the
// readings in their order, and a run that was never short of a pod is not unfit.
func TestTheDocumentReportsWhatThePodWroteAsItWroteIt(t *testing.T) {
	cases := []struct {
		name   string
		change map[string]any
		key    string
		want   string
	}{
		{"a tree that is no text", map[string]any{"tree": 5}, "tree", `5`},
		{"a base that is a list", map[string]any{"base": []any{1, "a"}}, "base", `[1,"a"]`},
		{"an empty tree", map[string]any{"tree": ""}, "tree", `""`},
		{"no tree", map[string]any{"tree": nil}, "tree", `null`},
		{"a rerun time as a decimal", map[string]any{"rerun_s": json.Number("61.0")}, "rerun_s", `61.0`},
		{"a rerun time as a whole number", map[string]any{"rerun_s": 61}, "rerun_s", `61`},
		{"a rerun time too big for a float's integers", map[string]any{"rerun_s": json.Number("1000000000000000000000000000000")}, "rerun_s", `1000000000000000000000000000000`},
		{"the readings in the order of the report, each as written",
			map[string]any{"cpu": map[string]any{"usable": json.Number("4.0"), "cpu_count": 8, "load": 0.5}, "workers": 3, "load_end": json.Number("1.0")},
			"pod", `{"usable":4.0,"cpus":8,"workers":3,"load_start":0.5,"load_end":1.0}`},
		{"no reading", map[string]any{"cpu": nil}, "pod", `{}`},
		{"a run that had a pod is not unfit", nil, "unfit_stop", `false`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t)
			h.podSays(18, passResult(c.change))
			_, keys := h.test() // a tree that is no commit id does not count, and is reported as it is
			if string(keys[c.key]) != c.want {
				t.Fatalf("%s is %s, want %s", c.key, keys[c.key], c.want)
			}
		})
	}
}

// A known-flaky entry that ran out is an object with its test and last day as text: keys match exactly, the entry may
// have others, and anything else is left out of the report, said once.
func TestAnExpiredEntryNeedsItsTestAndLastDayAsExactKeys(t *testing.T) {
	cases := []struct {
		name    string
		expired any
		want    string
	}{
		{"an entry", []any{map[string]any{"test": "t::a", "expired": "2026-12-01"}}, `[{"expired":"2026-12-01","test":"t::a"}]`},
		{"an entry with another key", []any{map[string]any{"test": "t::a", "expired": "2026-12-01", "note": 1}}, `[{"expired":"2026-12-01","note":1,"test":"t::a"}]`},
		{"keys of another case", []any{map[string]any{"Test": "t::a", "EXPIRED": "2026-12-01"}}, `[]`},
		{"a null entry", []any{nil}, `[]`},
		{"an entry with a number for its test", []any{map[string]any{"test": 1, "expired": "x"}}, `[]`},
		{"an entry with no last day", []any{map[string]any{"test": "t::a"}}, `[]`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t)
			h.podSays(18, passResult(map[string]any{"flaky_expired": c.expired}))
			doc, keys := h.test()
			if doc.Outcome != "tested" || string(keys["flaky_expired"]) != c.want {
				t.Fatalf("flaky_expired is %s, want %s", keys["flaky_expired"], c.want)
			}
		})
	}
	if got := ExpiredWords(json.RawMessage(`[{"test":"a","TEST":"b","expired":"d"}]`)); !strings.Contains(got, "`a` (last day d)") {
		t.Errorf("the words name %q", got)
	}
}

// The cost is the amount to 3 decimals, rounded as Python rounds the decimal text (half to even), and always a decimal.
func TestTheCostIsRoundedAndWrittenAsThePythonJobDid(t *testing.T) {
	cases := []struct {
		usd  float64
		want string
	}{{0, "0.0"}, {1, "1.0"}, {0.0004, "0.0"}, {0.12351, "0.124"}, {0.9996, "1.0"}, {0.0625, "0.062"}, {0.1875, "0.188"}, {1234.5678, "1234.568"}, {0.0005, "0.001"}}
	for _, c := range cases {
		b, _ := json.Marshal(RoundDollars(c.usd))
		if string(b) != c.want {
			t.Errorf("%v is %s, want %s", c.usd, b, c.want)
		}
	}
}

// The static checks' output is cut in characters, its line ends are \n, and what is cut and trimmed is Python's
// white space; none kept is an empty text, never null.
func TestTheStaticExcerptIsCutInCharactersWithPythonsWhiteSpace(t *testing.T) {
	cut := "\n... (cut; the whole output is static.out on ci-logs)"
	cases := []struct{ name, text, want string }{
		{"short", "ruff: 3 new\n", "ruff: 3 new"},
		{"exactly the limit", strings.Repeat("a", 3000), strings.Repeat("a", 3000)},
		{"over it", strings.Repeat("a", 3001), strings.Repeat("a", 3000) + cut},
		{"two-byte characters count once", strings.Repeat("é", 3000), strings.Repeat("é", 3000)},
		{"over it in two-byte characters", strings.Repeat("é", 3001), strings.Repeat("é", 3000) + cut},
		{"windows line ends", "a\r\nb\rc", "a\nb\nc"},
		{"white space before the cut", strings.Repeat("a", 2990) + strings.Repeat(" ", 20) + "bbbb", strings.Repeat("a", 2990) + cut},
		{"an information separator is white space", "\x1c\x1dx\x1e", "x"},
		{"nothing", "", ""},
	}
	for _, c := range cases {
		if got := staticExcerpt(c.text); got != c.want {
			t.Errorf("%s: %.40q... (%d bytes), want %.40q... (%d bytes)", c.name, got, len(got), c.want, len(c.want))
		}
	}
	h := newHarness(t)
	h.podSays(13, passResult(map[string]any{"outcome": "static_red", "static_rc": 1, "tree": nil}))
	doc, _ := h.test()
	if doc.Outcome != "static_red" || doc.StaticFindings == nil || *doc.StaticFindings != "" {
		t.Errorf("a static_red with no output kept says %v, want an empty text", doc.StaticFindings)
	}
}

// A run that stopped before it asked for a pod was not short of one: the Python job said so in the same document.
func TestARunStoppedBeforeAPodIsNotUnfit(t *testing.T) {
	h := newHarness(t)
	h.prepErr = &Stopped{Outcome: "stopped", Reason: "the clone failed"}
	doc, keys := h.test()
	if doc.Outcome != "stopped" || string(keys["unfit_stop"]) != "false" {
		t.Errorf("%s unfit_stop %s", doc.Outcome, keys["unfit_stop"])
	}
}

// The scope code's output is read by exact key names and types, as the Python job read it: "KEY" is no "key", a null is
// no boolean and no list, and a null among the tests is no test.
func TestTheScopeOutputIsReadByExactKeysAndTypes(t *testing.T) {
	cases := []struct {
		name, out string
		ok        bool
	}{
		{"a good answer", `{"key":"a+b","tests":["t/a"],"uncovered":"","static":true}`, true},
		{"a key of another case", `{"KEY":"none","tests":[],"uncovered":"","static":false}`, false},
		{"a key that is null", `{"key":null,"tests":[],"uncovered":"","static":true}`, false},
		{"static is null", `{"key":"a","tests":[],"uncovered":"","static":null}`, false},
		{"static is a number", `{"key":"a","tests":[],"uncovered":"","static":1}`, false},
		{"no tests", `{"key":"a","uncovered":"","static":true}`, false},
		{"tests is null", `{"key":"a","tests":null,"uncovered":"","static":true}`, false},
		{"a null among the tests", `{"key":"a","tests":[null],"uncovered":"","static":true}`, false},
		{"a test with a space", `{"key":"a","tests":["t a"],"uncovered":"","static":true}`, false},
		{"not an object", `["a"]`, false},
	}
	for _, c := range cases {
		e := Env{Settings: Settings{ScopeCommand: []string{"scope"}, ScopeUser: "scoper", Limits: Limits{Scope: 5}},
			Host: Host{EUID: func() int { return 1000 }, Lookup: func(string) (int, bool) { return 0, false }},
			Run:  func(context.Context, Command) Result { return Result{Stdout: c.out} }}
		_, err := e.RunScopeCode(context.Background(), t.TempDir(), baseSHA, mergeID)
		if (err == nil) != c.ok {
			t.Errorf("%s: %v, want ok %v", c.name, err, c.ok)
		}
	}
}

// A stop that was no cost has no cost in its document (the Python job wrote one only when something was paid), and a
// stop before any scope was worked out says the scope's default, full.
func TestAStopWithNoCostHasNoCostAndAStopBeforeTheScopeSaysFull(t *testing.T) {
	h := newHarness(t)
	h.leased = Leased{Report: lease.Report{End: lease.EndNoPod}}
	h.rentErr = stopped("no pod was free")
	doc, keys := h.test()
	if doc.Outcome != "stopped" || string(keys["cost_usd"]) != "null" {
		t.Errorf("a free stop says %s cost %s", doc.Outcome, keys["cost_usd"])
	}
	h = newHarness(t)
	h.prepared = Prepared{Request: h.prepared.Request}
	h.prepErr = stopped("the clone failed")
	doc, keys = h.test()
	if string(keys["scope"]) != `"full"` || string(keys["selected_tests"]) != `[]` || string(keys["scope_uncovered"]) != `""` || string(keys["scope_note"]) != `""` {
		t.Errorf("scope %s %s %s %s", keys["scope"], keys["selected_tests"], keys["scope_uncovered"], keys["scope_note"])
	}
}

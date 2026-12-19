package queue

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
)

var markers = Markers{Result: "acme-landing", Soak: "acme-soak", Review: "acme-review", LandingBot: bot, SessionBot: "acme-dev[bot]"}

func parse(t *testing.T, doc string) Result {
	t.Helper()
	r, err := ParseResult([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func comment(login, body string) githubapp.Comment {
	return githubapp.Comment{Login: login, Body: body, CreatedAt: t0}
}

// One full example of each comment, as the Python wrote it: the owner reads these and so do the readers of old ones.
func TestAPassedResultCommentIsTheFullTextWithItsMarker(t *testing.T) {
	r := parse(t, `{"outcome":"tested","message":"hi","commit":"`+strings.Repeat("a", 40)+`","run_id":"20261219-101010-ab","kind":"pod","scope":"full",
	  "scope_uncovered":"scope code failed: x","cost_usd":0.5,"approved_head":"`+strings.Repeat("b", 40)+`","test_status":"success",
	  "pod":{"usable":4,"cpus":8,"workers":3,"load_start":0.5,"load_end":1.25},"fitness":{"free":6.0,"slowdown":1.1},
	  "measures":{"net_tests":3,"tests_per_code_line":1.5,"bring_up_s":40.4,"suite_s":200,"fixture_share":0.256},
	  "failed_tests":["t/a.py::x"],"cause":["load or timing","a timeout"],"flaky_expired":[{"test":"t1","expired":"2026-01-01"}]}`)
	want := "**Tests passed**\n\n- hi\n- Trial merge `aaaaaaa` was tested; it is not on `main`\n- Run: `20261219-101010-ab` (pod)\n" +
		"- Scope: full (scope code failed: x)\n- Cost: $0.50\n- Pod:\n  - 4 of 8 CPUs usable\n  - 3 workers\n  - load 0.5 at start, 1.25 at end\n" +
		"  - 6 host CPUs free\n  - CPU test 1.1x\n- Measures:\n  - +3 tests\n  - 1.5 test lines per code line\n  - pod start-up 40 s\n  - suite 200 s\n" +
		"  - set-up 26% of test time\n- Failed tests:\n  - `t/a.py::x`\n- Cause: load or timing (a timeout)\n" +
		"- Known-flaky entries that expired and no longer excuse a failure: `t1` (last day 2026-01-01)\n\n" +
		`<!-- acme-landing: {"run_id": "20261219-101010-ab", "cost_usd": 0.5, "approved_head": "` + strings.Repeat("b", 40) + `", "test_status": "success"} -->`
	if got := ResultComment(r, Prior{}, markers, "main"); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestAFailedResultCommentNamesWhatFailedAndWhy(t *testing.T) {
	r := parse(t, `{"outcome":"static_red","message":"the static checks found something","run_id":"rid","kind":"pod","scope":"none","scope_note":"prose only",
	  "cost_usd":1.0,"static_findings":"a.py:1 bad\nb.py:2 worse\r\nlast","cause":["unclassified","x"],"flaky_accepted":["t/a"],"rerun_passed":["t/b"],
	  "rerun_failed":["t/c"],"unfit_stop":true,"failed_starts":[{"provider":"acme","why":"too slow"},{"why":"no capacity"}],
	  "pods":[{"provider":"acme","card":"Card A","ended":"unfit"}],"approved_head":"h","test_status":"failure","ci_logs":"jobs/rid.json","measures":null}`)
	want := "**Not landed (static_red)**\n\n- the static checks found something\n- Run: `rid` (pod)\n- Scope: none (prose only)\n- Cost: $1.00\n" +
		"- Pod dropped: acme Card A (too slow)\n- Pod dropped: the pool (no capacity)\n" +
		"- Stopped, not red: no pod fit the suite. This PR is not tried again at this head and approval; approve it again, or push, to try again.\n" +
		"- ci-logs: jobs/rid.json\n- Measures:\n  - tests not counted (the branch's commits were not found)\n  - pod times not known (no timing log or the pod did not run)\n" +
		"- Static checks:\n  ```\n  a.py:1 bad\n  b.py:2 worse\n  last\n  ```\n" +
		"- Cause: unclassified. The fix's commit adds a label line to tools/quality_causes.toml.\n" +
		"- Accepted as known flaky (`accept-flaky-tests`):\n  - `t/a`\n- Failed, then passed on the rerun:\n  - `t/b`\n- Failed on the rerun too:\n  - `t/c`\n\n" +
		`<!-- acme-landing: {"run_id": "rid", "cost_usd": 1.0, "approved_head": "h", "test_status": "failure"} -->`
	if got := ResultComment(r, Prior{}, markers, "main"); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestALandedCommentCarriesTheReleaseAndTheTotalCostOfThePR(t *testing.T) {
	r := Result{Outcome: "landed", Commit: &head, Target: "main", Release: &ReleaseEntry{Tag: "acme-v1.2.3"}, ApprovedHead: &base}
	prior := Prior{Comments: []githubapp.Comment{
		comment(bot, "x\n\n<!-- acme-landing: {\"run_id\": \"r1\", \"cost_usd\": 0.25, \"approved_head\": \"h\"} -->"),
		comment("acme-dev[bot]", "review\n<!-- acme-review: {\"run_id\": \"c1\", \"cost_usd\": 0.4, \"model_usd\": 0.3, \"head\": \"h\"} -->"),
		comment("someone", "<!-- acme-landing: {\"run_id\": \"r9\", \"cost_usd\": 9.0} -->"),
		comment(bot, "<!-- acme-soak: {\"run_id\": \"s1\", \"cost_usd\": 0.1, \"head\": \"h\"} -->"),
		comment(bot, "<!-- acme-landing: {\"cost_usd\": \"bad\"} -->"),
		comment(bot, "cut <!-- acme-landing: {\"run_id\""),
	}}
	want := "**Landed**\n\n- Landed as `aaaaaaa` on `main`\n- Released as `acme-v1.2.3`\n" +
		"- Total cost of this PR: $1.05 (review pods $0.40, review model $0.30, landings $0.35; 2 markers not read)\n\n" +
		`<!-- acme-landing: {"run_id": null, "cost_usd": null, "approved_head": "` + base + `"} -->`
	if got := ResultComment(r, prior, markers, "main"); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	if got := ResultComment(r, Prior{Unread: true}, markers, "main"); !strings.Contains(got, "- Total cost of this PR: not read\n") {
		t.Fatalf("comments that could not be read: %s", got)
	}
	// This landing's own cost counts once, and a review marker counts only from the two bots.
	r.CostUSD = &Cost{USD: 2}
	line := TotalCostLine(r.CostUSD, Prior{Comments: prior.Comments[:2]}, markers)
	if line != "- Total cost of this PR: $2.95 (review pods $0.40, review model $0.30, landings $2.25)" {
		t.Fatalf("total cost line: %s", line)
	}
}

func TestAWaitingCommentIsSaidOncePerOwnerDecision(t *testing.T) {
	if got := WaitingComment("auto-merge is off"); got != "Waiting: auto-merge is off." {
		t.Fatal(got)
	}
	cases := []struct {
		name  string
		login string
		since time.Time
		want  bool
	}{
		{"said", bot, time.Time{}, true},
		{"said after the owner's decision", bot, at(4), true},
		{"said before the owner's newest decision", bot, at(6), false},
		{"said by someone else", "someone", time.Time{}, false},
	}
	for _, tc := range cases {
		said := []githubapp.Comment{{Login: tc.login, Body: " Waiting: auto-merge is off.\n", CreatedAt: at(5)}}
		if got := AlreadySaid("auto-merge is off", said, bot, tc.since); got != tc.want {
			t.Errorf("%s: %v", tc.name, got)
		}
	}
}

func TestAResultCommentIsReadBackToItsOutcomeAndCause(t *testing.T) {
	cases := []struct {
		doc     string
		outcome string
		cause   string
	}{
		{`{"outcome":"landed"}`, "landed", ""},
		{`{"outcome":"landed_red"}`, "landed_red", ""},
		{`{"outcome":"tested","test_status":"success"}`, "tested", ""},
		{`{"outcome":"verified"}`, "verified", ""},
		{`{"outcome":"unknown"}`, "unknown", ""},
		{`{"outcome":"suite_red","cause":["load or timing","a timeout"]}`, "suite_red", "load or timing"},
		{`{"outcome":"tested","test_status":"error"}`, "result_unreadable", ""},
	}
	for _, tc := range cases {
		outcome, cause := ResultOutcome(ResultComment(parse(t, tc.doc), Prior{}, markers, "main"))
		if outcome != tc.outcome || cause != tc.cause {
			t.Errorf("%s: read back %q, %q", tc.doc, outcome, cause)
		}
	}
	if outcome, cause := ResultOutcome("Waiting: a reason."); outcome != "" || cause != "" {
		t.Errorf("a waiting comment is no result: %q %q", outcome, cause)
	}
}

func TestTheMarkerKeepsAWholeCostWholeAndIsValidJSON(t *testing.T) {
	for doc, want := range map[string]string{`{"cost_usd":0}`: `"cost_usd": 0,`, `{"cost_usd":1.0}`: `"cost_usd": 1.0,`, `{"cost_usd":0.0001}`: `"cost_usd": 0.0001,`, `{"cost_usd":0.00001}`: `"cost_usd": 1e-05,`} {
		got := ResultComment(parse(t, doc), Prior{}, markers, "main")
		if !strings.Contains(got, want) {
			t.Errorf("%s: %s", doc, got)
		}
		inner := got[strings.Index(got, "{\"run_id\""):strings.LastIndex(got, " -->")]
		var fields map[string]any
		if err := json.Unmarshal([]byte(inner), &fields); err != nil {
			t.Errorf("%s: marker %q: %v", doc, inner, err)
		}
	}
}

// Python's json.dumps escapes every character outside printable ASCII (a pair for one beyond the first plane), and the
// readers of old comments were written for that.
func TestTheMarkerEscapesWhatPythonEscaped(t *testing.T) {
	r := parse(t, `{"run_id":"run-é-日本-🙂-\u007f-\"-\\-\n-<&>","cost_usd":0.5}`)
	got := ResultComment(r, Prior{}, markers, "main")
	want := `"run_id": "run-\u00e9-\u65e5\u672c-\ud83d\ude42-\u007f-\"-\\-\n-<&>"`
	if !strings.Contains(got, want) {
		t.Errorf("the marker is %q, want it to hold %s", got[strings.Index(got, "<!-- acme-landing"):], want)
	}
}

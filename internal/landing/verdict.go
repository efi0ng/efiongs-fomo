package landing

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// THE RESULT CONTRACT. A pod's result.json is judged by Uncounted alone: for a green claim (tested, verified) and for a
// verdict (the job's result_read, which a daemon reads). A result counts only when all four hold; one that does not is
// reported as the red or unreadable run it is, with the reason, and is never green and never a verdict.
//  1. It is a result (ResultProblem): the types.
//  2. Its outcome is the exit status's (PodOutcome; with the connection lost, the result's own).
//  3. It is of the run's pins: branch_head is the pinned head, base the pinned target and, for the target alone, commit
//     the head.
//  4. Its figures fit its outcome (figuresProblem; -1 is "did not run"): tested and verified need static_rc 0 or -1, a
//     suite_rc of 0 (or above 0 with every failure excused), gate_rc 0, a commit (tested: and the merge's tree);
//     static_red needs static_rc above 0; suite_red a suite_rc above 0 with a failure not excused; gate_red a gate_rc
//     not 0. A rerun's results need the rerun's exit status. The other outcomes need no figures; they are no verdict.
//
// Every other field only reports: it is checked for shape, anything malformed is left out with one line saying so, and
// it never changes the outcome.

// RedOutcomes are the runs that finished and failed; the others did not run to a verdict. GreenOutcomes finished
// green: the exit status, the result and the pins must agree.
var (
	RedOutcomes   = []string{"suite_red", "gate_red", "static_red"}
	GreenOutcomes = []string{"landed", "verified", "tested"}
)

// rerunTestsFailed is the test runner's status for "some tests failed": the only failed rerun that may be excused.
const rerunTestsFailed = 1

// maxMerges is the retry count an older record may hold; the pod of this job never merges twice.
const maxMerges = 1

var treeID = regexp.MustCompile(`^[0-9a-f]{40}$`)

// Pins is what a run was pinned to: Head, the pull request's commit; Target, the base commit the scope used and the pod
// merges; Alone when the branch is the target (a whole-suite run: the merge is the head).
type Pins struct {
	Head, Target string
	Alone        bool
}

// podResult is a parsed result.json whose types ResultProblem has checked.
type podResult map[string]json.RawMessage

// parsePodResult is the result in raw, or nil when raw is no object (null, the string "unreadable", a list).
func parsePodResult(raw json.RawMessage) podResult {
	var doc podResult
	if json.Unmarshal(raw, &doc) != nil || doc == nil {
		return nil
	}
	return doc
}

func (r podResult) text(name string) string {
	var s string
	if json.Unmarshal(r[name], &s) != nil {
		return ""
	}
	return s
}

// number is the integer called name; ok is false when it is absent.
func (r podResult) number(name string) (n int, ok bool) {
	if raw, has := r[name]; has && !isNull(raw) && json.Unmarshal(raw, &n) == nil { // null would unmarshal as 0
		return n, true
	}
	return 0, false
}

// rc is an exit status, def when the result has none.
func (r podResult) rc(name string, def int) int {
	if n, ok := r.number(name); ok {
		return n
	}
	return def
}

func (r podResult) list(name string) []string {
	l, _ := stringList(r[name])
	return l
}

// failuresExcused is true when every test the suite failed passed on the rerun or is accepted as known flaky, and the
// rerun, if it failed, failed only on accepted tests. Some excusing test is needed: a red suite with no failed test
// named stays red.
func (r podResult) failuresExcused() bool {
	if raw, has := r[suiteExcused]; has { // the landing judged this suite itself (judgeByLanding)
		return string(raw) == "true"
	}
	passed, accepted, rerunFailed := r.list("rerun_passed"), r.list("flaky_accepted"), r.list("rerun_failed")
	rc, hasRC := r.number("rerun_rc")
	if hasRC && rc != 0 && rc != rerunTestsFailed { // a timeout, a crash or an internal error did not finish judging tests
		return false
	}
	if hasRC && rc == rerunTestsFailed && len(rerunFailed) == 0 { // it failed and says on what: nothing
		return false
	}
	for _, t := range append(r.list("failed_tests"), rerunFailed...) {
		if !slices.Contains(passed, t) && !slices.Contains(accepted, t) {
			return false
		}
	}
	return len(passed) > 0 || len(accepted) > 0
}

// isRed is true when the result says the run was not green: a red outcome, a failed static check or gate, or a failed
// suite whose failures the rerun and the known-flaky list did not excuse between them.
func (r podResult) isRed() bool {
	return slices.Contains(RedOutcomes, r.text("outcome")) || r.rc("static_rc", -1) > 0 || r.rc("gate_rc", -1) > 0 ||
		(r.rc("suite_rc", -1) > 0 && !r.failuresExcused())
}

func (r podResult) staticPassed() bool { n := r.rc("static_rc", -2); return n == 0 || n == -1 }

func (r podResult) suiteGreen() bool {
	n, ok := r.number("suite_rc")
	return ok && (n == 0 || (n > 0 && r.failuresExcused()))
}

// figure is one thing an outcome's result must say.
type figure struct {
	need string
	ok   func(podResult) bool
}

func passedFigures() []figure {
	return []figure{
		{"static_rc 0 or -1", podResult.staticPassed},
		{"suite_rc 0 or every failure excused", podResult.suiteGreen},
		{"gate_rc 0", func(r podResult) bool { n, ok := r.number("gate_rc"); return ok && n == 0 }},
		{"a commit", func(r podResult) bool { return r.text("commit") != "" }},
	}
}

func above0(name string) func(podResult) bool {
	return func(r podResult) bool { n, ok := r.number(name); return ok && n > 0 }
}

// figuresFor is what each outcome's figures must say; an outcome not here needs nothing.
func figuresFor(outcome string) []figure {
	switch outcome {
	case "landed", "verified":
		return passedFigures()
	case "tested": // the tree GitHub's merge must reproduce
		return append(passedFigures(), figure{"the tested tree (40 hex digits)", func(r podResult) bool { return treeID.MatchString(r.text("tree")) }})
	case "static_red":
		return []figure{{"static_rc above 0", above0("static_rc")}}
	case "suite_red":
		return []figure{{"static_rc 0 or -1", podResult.staticPassed},
			{"suite_rc above 0 with a failure not excused", func(r podResult) bool { return above0("suite_rc")(r) && !r.failuresExcused() }}}
	case "gate_red":
		return []figure{{"static_rc 0 or -1", podResult.staticPassed}, {"suite_rc 0 or every failure excused", podResult.suiteGreen},
			{"gate_rc not 0", func(r podResult) bool { return r.rc("gate_rc", -1) != 0 }}}
	}
	return nil
}

func (r podResult) figuresProblem() string {
	if len(r.list("rerun_passed"))+len(r.list("rerun_failed")) > 0 {
		if _, ok := r.number("rerun_rc"); !ok {
			return "it names rerun results without the rerun's exit status"
		}
	}
	outcome := r.text("outcome")
	for _, f := range figuresFor(outcome) {
		if !f.ok(r) {
			return fmt.Sprintf("a %s result needs %s", outcome, f.need)
		}
	}
	return ""
}

func short(s string) string {
	if s == "" {
		return "none"
	}
	return s[:min(7, len(s))]
}

// bindingProblem is why the result is not of the commits the run was pinned to, or "".
func (r podResult) bindingProblem(p Pins) string {
	if raw, has := r["merges"]; has {
		if n, ok := r.number("merges"); !ok || n < 0 || n > maxMerges {
			return fmt.Sprintf("its merges is %s, not a retry count the pod writes (0 to %d)", raw, maxMerges)
		}
	}
	wanted := [][2]string{{"branch_head", p.Head}, {"base", p.Target}}
	if p.Alone {
		wanted = append(wanted, [2]string{"commit", p.Head})
	}
	for _, w := range wanted {
		if w[1] == "" || r.text(w[0]) != w[1] {
			return fmt.Sprintf("its %s is %s, not the pinned %s", w[0], short(r.text(w[0])), short(w[1]))
		}
	}
	return ""
}

// Uncounted is why the pod's result (raw: its result.json as written, null or the string "unreadable") does not count,
// or "" when it does: it is a result, its outcome is named (the exit status's), it is of the pins, its figures fit.
func Uncounted(named string, raw json.RawMessage, pins Pins) string {
	result := parsePodResult(raw)
	if result == nil {
		return "the pod left no result"
	}
	if problem := ResultProblem(raw); problem != "" {
		return problem
	}
	if got := result.text("outcome"); got != named {
		return fmt.Sprintf("it says %s, the exit status %s", got, named)
	}
	if problem := result.bindingProblem(pins); problem != "" {
		return problem
	}
	return result.figuresProblem()
}

// outcomeOf is the outcome an exit status of the pod script names; an unknown one is a failed setup, as nothing else is
// expected to end the script.
func outcomeOf(code int) string {
	for _, name := range sortedOutcomes() {
		if ExitCodes[name] == code {
			return name
		}
	}
	return "setup_failed"
}

// validResult is the result when it is one (ResultProblem finds nothing), else nil.
func validResult(raw json.RawMessage) podResult {
	if result := parsePodResult(raw); result != nil && ResultProblem(raw) == "" {
		return result
	}
	return nil
}

// isUnreadable is the word the pod steps leave for a result.json that is there but is no result.
func isUnreadable(raw json.RawMessage) bool {
	var word string
	return isText(raw) && json.Unmarshal(raw, &word) == nil && word == Unreadable
}

// PodOutcome is the outcome of a pod run: the exit status's (code nil: the connection was lost, so the result's own, or
// with neither setup_failed). A green one stands only when a valid result says the same, else it is result_unreadable;
// a red status keeps its red outcome whatever a valid result says, but a result that is there and unreadable (Unreadable)
// makes the run result_unreadable whatever the status.
func PodOutcome(code *int, raw json.RawMessage) string {
	if isUnreadable(raw) { // a result.json that is no result: the run's end is unknown whatever the status says
		return "result_unreadable"
	}
	result := validResult(raw)
	named := "setup_failed"
	switch {
	case code != nil:
		named = outcomeOf(*code)
	case result != nil:
		named = result.text("outcome")
	}
	if slices.Contains(GreenOutcomes, named) && (result == nil || result.text("outcome") != named) {
		return "result_unreadable"
	}
	return named
}

// ConfirmedOutcome is the outcome the job reports for the pod's (outcome) once the result has been judged (problem is
// Uncounted's answer): green stands only for a result that counts, else the run is result_unreadable. This job lands
// nothing, so a pod that says it landed is no counted test.
func ConfirmedOutcome(outcome string, raw json.RawMessage, problem string, say func(string)) string {
	result := validResult(raw)
	red := slices.Contains(RedOutcomes, outcome) || (result != nil && result.isRed())
	switch {
	case outcome == "landed":
		say("The pod reported a push in a test of a pull request; it is not a counted test result.")
		return "result_unreadable"
	case slices.Contains(GreenOutcomes, outcome) && (red || problem != ""):
		return "result_unreadable"
	}
	return outcome
}

// reporting is what only reports in a result, each part valid or its default.
type reporting struct {
	FlakyExpired json.RawMessage // a list of {test, expired}; [] by default
	RerunS       json.RawMessage // a number as the pod wrote it; nil when there is none
	Base         string          // the base, when it is text: what the run's figures are measured from
	Pod          json.RawMessage // the readings as an object of numbers as the pod wrote them, in the order the report shows them
	Notes        []string
}

// podReadings are the readings a result's report keeps, in their order, and where each is in the result: a name of the
// result, or a name inside its cpu object.
var podReadings = []struct{ key, in, name string }{{"usable", "cpu", "usable"}, {"cpus", "cpu", "cpu_count"}, {"workers", "", "workers"},
	{"load_start", "cpu", "load"}, {"load_end", "", "load_end"}}

// reportingFields reads the reporting parts of a valid result: a malformed one is left out and said in a note.
func reportingFields(r podResult) reporting {
	out := reporting{FlakyExpired: json.RawMessage("[]")}
	note := func(name string) {
		out.Notes = append(out.Notes, fmt.Sprintf("The pod's result has a malformed %s; it is left out of the report.", name))
	}
	if raw, has := r["flaky_expired"]; has && !isNull(raw) {
		if _, ok := expiredEntries(raw); ok {
			out.FlakyExpired = raw
		} else {
			note("flaky_expired")
		}
	}
	if raw, has := r["rerun_s"]; has && !isNull(raw) {
		if isNumber(raw) {
			out.RerunS = raw
		} else {
			note("rerun_s")
		}
	}
	if raw, has := r["base"]; has && !isNull(raw) {
		if json.Unmarshal(raw, &out.Base) != nil {
			note("base")
		}
	}
	var cpu map[string]json.RawMessage
	if json.Unmarshal(r["cpu"], &cpu) != nil {
		cpu = nil
	}
	var pod []string
	for _, reading := range podReadings {
		raw := r[reading.name]
		if reading.in != "" {
			raw = cpu[reading.name]
		}
		if isNumber(raw) {
			pod = append(pod, fmt.Sprintf("%q:%s", reading.key, raw))
		}
	}
	out.Pod = json.RawMessage("{" + strings.Join(pod, ",") + "}")
	for _, name := range []string{"cpu", "workers", "load_end"} {
		if raw, has := r[name]; has && !isNull(raw) && len(pod) == 0 {
			out.Notes = append(out.Notes, "The pod's result has a malformed CPU reading; it is left out of the report.")
			break
		}
	}
	return out
}

// isNumber is a JSON number (never a bool or text).
func isNumber(raw json.RawMessage) bool {
	raw = bytes.TrimSpace(raw)
	var n float64
	return len(raw) > 0 && (raw[0] == '-' || raw[0] >= '0' && raw[0] <= '9') && json.Unmarshal(raw, &n) == nil
}

// words are what a run says of how it ended, by outcome; {target} is the target branch.
var outcomeWords = map[string]string{
	"landed":         "landed: the suite was green and {target} was fast-forwarded",
	"suite_red":      "NOT landed: the suite failed on the pod",
	"gate_red":       "NOT landed: the timing gate failed (tests over their time budget)",
	"static_red":     "NOT landed: the static checks found something new or could not run (see the report); the suite did not run",
	"master_moved":   "NOT landed: {target} kept moving; approve again when it is quiet",
	"merge_conflict": "NOT landed: the branch does not merge into {target}; merge {target} into the branch, submit it again and approve the new head",
	"git_failed":     "NOT landed: a git step on the pod failed (see the output)",
	"head_moved":     "NOT landed: the branch moved after the commit that was approved; nothing of the newer commit was landed",
	"setup_failed":   "NOT landed: the pod could not be set up (see the output); no tests ran",
	"verified":       "verified: the suite was green on the merge; nothing was pushed to {target}",
	"tested":         "tested: the checks passed on the trial merge; nothing was pushed to {target}",
	"unconfirmed":    "NOT landed: the pod said it landed, but {target} on origin has no merge of the branch's commit (or the pod left no readable result); check git log origin/{target}",
}

const unreadableWords = "OUTCOME UNKNOWN: the pod's result could not be read, so {target} may or may not have been updated; check the run on ci-logs (and git log origin/{target}) before landing again"

// OutcomeWords is the sentence for an outcome on a target.
func OutcomeWords(outcome, target string) string {
	text := outcomeWords[outcome]
	if outcome == "result_unreadable" {
		text = unreadableWords
	}
	return strings.ReplaceAll(text, "{target}", target)
}

// ExpiredWords is the line said for failures on known-flaky entries that ran out; "" for none.
func ExpiredWords(raw json.RawMessage) string {
	entries, ok := expiredEntries(raw)
	if !ok || len(entries) == 0 {
		return ""
	}
	named := make([]string, len(entries))
	for i, e := range entries {
		named[i] = fmt.Sprintf("`%s` (last day %s)", e[0], e[1])
	}
	return "Known-flaky entries that expired and no longer excuse a failure: " + strings.Join(named, ", ")
}

// expiredEntries are the (test, last day) of each known-flaky entry that ran out; ok is false unless every entry is an
// object with both as text. Keys match exactly and the entry may have others.
func expiredEntries(raw json.RawMessage) (entries [][2]string, ok bool) {
	var items []map[string]json.RawMessage
	if json.Unmarshal(raw, &items) != nil || items == nil {
		return nil, false
	}
	for _, item := range items {
		var test, expired string
		if !isText(item["test"]) || !isText(item["expired"]) || json.Unmarshal(item["test"], &test) != nil || json.Unmarshal(item["expired"], &expired) != nil {
			return nil, false
		}
		entries = append(entries, [2]string{test, expired})
	}
	return entries, true
}

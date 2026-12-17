package quality

import (
	"fmt"
	"slices"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/linear"
)

// MeasureKeys are the figures of one landing, in the order they print.
var MeasureKeys = []string{"net_tests", "test_lines", "code_lines", "tests_per_code_line", "bring_up_s", "suite_s", "fixture_share"}

// PodTime is a pod run's time figures; a figure that could not be found is nil.
type PodTime struct {
	BringUp, Suite linear.Number // empty: not known
	FixtureShare   *float64
}

// PodFigures are the pod's bring-up and suite wall time from its result.json and the share of all test time that is
// fixture set-up and teardown, from its timing log (empty: none). The pod writes 0 for a time it could not take, so a
// time of 0 or less is unknown; a time that is not a number is an error.
func PodFigures(result *linear.Object, log []TestTime) (PodTime, error) {
	var p PodTime
	for _, f := range []struct {
		key string
		to  *linear.Number
	}{{"setup_s", &p.BringUp}, {"suite_s", &p.Suite}} {
		switch v := result.Get(f.key).(type) {
		case nil:
		case linear.Number:
			if v.Float() > 0 {
				*f.to = v
			}
		default:
			return PodTime{}, fmt.Errorf("%s is not a number", f.key)
		}
	}
	p.FixtureShare = FixtureShare(log)
	return p, nil
}

// FixtureShare is the set-up and teardown seconds over all the tests' seconds, rounded to 3 places; nil without a log or
// without any time in it.
func FixtureShare(log []TestTime) *float64 {
	var calls, fixtures []float64
	for _, t := range log {
		calls = append(calls, t.Call)
		fixtures = append(fixtures, t.Setup+t.Teardown)
	}
	call, fixture := pySum(calls), pySum(fixtures)
	if len(log) == 0 || call+fixture == 0 {
		return nil
	}
	v := pyRound(fixture/(call+fixture), 3)
	return &v
}

// LandingArgs is one landing: the clone and what its branch changed, and the pod run's files when there was one.
type LandingArgs struct {
	Root, Base, Head string
	ResultFile       string // the pod's result.json; empty: no pod figures
	LogFile          string // its timing log; empty or unreadable: no set-up share
	OutFile          string // the suite's (or the static checks') output
	Outcome          string // overrides the result's outcome: the one the caller confirmed itself
	RunID            string // default: the result's
	FlakyRef         string // the commit whose known-flaky list counts; default Head
}

// Landing is one landing's figures and, for a red run, its cause: {"measures": {...}, "cause": [name, why] or null}. It
// never fails: a figure it could not find is null, the branch figures survive a failing pod part, and the cause is null
// when the known-flaky list, the diff, the result or the run's output cannot be read.
func (s *Settings) Landing(a LandingArgs) *linear.Object {
	measures := linear.NewObject()
	for _, key := range MeasureKeys {
		measures.Set(key, nil)
	}
	if a.Base != "" && a.Head != "" {
		if d, ok := s.BranchDiff(a.Root, a.Base, a.Head); ok {
			measures.Set("net_tests", d.NetTests())
			measures.Set("test_lines", d.TestLines())
			measures.Set("code_lines", d.CodeLines())
			if v := d.TestsPerCodeLine(); v != nil {
				measures.Set("tests_per_code_line", pyFloat(*v))
			}
		}
	}
	result, resultOK := readResult(a.ResultFile)
	if a.ResultFile != "" && resultOK {
		var log []TestTime
		if text, err := readText(a.LogFile); a.LogFile != "" && err == nil {
			log, _ = ParseLog(text)
		}
		if pod, err := PodFigures(result, log); err == nil {
			if pod.BringUp != "" {
				measures.Set("bring_up_s", pod.BringUp)
			}
			if pod.Suite != "" {
				measures.Set("suite_s", pod.Suite)
			}
			if pod.FixtureShare != nil {
				measures.Set("fixture_share", pyFloat(*pod.FixtureShare))
			}
		}
	}
	report := linear.NewObject()
	report.Set("measures", measures)
	report.Set("cause", nil)
	if resultOK {
		if v, ok := s.landingCause(a, result); ok {
			report.Set("cause", []any{v.Cause, v.Why})
		}
	}
	return report
}

// readResult reads the pod's result; no file is an empty result that is fine, an unreadable one is not.
func readResult(file string) (*linear.Object, bool) {
	if file == "" {
		return linear.NewObject(), true
	}
	text, err := readText(file)
	if err != nil {
		return nil, false
	}
	v, err := linear.Decode(strings.NewReader(text))
	obj, _ := v.(*linear.Object)
	return obj, err == nil && obj != nil
}

// landingCause is the cause of a red run (outcome as given, else the result's); ok is false for a run that is not red or
// whose cause cannot be found.
func (s *Settings) landingCause(a LandingArgs, result *linear.Object) (Verdict, bool) {
	outcome := a.Outcome
	if outcome == "" {
		outcome, _ = result.Get("outcome").(string)
	}
	if !slices.Contains(LandingRed, outcome) {
		return Verdict{}, false
	}
	id := a.RunID
	if id == "" {
		id, _ = result.Get("run_id").(string)
	}
	if !runID.MatchString(id) {
		return Verdict{}, false
	}
	out := ""
	if a.OutFile != "" {
		text, err := readText(a.OutFile)
		if err != nil {
			return Verdict{}, false
		}
		out = text
	}
	ref := a.FlakyRef
	if ref == "" {
		ref = a.Head
	}
	entries, err := s.KnownFlakyAt(a.Root, ref)
	if err != nil {
		return Verdict{}, false
	}
	// With no base or no head nothing is known of what the branch changed: the branch rule is skipped. A diff that
	// cannot be read when both are given leaves the cause out.
	var touched map[string]bool
	if a.Base != "" && a.Head != "" {
		if touched = ChangedFiles(a.Root, a.Base, a.Head); touched == nil {
			return Verdict{}, false
		}
	}
	result.Set("outcome", outcome)
	run := &Run{ID: id, Result: result, Out: out}
	return s.Classify(run, s.FailedTests(run), touched, LastDays(entries), nil), true
}

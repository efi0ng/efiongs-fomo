package quality

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"
)

// The eight causes of a red landing. The names are the Factory's: readers parse them back from the result comment.
const (
	CauseBranch       = "branch-caused"
	CauseLoad         = "load or timing"
	CausePortability  = "portability"
	CauseGate         = "time gate"
	CauseStatic       = "static check"
	CausePod          = "pod trouble"
	CauseTestDefect   = "test defect"
	CauseUnclassified = "unclassified"
)

// Causes lists them; a project's settings and labels may name only these.
var Causes = []string{CauseBranch, CauseLoad, CausePortability, CauseGate, CauseStatic, CausePod, CauseTestDefect, CauseUnclassified}

// Verdict is a red landing's cause and why.
type Verdict struct{ Cause, Why string }

// LoadLabels reads the person's labels (a TOML file of "<run id>" = "<cause>"); no file is no labels, and a cause
// outside the eight is refused by name.
func (s *Settings) LoadLabels(root string) (map[string]string, error) {
	path := filepath.Join(root, filepath.FromSlash(s.CausesLabels))
	labels := map[string]string{}
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return labels, nil
	}
	if _, err := toml.DecodeFile(path, &labels); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	ids := make([]string, 0, len(labels))
	for id := range labels {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if !slices.Contains(Causes, labels[id]) {
			return nil, fmt.Errorf("%s: %q has cause %q; use one of %s", path, id, labels[id], strings.Join(Causes, ", "))
		}
	}
	return labels, nil
}

// FailedTests are the sorted ids of the tests a run failed: failed_tests, flaky_accepted and rerun_passed of its result
// (a test that failed first and passed on the rerun still counts, as an accepted one does), else the failed lines of its
// output. Only ids under the test folder count in the result.
func (s *Settings) FailedTests(run *Run) []string {
	ids := map[string]bool{}
	for _, key := range []string{"failed_tests", "flaky_accepted", "rerun_passed"} {
		list, _ := run.Result.Get(key).([]any)
		for _, v := range list {
			if id, ok := v.(string); ok && strings.HasPrefix(id, s.TestDir+"/") {
				ids[id] = true
			}
		}
	}
	if len(ids) == 0 {
		for _, m := range s.FailedTest.FindAllStringSubmatch(run.Out, -1) {
			ids[m[1]] = true
		}
	}
	out := make([]string, 0, len(ids))
	for id := range ids {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// downloadFailures are the checks whose failed line is a download failure, when every failed line of out is one, else nil.
func (s *Settings) downloadFailures(out string) []string {
	lines := append(strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n"), "")
	var names []string
	for n, line := range lines[:len(lines)-1] {
		if !s.StaticFailed.MatchString(line) {
			continue
		}
		if !s.isDownload(line, lines[n+1]) {
			return nil
		}
		names = append(names, strings.SplitN(line, ":", 2)[0])
	}
	return names
}

func (s *Settings) isDownload(failed, next string) bool {
	for _, d := range s.Downloads {
		if slices.Contains(d.Lines, failed) && d.Then.MatchString(next) {
			return true
		}
	}
	return false
}

// Classify gives a red landing run's cause and why, by the Factory's rules; the first that matches wins:
//
//  1. a person's label for the run;
//  2. a failed time gate;
//  3. a failed static check (they run before the suite, so the branch caused it), unless every failed line is a
//     program's download failing: pod trouble;
//  4. a failing test in a file the branch changed: branch-caused (before load and portability);
//  5. no failing test named: pod trouble;
//  6. every failure on the known-flaky list within its entry's window: load or timing;
//  7. the settings' error-text rules, in their order;
//  8. unclassified.
//
// failed are the run's failed test ids, touched the files its branch changed (nil when unknown), flaky each known-flaky
// test's last day, labels the person's labels. test defect is a label only, never a rule.
func (s *Settings) Classify(run *Run, failed []string, touched map[string]bool, flaky, labels map[string]string) Verdict {
	if cause, ok := labels[run.ID]; ok {
		return Verdict{cause, "labelled"}
	}
	switch run.Outcome() {
	case OutcomeGateRed:
		return Verdict{CauseGate, "the time gate failed"}
	case OutcomeStaticRed:
		if names := s.downloadFailures(run.Out); names != nil {
			return Verdict{CausePod, fmt.Sprintf("the %s download failed", strings.Join(names, " and "))}
		}
		var names []string
		for _, m := range s.StaticFailed.FindAllStringSubmatch(run.Out, -1) {
			names = append(names, m[1])
		}
		if len(names) == 0 {
			return Verdict{CauseStatic, "a static check failed"}
		}
		return Verdict{CauseStatic, strings.Join(names, ", ")}
	}
	if touched != nil {
		for _, test := range failed {
			if touched[strings.SplitN(test, "::", 2)[0]] {
				return Verdict{CauseBranch, "a failing test is in a file the branch changed"}
			}
		}
	}
	if len(failed) == 0 {
		return Verdict{CausePod, "no failing test named"}
	}
	if slices.IndexFunc(failed, func(test string) bool { return flaky[test] < run.Date() }) < 0 {
		return Verdict{CauseLoad, "every failure is on the known-flaky list"}
	}
	text := strings.Join(s.ErrorLine.FindAllString(run.Out, -1), "\n")
	for _, r := range s.ErrorRules {
		if r.Pattern.MatchString(text) {
			return Verdict{r.Cause, r.Reason}
		}
	}
	return Verdict{CauseUnclassified, "no rule matched"}
}

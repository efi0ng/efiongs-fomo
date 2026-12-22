package quality

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// resultHost is the host a result.json beside a log names, "" without one.
func resultHost(logPath string) string {
	text, err := readText(filepath.Join(filepath.Dir(logPath), "result.json"))
	if err != nil {
		return ""
	}
	result, err := ParseResult(text)
	if err != nil {
		return ""
	}
	host, _ := result.Get("host").(string)
	return host
}

// LatestLog is the newest timing log (by name) in the settings' timing folder under root.
func (s *Settings) LatestLog(root string) (string, error) {
	if s.TimingDir == "" {
		return "", errors.New("[quality] timing_dir is missing")
	}
	dir := filepath.Join(root, filepath.FromSlash(s.TimingDir))
	logs, _ := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	if len(logs) == 0 {
		return "", fmt.Errorf("no timing logs in %s", dir)
	}
	sort.Slice(logs, func(i, j int) bool { return filepath.Base(logs[i]) < filepath.Base(logs[j]) })
	return logs[len(logs)-1], nil
}

// Times is the time gate's report for one timing log, a line each: tests over their limit and approvals gone stale
// (not stale when the run chose its tests by mark: the test was left out, not removed), then how many approvals wait on
// each follow-up. It never judges: the caller exits 0.
func (s *Settings) Times(root, logPath string) ([]string, error) {
	limits, err := s.LoadLimits(root)
	if err != nil {
		return nil, err
	}
	log, err := ReadTiming(logPath)
	if err != nil {
		return nil, err
	}
	var tests []TestRecord
	byID := map[string]TestRecord{}
	for _, t := range log.Tests {
		if t.Outcome != TestSkipped {
			tests = append(tests, t)
			byID[t.ID] = t
		}
	}
	lines := []string{fmt.Sprintf("timing gate: %d tests from %s, host %s, scope %s", len(tests), logPath,
		RunHost(log.Run, resultHost(logPath)), RunScope(log.Run)),
		"budgets (call seconds): " + limits.Budgets.Line()}
	for _, t := range tests {
		if limit := limits.For(t.ID, t.Markers); t.Call > limit {
			lines = append(lines, fmt.Sprintf("  warning  over budget: %s: %.2f s, allowed %.2f s", t.ID, t.Call, limit))
		}
	}
	selection := log.Run != nil && log.Run.Selection != ""
	seen := map[string]bool{}
	for _, e := range limits.Approved {
		if seen[e.Test] {
			continue
		}
		seen[e.Test] = true
		allowed := limits.byTest[e.Test]
		switch t, ok := byID[e.Test]; {
		case !ok && !selection:
			lines = append(lines, "  warning  stale approval, test not in this run: "+e.Test)
		case ok && t.Call <= limits.Budgets.Seconds["ordinary"]:
			lines = append(lines, fmt.Sprintf("  warning  stale approval, test now %.2f s: %s (allowed %.2f s)", t.Call, e.Test, allowed))
		}
	}
	if len(limits.Approved) > 0 {
		lines = append(lines, followUps(limits.Approved))
	}
	return append(lines, "timing gate (report only): passed"), nil
}

func followUps(entries []Approved) string {
	counts := map[string]int{}
	for _, e := range entries {
		counts[e.FollowUp]++
	}
	names := make([]string, 0, len(counts))
	for n := range counts {
		names = append(names, n)
	}
	sort.Strings(names)
	parts := make([]string, len(names))
	for i, n := range names {
		parts[i] = fmt.Sprintf("%s %d", n, counts[n])
	}
	return fmt.Sprintf("reminder: %d approved slow tests wait on follow-ups: %s", len(entries), strings.Join(parts, ", "))
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

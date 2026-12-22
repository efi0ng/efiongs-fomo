package quality

import (
	"errors"
	"math"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
)

// The slow list is worked out from the suite timing logs the landings keep (runs/<id>/, SuiteLog): for a host, the
// newest HistoryRuns of the runs in the scope family that were whole-suite runs, oldest to newest by the run's folder
// name (the run id, which starts with the time). A test is listed when its median call time over them is over its limit
// and it appears in at least MinRuns of them. A rerun's log is no run: SuiteLog never names it.
const (
	HistoryRuns = 50
	MinRuns     = 3
)

// SlowTest is one entry of the slow list.
type SlowTest struct {
	Test   string
	Median float64
	Limit  float64
	Runs   int
}

// HostSlow is the slow list of one host.
type HostSlow struct {
	Host  string
	Tests []SlowTest
}

// SlowTests is the slow list of each host seen among the scope family's whole-suite runs in the ci-logs copy (only host's
// when it is given), hosts in name order; with until (YYYY-MM-DD), the runs of that day and before. A log that does not
// parse is left out.
func (s *Settings) SlowTests(root, ciLogs, host, scope, until string) ([]HostSlow, error) {
	limits, err := s.LoadLimits(root)
	if err != nil {
		return nil, err
	}
	base := filepath.Join(ciLogs, "runs")
	if !isDir(base) {
		return nil, errors.New("there is no runs folder in " + ciLogs)
	}
	folders, _ := filepath.Glob(filepath.Join(base, "*"))
	sort.Strings(folders)
	byHost := map[string][]*TimingLog{} // newest first, until each host has HistoryRuns
	for i := len(folders) - 1; i >= 0; i-- {
		name := filepath.Base(folders[i])
		if !isDir(folders[i]) || (until != "" && runID.MatchString(name) && dateOf(name) > until) {
			continue
		}
		path := SuiteLog(folders[i])
		if path == "" {
			continue
		}
		log, err := ReadTiming(path)
		if err != nil || !s.SameScope(RunScope(log.Run), scope) || notFull(log.Run) {
			continue
		}
		h := RunHost(log.Run, resultHost(path))
		if len(byHost[h]) < HistoryRuns {
			byHost[h] = append(byHost[h], log)
		}
	}
	if host != "" {
		byHost = map[string][]*TimingLog{host: byHost[host]}
	}
	hosts := make([]string, 0, len(byHost))
	for h, logs := range byHost {
		slices.Reverse(logs) // oldest first, as slowOf reads them
		hosts = append(hosts, h)
	}
	sort.Strings(hosts)
	var out []HostSlow
	for _, h := range hosts {
		out = append(out, HostSlow{Host: h, Tests: slowOf(byHost[h], limits)})
	}
	return out, nil
}

// notFull is a run of scope full whose log says it was not the whole suite. A scoped run is its family's whole run, so its
// own `full` (false by nature) is no mark against it; a log that does not say is read by its scope.
func notFull(run *RunLine) bool {
	return run != nil && run.Full != nil && !*run.Full && RunScope(run) == "full"
}

// slowOf is the slow list over logs, oldest first.
func slowOf(logs []*TimingLog, limits *Limits) []SlowTest {
	calls := map[string][]float64{}
	latest := map[string]TestRecord{}
	var order []string
	for _, log := range logs {
		for _, t := range log.Tests {
			if t.Outcome == TestSkipped {
				continue
			}
			if _, ok := calls[t.ID]; !ok {
				order = append(order, t.ID)
			}
			calls[t.ID] = append(calls[t.ID], t.Call)
			latest[t.ID] = t
		}
	}
	slow := []SlowTest{}
	for _, id := range order {
		limit, middle := limits.For(id, latest[id].Markers), middleOf(calls[id])
		if len(calls[id]) >= MinRuns && middle > limit {
			slow = append(slow, SlowTest{Test: id, Median: round3(middle), Limit: limit, Runs: len(calls[id])})
		}
	}
	sort.SliceStable(slow, func(i, j int) bool { return slow[i].Median > slow[j].Median })
	return slow
}

func middleOf(v []float64) float64 {
	s := append([]float64(nil), v...)
	sort.Float64s(s)
	n := len(s)
	if n%2 == 1 {
		return s[n/2]
	}
	return (s[n/2-1] + s[n/2]) / 2
}

// round3 rounds to 3 decimals as the decimal text of the exact value gives, so a tie goes the way Python's round does.
func round3(x float64) float64 {
	r, _ := strconv.ParseFloat(strconv.FormatFloat(x, 'f', 3, 64), 64)
	if math.IsNaN(r) {
		return x
	}
	return r
}

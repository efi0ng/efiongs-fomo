package quality

import (
	"errors"
	"math"
	"path/filepath"
	"sort"
	"strconv"
)

// The slow list is worked out from the timing logs the landings keep (runs/<id>/*.jsonl): of the newest HistoryRuns
// logs by name, those of one host and scope family; a test is listed when its median call time over them is over its limit
// and it appears in at least MinRuns of them. A rerun's log is kept one folder deeper, so no pattern here reaches it.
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

// SlowTests is the slow list of each host seen among the scope family's runs in the ci-logs copy (only host's when it is
// given), hosts in name order. A log that does not parse is left out.
func (s *Settings) SlowTests(root, ciLogs, host, scope string) ([]HostSlow, error) {
	limits, err := s.LoadLimits(root)
	if err != nil {
		return nil, err
	}
	paths, _ := filepath.Glob(filepath.Join(ciLogs, "runs", "*", "*.jsonl"))
	if len(paths) == 0 && !isDir(filepath.Join(ciLogs, "runs")) {
		return nil, errors.New("there is no runs folder in " + ciLogs)
	}
	sort.SliceStable(paths, func(i, j int) bool {
		if a, b := filepath.Base(paths[i]), filepath.Base(paths[j]); a != b {
			return a < b
		}
		return paths[i] < paths[j]
	})
	paths = paths[max(len(paths)-HistoryRuns, 0):]
	byHost := map[string][]*TimingLog{}
	for _, p := range paths {
		log, err := ReadTiming(p)
		if err != nil || !s.SameScope(RunScope(log.Run), scope) {
			continue
		}
		h := RunHost(log.Run, resultHost(p))
		byHost[h] = append(byHost[h], log)
	}
	if host != "" {
		byHost = map[string][]*TimingLog{host: byHost[host]}
	}
	hosts := make([]string, 0, len(byHost))
	for h := range byHost {
		hosts = append(hosts, h)
	}
	sort.Strings(hosts)
	var out []HostSlow
	for _, h := range hosts {
		out = append(out, HostSlow{Host: h, Tests: slowOf(byHost[h], limits)})
	}
	return out, nil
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

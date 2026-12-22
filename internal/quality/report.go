package quality

import "github.com/efi0ng/efiongs-fomo/internal/linear"

// Options are what one report reads: the repository whose target branch holds the landed plans, the local copy of the
// run records (read as it is, never synced) and the Linear login's environment.
type Options struct {
	Root, Target, CILogs string
	Until                string // leave out runs and landings after this day (YYYY-MM-DD)
	Scope                string // the landing scope whose pod times are compared
	Today                string // the day the report is made for: Until, else the current day
	Env                  *linear.Env
}

// Collect reads everything the report needs and builds it.
func (s *Settings) Collect(o Options) (*Report, error) {
	merges := s.LandMerges(o.Root, o.Target, o.Until)
	needJobs := false
	for _, m := range merges {
		needJobs = needJobs || m.RunID == ""
	}
	runs, skipped, err := s.LoadRuns(o.CILogs, o.Until)
	if err != nil {
		return nil, err
	}
	entries, err := s.KnownFlakyAt(o.Root, o.Target)
	if err != nil {
		return nil, err
	}
	labels, err := s.LoadLabels(o.Root)
	if err != nil {
		return nil, err
	}
	if needJobs {
		merges = JoinRuns(merges, runs, JobRecords(o.CILogs))
	}
	var dates []string
	for _, m := range merges {
		dates = append(dates, m.Date)
	}
	for _, run := range runs {
		if !run.Soak() {
			dates = append(dates, run.Date())
		}
	}
	r := s.Build(Inputs{Runs: runs, Skipped: skipped, Merges: merges, Touched: TouchedFiles(o.Root, runs, merges),
		Flaky: LastDays(entries), Labels: labels, Until: o.Until, Defects: s.FetchDefects(o.Env, o.Until), Scope: o.Scope,
		MasterTests: s.MasterTests(o.Root, o.Target, o.Until, PeriodEnds(dates, o.Today)), Today: o.Today})
	if s.TimeBudgets != "" {
		if r.Slow, err = s.SlowTests(o.Root, o.CILogs, "", o.Scope, o.Until); err != nil {
			return nil, err
		}
		r.SlowOn = true
	}
	return r, nil
}

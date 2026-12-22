package quality

import "github.com/efi0ng/efiongs-fomo/internal/linear"

func obj(kv ...any) *linear.Object {
	o := linear.NewObject()
	for i := 0; i < len(kv); i += 2 {
		o.Set(kv[i].(string), kv[i+1])
	}
	return o
}

// jsonValue is a cell value for the encoder: a number keeps its kind, a nil is null.
func jsonValue(v any) any {
	if n, ok := v.(*Num); ok {
		return n.JSON()
	}
	return v
}

func strings_(list []string) []any {
	out := make([]any, 0, len(list))
	for _, s := range list {
		out = append(out, s)
	}
	return out
}

func counts(list []NameCount) *linear.Object {
	o := linear.NewObject()
	for _, c := range list {
		o.Set(c.Name, c.Count)
	}
	return o
}

func optString(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func (p Period) json(label string) *linear.Object {
	var onMaster any
	if p.TestsOnMaster != nil {
		onMaster = *p.TestsOnMaster
	}
	return obj(label, p.Key, "plans", p.Plans, "tests_added", p.Added, "tests_removed", p.Removed, "net_tests", p.Net,
		"landing_runs", p.LandingRuns, "landed", p.Landed, "red", p.Red, "tests_on_master", onMaster,
		"green_runs", p.GreenRuns, "green_timed_runs", p.GreenTimed, "hosts", strings_(p.Hosts),
		"green_suite_s", p.GreenSuite.JSON(), "green_tests", p.GreenTests.JSON(), "green_ms_per_test", p.GreenMsPerTest.JSON())
}

// JSON is the report as the object --json prints, keys in the order the Python report had them.
func (r *Report) JSON() *linear.Object {
	plans := []any{}
	for _, p := range r.Plans {
		var perCode any
		if p.PerCodeLine != nil {
			perCode = floatPtr(p.PerCodeLine).JSON()
		}
		plans = append(plans, obj("slug", p.Slug, "run_id", optString(p.RunID), "date", p.Date, "tests_added", p.TestsAdded,
			"tests_removed", p.TestsRemoved, "net_tests", p.Net, "test_lines", p.TestLines, "code_lines", p.CodeLines,
			"tests_per_code_line", perCode))
	}
	weeks, days := []any{}, []any{}
	for _, w := range r.Weeks {
		weeks = append(weeks, w.json("week"))
	}
	for _, d := range r.Days {
		days = append(days, d.json("day"))
	}
	tests := []any{}
	for _, u := range r.Untouched {
		loads, slowdowns := []any{}, []any{}
		for _, l := range u.Loads {
			loads = append(loads, []any{l[0].JSON(), l[1].JSON()})
		}
		for _, s := range u.Slowdowns {
			slowdowns = append(slowdowns, s.JSON())
		}
		tests = append(tests, obj("test", u.Test, "failures", u.Failures, "runs", u.Runs, "rate", u.Rate.JSON(),
			"soak_failures", u.SoakFailures, "soak_runs", u.SoakRuns, "loads", loads, "slowdowns", slowdowns))
	}
	reds := []any{}
	for _, x := range r.Reds {
		reds = append(reds, obj("run_id", x.RunID, "date", x.Date, "outcome", x.Outcome, "cause", x.Cause, "why", x.Why,
			"failed", strings_(x.Failed)))
	}
	pods := []any{}
	for _, p := range r.Pods {
		pods = append(pods, obj("run_id", p.RunID, "date", p.Date, "outcome", p.Outcome, "host", jsonValue(p.Host),
			"workers", jsonValue(p.Workers), "bring_up_s", p.BringUp.JSON(), "suite_s", p.Suite.JSON(), "tests", p.Tests.JSON(),
			"ms_per_test", p.MsPerTest.JSON(), "call_s", p.Call.JSON(), "fixture_s", p.Fixture.JSON(),
			"fixture_share", p.FixtureShare.JSON(), "slowest_5pct_share", p.SlowestShare.JSON()))
	}
	m := r.Median
	defects := any(r.Defects.Note)
	if r.Defects.Note == "" {
		defects = obj("months", counts(r.Defects.Months), "total", r.Defects.Total)
	}
	report := obj("until", optString(r.Until),
		"sources", obj("runs", r.Runs, "landing_runs", r.LandingRuns, "soak_runs", r.SoakRuns, "outcomes", counts(r.Outcomes),
			"landed_without_merge", strings_(r.LandedWithoutMerge), "skipped", strings_(r.Skipped), "last_run", optString(r.LastRun)),
		"net_tests", obj("plans", plans, "weeks", weeks, "days", days,
			"totals", obj("plans", len(r.Plans), "tests_added", r.TotalAdded, "tests_removed", r.TotalRemoved, "net_tests", r.TotalNet)),
		"untouched_failures", obj("tests", tests, "runs_without_diff", strings_(r.RunsWithoutDiff)),
		"red_landings", obj("by_cause", counts(r.ByCause), "runs", reds),
		"pod_time", obj("scope", r.Scope, "runs", pods, "median", obj("bring_up_s", m.BringUp.JSON(), "suite_s", m.Suite.JSON(),
			"tests", m.Tests.JSON(), "ms_per_test", m.MsPerTest.JSON(), "call_s", m.Call.JSON(), "fixture_s", m.Fixture.JSON(),
			"fixture_share", m.FixtureShare.JSON(), "slowest_5pct_share", m.SlowestShare.JSON()), "not_seen", NotSeen),
		"defects_after_landing", defects)
	if r.SlowOn {
		report.Set("slow_tests", obj("scope", r.Scope, "hosts", SlowJSON(r.Slow)))
	}
	return report
}

// SlowJSON is the slow lists as an object by host, each list as `quality slow --json` prints it.
func SlowJSON(hosts []HostSlow) *linear.Object {
	o := linear.NewObject()
	for _, h := range hosts {
		o.Set(h.Host, h.JSON())
	}
	return o
}

// JSON is one host's slow list: today's {"test","median","limit","runs"} entries, slowest first.
func (h HostSlow) JSON() []any {
	list := []any{}
	for _, x := range h.Tests {
		list = append(list, obj("test", x.Test, "median", FloatNum(x.Median).JSON(), "limit", wholeOrFloat(x.Limit).JSON(), "runs", x.Runs))
	}
	return list
}

// wholeOrFloat is a budget or approved time as the lists write it: a whole number stays whole.
func wholeOrFloat(f float64) *Num {
	if f == float64(int(f)) {
		return IntNum(int(f))
	}
	return FloatNum(f)
}

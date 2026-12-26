package words

import (
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/project"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/results"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

var now = time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)

// projectKinds are the readings made for each listed project; the tests name them as the kind alone and the helpers scope them to the
// one project the tests list.
var projectKinds = map[string]bool{"pulls": true, "merged": true, "spend": true, "sweeps": true, "pod_records": true, "release": true}

const sample = "app"

func scoped(name string) string {
	if projectKinds[name] {
		return sources.SourceName(name, sample)
	}
	return name
}

// listed is the one project the tests list, with the beginnings of its pods' names.
var listed = Setup{Projects: []string{sample}, BoxProject: sample, Factory: Factory{Monitor: Release{Tag: "v0.1.0"}},
	Names: sources.PodNamesOf(map[string]project.Facts{sample: {Pods: []project.Pod{{Kind: "review", Begin: "sample-ci-review-"},
		{Kind: "session", Begin: "sample-dev-"}, {Kind: "landing", Begin: "sample-ci-landing-"}}}})}

func ok(name, label string, v any) sources.Result {
	return sources.Result{Name: scoped(name), Label: label, Value: v}
}
func failed(name, label, why string) sources.Result {
	return sources.Result{Name: scoped(name), Label: label, CantTell: true, Why: why}
}
func pending(name, label string) sources.Result {
	return sources.Result{Name: scoped(name), Label: label, Pending: true}
}

func fp(x float64) *float64 { return &x }

// quiet is every source answered with nothing going on: the runner down, no machines, nothing merged or spent.
func quiet() map[string]sources.Result {
	rs := []sources.Result{
		ok("droplet", "Droplet sample-ci", sources.Droplet{CostPerHour: 0.00893}),
		ok("droplet_merge", "Droplet merge run", sources.DropletMerge{}),
		ok("droplet_tools", "Droplet tooling", sources.DropletTools{}),
		ok("machines_runpod", "RunPod", sources.Machines{}),
		ok("machines_vastai", "Vast.ai", sources.Machines{}),
		ok("balance_runpod", "RunPod", sources.Balance{Amount: 14.9}),
		ok("balance_vastai", "Vast.ai", sources.Balance{Amount: 6.1}),
		ok("spend", "Today's pod runs", sources.SpendToday{Cap: 10}),
		ok("merged", "Merged pull requests", sources.MergedPullRequests{Project: sample}),
		ok("pulls", "Pull requests", sources.PullRequests{Project: sample, Target: "main", Owner: owner}),
		ok("sweeps", "Sweeps", sources.Sweeps{Project: sample}),
		ok("release", "Newest release", sources.Releases{Project: sample}),
		ok("activity", "Last command", sources.Activity{}),
		ok("pool", "Review pool", sources.Pool{}),
		ok("pod_records", "Pod records", sources.PodRecords{Project: sample, Repo: "example-org/sample-app"}),
		{Name: "account", Label: "fomo-factory account", Absent: true}, // no feed record: no account
	}
	by := map[string]sources.Result{}
	for _, r := range rs {
		by[r.Name] = r
	}
	return by
}

// with is the quiet readings with these replacing the ones of the same name.
func with(changes ...sources.Result) []sources.Result {
	by := quiet()
	for _, c := range changes {
		by[c.Name] = c
	}
	var out []sources.Result
	for _, r := range by {
		out = append(out, r)
	}
	return out
}

func decide(changes ...sources.Result) View {
	return Decide(with(changes...), now, 0, listed)
}

func inputs(changes ...sources.Result) Inputs { return InputsOf(with(changes...), listed) }

// machine is a landing machine unless the kind says another.
func machine(kind, status string, age float64) sources.Machine {
	return sources.Machine{Provider: "runpod", ID: "m1", Name: "sample-ci-landing-x", Card: "RTX 4090", Status: status, Project: sample, Kind: kind,
		AgeS: fp(age), CostPerHour: 0.69}
}

func machines(ms ...sources.Machine) sources.Result {
	return ok("machines_runpod", "RunPod", sources.Machines{Machines: ms})
}

var dropletUp = ok("droplet", "Droplet sample-ci", sources.Droplet{Up: true, UpSeconds: 5400, Place: "s-1vcpu-1gb · lon1", CostPerHour: 0.00893,
	CostSoFar: fp(0.0134), CreatedAt: now.Add(-90 * time.Minute)})

func dropletAged(hours float64) sources.Result {
	return ok("droplet", "Droplet", sources.Droplet{Up: true, UpSeconds: 72 * 3600, Place: "p", CostPerHour: 0.036,
		CreatedAt: now.Add(-time.Duration(hours * float64(time.Hour)))})
}

func dropletIdle() sources.Result {
	return ok("droplet_merge", "Droplet merge run", sources.DropletMerge{Up: true})
}

func history(latest *time.Time) sources.Result {
	return ok("merged", "History", sources.MergedPullRequests{Project: sample, Activity: &sources.HistoryActivity{Latest: latest, LatestPR: 1,
		CoveredSince: now.Add(-7 * 24 * time.Hour), CheckedAt: now}})
}

func before(d time.Duration) *time.Time { t := now.Add(-d); return &t }

func spendOf(spent float64, runs [3]int, costs [3]float64) sources.Result {
	return ok("spend", "Today's pod runs", sources.SpendToday{Cap: 10, Spent: spent, Kinds: []results.Spend{
		{Kind: "merges", Cost: costs[0], Runs: runs[0]}, {Kind: "tests", Cost: costs[1], Runs: runs[1]}, {Kind: "scheduled", Cost: costs[2], Runs: runs[2]}}})
}

func groupOf(in Inputs, filter string, now time.Time) HistoryView {
	return historyGroup(in, filter, now)
}

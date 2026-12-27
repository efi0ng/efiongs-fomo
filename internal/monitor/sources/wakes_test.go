package sources

import (
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/project"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/settings"
)

func TestEachWakeRuleFiresOnTheChangeItNamesAndOnlyThen(t *testing.T) {
	daemon := func(merging string, last *ObservedMerge) Result {
		return Result{Name: "droplet_merge", Value: DropletMerge{Up: true, Merging: merging != "", LastMerge: last}}
	}
	run := &ObservedMerge{StartedAt: time.Unix(1, 0), IdleAt: time.Unix(2, 0), Number: 5}
	other := &ObservedMerge{StartedAt: time.Unix(3, 0), IdleAt: time.Unix(4, 0), Number: 6}
	merged := func(numbers ...int) Result {
		var prs []MergedPullRequest
		for _, n := range numbers {
			prs = append(prs, MergedPullRequest{Number: n})
		}
		return Result{Name: "merged:acme", Value: MergedPullRequests{PRs: prs}}
	}
	command := func(action string, running bool) Result {
		return Result{Name: "activity", Value: Activity{Action: action, Running: running}}
	}
	unreadable := Result{Name: "droplet_merge", CantTell: true}
	rows := []struct {
		name     string
		rule     func(old, new Result) bool
		old, new Result
		want     bool
	}{
		{"a merge run ends", MergeEnded, daemon("#5 plan", nil), daemon("", run), true},
		{"a merge run goes on", MergeEnded, daemon("#5 plan", nil), daemon("#5 plan", nil), false},
		{"a merge run starts", MergeEnded, daemon("", nil), daemon("#5 plan", nil), false},
		{"a merge run ends and the runner cannot be read after", MergeEnded, daemon("#5 plan", nil), unreadable, true},
		{"the idle observation is new", MergeObservedEnded, daemon("", nil), daemon("", run), true},
		{"the idle observation was seen before", MergeObservedEnded, daemon("", run), daemon("", run), false},
		{"another run is observed", MergeObservedEnded, daemon("", run), daemon("", other), true},
		{"the observation arrives though an unreadable poll came between", MergeObservedEnded, unreadable, daemon("", run), true},
		{"the idle observation is not asked of a runner that cannot be read", MergeObservedEnded, daemon("", nil), unreadable, false},
		{"a landing changes the merged pull requests", MergesChanged, merged(1, 2), merged(1, 3), true},
		{"the same pull requests", MergesChanged, merged(1, 2), merged(1, 2), false},
		{"an unreadable poll changes nothing", MergesChanged, merged(1), Result{Name: "merged", CantTell: true}, false},
		{"a command ends", CommandEnded, command("stop:droplet", true), command("stop:droplet", false), true},
		{"a command still runs", CommandEnded, command("stop:droplet", true), command("stop:droplet", true), false},
	}
	for _, row := range rows {
		if got := row.rule(row.old, row.new); got != row.want {
			t.Errorf("%s: %v, want %v", row.name, got, row.want)
		}
	}
	// The window starts its scheduler with these: each names a source the monitor really has, for every project listed.
	landing := true
	one := Project{Project: settings.Project{Name: "acme", Repository: "acme/app", Landing: &landing},
		Facts: project.Facts{}}
	two := Project{Project: settings.Project{Name: "bolt", Repository: "acme/bolt", Landing: &landing}, Facts: project.Facts{}}
	names := map[string]bool{}
	central := &project.Box{Name: "box", Products: []project.Product{{Repository: "acme/app"}, {Repository: "acme/bolt", LogPrefix: "bolt"}}}
	for _, s := range Sources(Deps{Projects: []Project{one, two}, Droplet: "box", Central: central, Now: time.Now, Secrets: func() (map[string]string, error) { return nil, nil }}) {
		if names[s.Source.Name()] {
			t.Errorf("%s is read twice", s.Source.Name())
		}
		names[s.Source.Name()] = true
	}
	afterACommand := map[string]bool{}
	for _, w := range Wakes([]string{"acme", "bolt"}) {
		if w.Watched == "activity" {
			afterACommand[w.Woken] = true
		}
		if !names[w.Watched] || !names[w.Woken] {
			t.Errorf("wake %s -> %s names a source the monitor does not have", w.Watched, w.Woken)
		}
	}
	for _, pods := range []string{"machines_runpod", "machines_vastai", "pool", "reports"} { // all a pod's row is made of
		if !afterACommand[pods] {
			t.Errorf("a command's end does not ask %s again", pods)
		}
	}
}

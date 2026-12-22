package sources

import "slices"

// The rules for asking a source again at once, between its timed questions.

func merging(r Result) bool {
	m, ok := Value[DropletMerge](r)
	return ok && m.Merging
}

func lastMerge(r Result) *ObservedMerge {
	if m, ok := Value[DropletMerge](r); ok {
		return m.LastMerge
	}
	return nil
}

// MergeEnded: a merge run was going on and is not any more, so today's spend has changed.
func MergeEnded(old, new Result) bool { return merging(old) && !merging(new) }

// MergeObservedEnded wakes History on the idle observation, even if an unreadable runner poll followed the busy one.
func MergeObservedEnded(old, new Result) bool {
	last := lastMerge(new)
	if !new.OK() || merging(new) || last == nil {
		return false
	}
	before := lastMerge(old)
	return before == nil || *before != *last
}

// MergesChanged: the merged pull requests changed (a landing, or a hand push that closed one).
func MergesChanged(old, new Result) bool {
	a, okA := Value[MergedPullRequests](old)
	b, okB := Value[MergedPullRequests](new)
	if !okA || !okB {
		return false
	}
	number := func(p MergedPullRequest) int { return p.Number }
	return !slices.Equal(mapSlice(a.PRs, number), mapSlice(b.PRs, number))
}

func mapSlice[T, U any](in []T, f func(T) U) []U {
	out := make([]U, len(in))
	for i, v := range in {
		out[i] = f(v)
	}
	return out
}

func running(r Result) bool {
	a, ok := Value[Activity](r)
	return ok && a.Running
}

// CommandEnded: a command a button started was running and is not any more, so what it changed shows in the other sources.
func CommandEnded(old, new Result) bool { return running(old) && !running(new) }

// Wakes are every rule the Monitor starts its scheduler with, for the projects listed: the Droplet's run ending changes the day's spend and
// History of every project (one box lands for them all), and a project's new merge changes its spend. A command's end asks again what it may have
// changed on the machines.
func Wakes(projects []string) []Wake {
	var wakes []Wake
	for _, p := range projects {
		wakes = append(wakes, Wake{"droplet_merge", MergeEnded, SourceName("spend", p)}, Wake{"droplet_merge", MergeObservedEnded, SourceName("merged", p)},
			Wake{SourceName("merged", p), MergesChanged, SourceName("spend", p)})
	}
	for _, woken := range []string{"droplet", "droplet_merge", "droplet_tools", "machines_runpod", "machines_vastai", "pool", "reports"} {
		wakes = append(wakes, Wake{"activity", CommandEnded, woken})
	}
	return wakes
}

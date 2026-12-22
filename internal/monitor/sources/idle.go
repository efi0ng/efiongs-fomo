package sources

import "time"

// coveredBy is whether History's latest completed attempt (its time and pull request) shows the run: the run's own result is
// visible from the moment the runner went idle, or by its pull request from the time it started.
func (o ObservedMerge) coveredBy(latest *time.Time, number int) bool {
	return latest != nil && (!latest.Before(o.IdleAt) || (number == o.Number && !latest.Before(o.StartedAt)))
}

// IdleFor is how long the Droplet has been idle by what History and the runners both show, and whether that is only a lower
// bound. ok is false until the next History poll: a run seen to end after the poll began is not in it yet.
//
// The idle time counts from the later of the Droplet's creation and the latest completed attempt, but never from before what both
// History's inputs cover: the comments read since CoveredSince, and the pull-request page from its oldest update. A runner seen
// idle whose result History does not show yet limits the count to that moment on.
func (a HistoryActivity) IdleFor(createdAt time.Time, observed []ObservedMerge) (idle time.Duration, lowerBound, ok bool) {
	for _, run := range observed {
		if run.IdleAt.After(a.CheckedAt) {
			return 0, false, false
		}
	}
	start := createdAt
	if a.Latest != nil && a.Latest.After(start) {
		start = *a.Latest
	}
	// The daemon can clear its busy mark before the result becomes visible on GitHub: until History shows a completion from
	// that run's time, count at most from when we saw it idle.
	supported := a.CoveredSince
	for _, run := range observed {
		if !run.coveredBy(a.Latest, a.LatestPR) && run.IdleAt.After(supported) {
			supported = run.IdleAt
		}
	}
	from := start
	if supported.After(from) {
		from = supported
	}
	return a.CheckedAt.Sub(from), supported.After(start), true
}

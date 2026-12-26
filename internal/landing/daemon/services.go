package daemon

import "context"

// EveryJobs is what runs on every job service of a daemon's projects: the one beside it and each product box's, once
// each. It is what the daemon's update asks before it moves anything.
//
// A box that does not answer is left out: its job runs on the box, not under the daemon, and the slot finds it again
// after a restart, so one box that is down never holds the update back.
type EveryJobs struct {
	Here  JobService
	Boxes map[string]*BoxJobs // by the box's name
}

func (e EveryJobs) Running(ctx context.Context) ([]Job, error) {
	running, err := e.Here.Running(ctx)
	if err != nil {
		return nil, err
	}
	for _, box := range e.Boxes {
		if there, err := box.Running(ctx); err == nil {
			running = append(running, there...)
		}
	}
	return running, nil
}

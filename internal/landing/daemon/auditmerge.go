package daemon

import (
	"context"
	"errors"
	"fmt"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/landing/queue"
)

// reportStuck tells the audit's schedule of each recorded audit's pull request that will not land, which closes and replaces
// it. The reason was already said on the pull request, once, by the waiting comment.
func (l *Loop) reportStuck(candidates []queue.Candidate) {
	if l.Hooks.CannotLand == nil {
		return
	}
	for _, c := range candidates {
		if why := c.CannotLand(); c.Audit && why != "" {
			l.Hooks.CannotLand(c.PR.Number, why)
		}
	}
}

// mergeAudit merges a recorded audit's pull request with a merge commit, naming the head it checked. The App's bypass may
// skip GitHub's own rules for passed tests and an up-to-date branch, so both are read again right before the call.
// A refusal is remembered for this head and target: it is said and reported on the next look, not tried again.
func (l *Loop) mergeAudit(ctx context.Context, c queue.Candidate) error {
	if !c.Audit || l.Merger == nil {
		return errors.New("only a recorded audit's pull request is merged by the daemon")
	}
	number, head := c.PR.Number, c.PR.Head.SHA
	current, err := l.gh.Pull(ctx, number)
	if err != nil || current.State != "open" || current.Head.SHA != head {
		return err
	}
	base, err := l.gh.BranchSHA(ctx, l.Facts.Target)
	if err != nil {
		return err
	}
	history, err := l.statuses(ctx, head)
	if err != nil {
		return err
	}
	fresh := queue.Candidate{Statuses: history}
	if !queue.PassedOn(fresh, base) {
		return nil // the target moved or the status changed: the next pass decides again
	}
	behind, err := l.gh.Behind(ctx, head, base)
	if err != nil || behind {
		return err
	}
	plan, _ := queue.PlanSlug(c.PR.Head.Ref)
	callCtx, cancel := context.WithTimeout(ctx, CallLimit)
	defer cancel()
	if err := l.Merger.MergePull(callCtx, number, head, "Land "+plan); err != nil {
		if l.refused == nil {
			l.refused = map[string]string{}
		}
		l.refused[queue.RefusedKey(number, head, base)] = queue.MergeRefused(head, base, refusal(err))
		return nil
	}
	l.Say(fmt.Sprintf("PR #%d (the map audit) merged at %.7s", number, head))
	return nil
}

func refusal(err error) string {
	var api *githubapp.APIError
	if errors.As(err, &api) && api.Message != "" {
		return api.Message
	}
	return err.Error()
}

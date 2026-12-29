package daemon

import (
	"context"
	"fmt"
	"maps"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/landing/queue"
)

// The daemon judges a caretaker's pull request against the audit's limits and its record of the run, turns auto-merge on
// and approves the exact commit as the landing App; GitHub merges it once its own checks pass. The only record of what was
// approved is that review.

// ApprovedWait is how long an approved pull request may stay open before it is closed as a failed run.
const ApprovedWait = 6 * time.Hour

var stillOpen = fmt.Sprintf("it is still open %d hours after the daemon approved it", int(ApprovedWait.Hours()))

// pulls looks at each of the caretaker's open pull requests; one that cannot be read or approved does not stop the others.
func (c *CaretakerLoop) pulls(ctx context.Context) error {
	if c.Rules.Limits == nil {
		return nil
	}
	own, err := c.Open(ctx)
	if err != nil {
		return err
	}
	for _, pr := range own {
		if err := c.judge(ctx, pr); err != nil {
			c.tell(fmt.Sprintf("PR #%d at %.7s: %v", pr.Number, pr.Head.SHA, err))
		}
	}
	return nil
}

func (c *CaretakerLoop) judge(ctx context.Context, pr githubapp.Pull) error {
	audit, err := c.Rules.Limits.Check(ctx, pr)
	if err != nil {
		return err
	}
	if audit.Held != nil {
		c.tell(fmt.Sprintf("PR #%d waits: %s", pr.Number, audit.Held.Message))
	}
	if !audit.Recorded {
		return nil
	}
	if c.bot == "" {
		if c.bot, err = c.GitHub.BotLogin(ctx); err != nil {
			return err
		}
	}
	if err := c.readDecisions(ctx, &pr); err != nil {
		return err
	}
	given := c.approval(pr)
	why := audit.Broken
	if why == "" && given != nil && c.Now().Sub(given.SubmittedAt) >= ApprovedWait && !queue.EverAskedChanges(pr, c.Rules.Owner) {
		why = stillOpen
	}
	c.Rules.CannotLand(pr.Number, pr.Head.SHA, why) // said every pass, so that a reason that no longer holds is taken back
	if why != "" {
		c.tell(fmt.Sprintf("PR #%d cannot land: %s", pr.Number, why))
		return nil
	}
	if given != nil || c.changesRequested(pr) || c.Holding != nil && c.Holding() {
		return nil
	}
	return c.approve(ctx, pr, audit.Record)
}

// approve turns auto-merge on, then approves the head it judged, unless the head or the owner's reviews changed meanwhile.
func (c *CaretakerLoop) approve(ctx context.Context, pr githubapp.Pull, record AuditRecord) error {
	if !pr.AutoMergeOn() {
		plan, _ := queue.PlanSlug(pr.Head.Ref)
		if err := c.GitHub.EnableAutoMerge(ctx, pr.NodeID, plan); err != nil {
			return err
		}
	}
	now, err := c.GitHub.Pull(ctx, pr.Number)
	if err != nil || now.State != "open" || now.Head.SHA != pr.Head.SHA || now.Base.Ref != c.Rules.Target {
		return err
	}
	if err := c.readDecisions(ctx, &now); err != nil {
		return err
	}
	if !maps.Equal(c.ownerReviews(pr), c.ownerReviews(now)) || c.approval(now) != nil {
		return nil // the next pass judges it as it is then
	}
	body := fmt.Sprintf("Approved by the landing daemon: map caretaker run %s (card %s) at %.7s is inside its limits.", record.Run, record.Card, now.Head.SHA)
	if err := c.GitHub.Approve(ctx, now.Number, now.Head.SHA, body); err != nil {
		return err
	}
	c.Say(fmt.Sprintf("PR #%d (the map caretaker) approved at %.7s", now.Number, now.Head.SHA))
	return nil
}

// readDecisions fills the pull request's reviews and the events that say what a dismissed one was.
func (c *CaretakerLoop) readDecisions(ctx context.Context, pr *githubapp.Pull) (err error) {
	if pr.Reviews, err = c.GitHub.PullReviews(ctx, pr.Number); err != nil {
		return err
	}
	pr.Events, err = c.GitHub.PullEvents(ctx, pr.Number)
	return err
}

// approval is the landing App's approval of this head, nil for none. One dismissed since still counts as given: it is not
// given twice.
func (c *CaretakerLoop) approval(pr githubapp.Pull) *githubapp.Review {
	for i, r := range pr.Reviews {
		if r.User.Login == c.bot && r.CommitID == pr.Head.SHA && (r.State == "APPROVED" || r.State == "DISMISSED") {
			return &pr.Reviews[i]
		}
	}
	return nil
}

func (c *CaretakerLoop) changesRequested(pr githubapp.Pull) bool {
	latest := queue.LatestReview(pr, c.Rules.Owner)
	return latest != nil && latest.State == "CHANGES_REQUESTED"
}

// ownerReviews is the state of each of the owner's reviews, by its id.
func (c *CaretakerLoop) ownerReviews(pr githubapp.Pull) map[int64]string {
	states := map[int64]string{}
	for _, r := range pr.Reviews {
		if r.User.Login == c.Rules.Owner {
			states[r.ID] = r.State
		}
	}
	return states
}

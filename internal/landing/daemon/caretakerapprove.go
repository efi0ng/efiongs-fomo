package daemon

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/landing/queue"
)

// The daemon judges a caretaker's pull request against the audit's limits and its record of the run, turns auto-merge on
// and approves the exact commit as the landing App; GitHub merges it once its own checks pass. The only record of what was
// approved is that review.

// ApprovedWait is how long an approved pull request may stay open before it is closed as a failed run; one GitHub keeps
// refusing to have approved is closed once it has been open that long.
const ApprovedWait = 6 * time.Hour

// RefusedWait is how long the daemon must have seen GitHub refuse, so that one failed call closes nothing.
const RefusedWait = time.Hour

// ageReason starts each of the loop's reasons that rests on how long a pull request has been open.
const ageReason = "it is still open "

var stillOpen = fmt.Sprintf("%s%d hours after the daemon approved it", ageReason, int(ApprovedWait.Hours()))

// AgeReason says why rests on a pull request's age: its close is then also held by the owner ever having asked for a change.
func AgeReason(why string) bool { return strings.HasPrefix(why, ageReason) }

// githubRefusal is GitHub refusing the auto-merge or the approval, as against a read that failed.
type githubRefusal struct{ error }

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
	given, asked := c.approval(pr), queue.EverAskedChanges(pr, c.Rules.Owner)
	why := audit.Broken
	if why == "" && given != nil && c.Now().Sub(given.SubmittedAt) >= ApprovedWait && !asked {
		why = stillOpen
	}
	if why == "" && given == nil && !c.changesRequested(pr) && (c.Holding == nil || !c.Holding()) {
		err = c.approve(ctx, pr, audit.Record)
		var refused githubRefusal
		if errors.As(err, &refused) {
			if long := c.keptRefusing(pr, refused); !asked {
				why = long
			}
		}
	}
	c.Rules.CannotLand(pr.Number, pr.Head.SHA, why) // said every pass, so that a reason that no longer holds is taken back
	if why != "" {
		c.tell(fmt.Sprintf("PR #%d cannot land: %s", pr.Number, why))
		return nil
	}
	return err
}

// keptRefusing notes this pass's refusal and gives the reason the pull request cannot land, "" while it is too early. The
// time of the first refusal is kept only while each pass sees another, so a failure after a pause starts it again.
func (c *CaretakerLoop) keptRefusing(pr githubapp.Pull, err error) string {
	since, ok := c.refusedBefore[pr.Head.SHA]
	if !ok {
		since = c.Now()
	}
	c.refused[pr.Head.SHA] = since
	if c.Now().Sub(pr.CreatedAt) < ApprovedWait || c.Now().Sub(since) < RefusedWait {
		return ""
	}
	return fmt.Sprintf("%s%d hours after it was opened and GitHub keeps refusing its auto-merge or approval: %s",
		ageReason, int(ApprovedWait.Hours()), strings.Join(strings.Fields(err.Error()), " "))
}

// approve turns auto-merge on, then approves the head it judged, unless the head or the owner's reviews changed meanwhile.
// The pull request is read last, right before the approval, so that a push during the other reads is seen.
func (c *CaretakerLoop) approve(ctx context.Context, pr githubapp.Pull, record AuditRecord) error {
	if !pr.AutoMergeOn() {
		plan, _ := queue.PlanSlug(pr.Head.Ref)
		if err := c.GitHub.EnableAutoMerge(ctx, pr.NodeID, plan); err != nil {
			return githubRefusal{err}
		}
	}
	later := pr
	if err := c.readDecisions(ctx, &later); err != nil {
		return err
	}
	if !maps.Equal(c.ownerReviews(pr), c.ownerReviews(later)) || c.approval(later) != nil {
		return nil // the next pass judges it as it is then
	}
	now, err := c.GitHub.Pull(ctx, pr.Number)
	if err != nil || now.State != "open" || now.Head.SHA != pr.Head.SHA || now.Base.Ref != c.Rules.Target {
		return err
	}
	body := fmt.Sprintf("Approved by the landing daemon: map caretaker run %s (card %s) at %.7s is inside its limits.", record.Run, record.Card, now.Head.SHA)
	if err := c.GitHub.Approve(ctx, now.Number, now.Head.SHA, body); err != nil {
		return githubRefusal{err}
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
		if r.User.Login == c.bot && r.CommitID == pr.Head.SHA && (r.State == "APPROVED" || r.State == "DISMISSED" && !queue.DismissedChangeRequest(pr, r)) {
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

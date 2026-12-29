package queue

import (
	"context"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
)

// dismissal is the state, in lower case, of the review the pull request's review_dismissed event names; "" for none.
func dismissal(pr githubapp.Pull, review githubapp.Review) (state string) {
	for _, e := range pr.Events {
		if e.Event == "review_dismissed" && e.DismissedReview.ReviewID == review.ID {
			return strings.ToLower(e.DismissedReview.State)
		}
	}
	return ""
}

// DismissedChangeRequest says the dismissed review was a request for changes, by the event that dismissed it.
func DismissedChangeRequest(pr githubapp.Pull, review githubapp.Review) bool {
	return dismissal(pr, review) == "changes_requested"
}

// LatestReview is the owner's newest decision on the pull request, or nil: an approving or rejecting review, or a
// dismissed one that was not a change request (an approval withdrawn by hand is the newest decision and means no
// go-ahead; one dismissed with no event to say what it was is treated the same). A dismissed change request is no
// decision.
func LatestReview(pr githubapp.Pull, owner string) *githubapp.Review {
	var latest *githubapp.Review
	for i, r := range pr.Reviews {
		if r.User.Login != owner || (r.State != "APPROVED" && r.State != "CHANGES_REQUESTED" && r.State != "DISMISSED") {
			continue
		}
		if r.State == "DISMISSED" && dismissal(pr, r) == "changes_requested" {
			continue
		}
		if latest == nil || r.SubmittedAt.After(latest.SubmittedAt) {
			latest = &pr.Reviews[i]
		}
	}
	return latest
}

// GoAhead is the time of the owner's approval of this pull request's current head commit, and false for none. The
// owner's latest approving or rejecting review decides (a comment does not undo it, a later change request does); an
// approval of an older commit is no go-ahead, however the head got there, and a withdrawn or dismissed one is the
// newest decision, so an older approval does not count again. Where GitHub kept an approval across a push, the caller
// says so by its own reading of GitHub's review decision, not here.
func GoAhead(pr githubapp.Pull, owner string) (time.Time, bool) {
	latest := LatestReview(pr, owner)
	if latest != nil && latest.State == "APPROVED" && latest.CommitID == pr.Head.SHA {
		return latest.SubmittedAt, true
	}
	return time.Time{}, false
}

// LabelSetByOwner says the label is on the pull request now and the owner's was the last event on it: one added by
// anyone else does not count, nor one removed and put back by someone else.
func LabelSetByOwner(pr githubapp.Pull, label, owner string) bool {
	if !pr.HasLabel(label) {
		return false
	}
	var latest *githubapp.Event
	for i, e := range pr.Events {
		if (e.Event == "labeled" || e.Event == "unlabeled") && e.Label.Name == label && (latest == nil || e.CreatedAt.After(latest.CreatedAt)) {
			latest = &pr.Events[i]
		}
	}
	return latest != nil && latest.Event == "labeled" && latest.Actor.Login == owner
}

// OwnerLabelTime is when the owner last put the label on, while it stands as the owner's; zero otherwise.
func OwnerLabelTime(pr githubapp.Pull, label, owner string) time.Time {
	var at time.Time
	if !LabelSetByOwner(pr, label, owner) {
		return at
	}
	for _, e := range pr.Events {
		if e.Event == "labeled" && e.Actor.Login == owner && e.Label.Name == label && e.CreatedAt.After(at) {
			at = e.CreatedAt
		}
	}
	return at
}

// ApprovalAt is when the owner's approval counts from, zero for none: the approval of this head, else the owner's
// newest decision when it is an approval and GitHub kept it across a push (preserved is asked only then, with the
// pull request's node id). An error of preserved is the caller's to retry: the pull request is neither approved nor
// refused.
func ApprovalAt(ctx context.Context, pr githubapp.Pull, owner string, preserved func(ctx context.Context, nodeID string) (bool, error)) (time.Time, error) {
	if at, ok := GoAhead(pr, owner); ok {
		return at, nil
	}
	review := LatestReview(pr, owner)
	if review == nil || review.State != "APPROVED" || pr.NodeID == "" {
		return time.Time{}, nil
	}
	kept, err := preserved(ctx, pr.NodeID)
	if err != nil || !kept {
		return time.Time{}, err
	}
	return review.SubmittedAt, nil
}

// EverAskedChanges says the owner has at some time asked for changes on the pull request, withdrawn or not: a change
// request that still stands among its reviews, or one the events say was dismissed.
func EverAskedChanges(pr githubapp.Pull, owner string) bool {
	for _, r := range pr.Reviews {
		if r.User.Login == owner && (r.State == "CHANGES_REQUESTED" || r.State == "DISMISSED" && dismissal(pr, r) == "changes_requested") {
			return true
		}
	}
	return false
}

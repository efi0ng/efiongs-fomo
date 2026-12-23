package queue

import (
	"fmt"
	"strings"
)

// ConflictReason is what CannotLand says when the daemon's own update from the target found a conflict.
const ConflictReason = "its branch conflicts with the target (" + MergeConflict + ")"

// CannotLand is why a recorded audit's pull request will not land, "" while it still may: a limit it breaks, a red or
// broken test that gets no new try, or a refused branch update. The audit's schedule is told, and closes and replaces it.
func (c Candidate) CannotLand() string {
	if c.ChangesRequested { // the owner's word holds it, red tests or not
		return ""
	}
	if c.Broken != "" {
		return c.Broken
	}
	if len(c.Statuses) == 0 {
		return ""
	}
	newest := c.Statuses[0]
	switch {
	case IsUpdateError(newest):
		_, why := retryUpdate(c)
		return why
	case newest.State == "failure" && strings.TrimSpace(newest.Description) == MergeConflict && !Retry(c):
		return ConflictReason
	case (newest.State == "failure" || newest.State == "error") && !Retry(c):
		return fmt.Sprintf("its tests did not pass on this head (%s)", strings.TrimSpace(newest.Description))
	}
	return ""
}

// auditFor is the action for a recorded audit's pull request, with no owner in it: test it, bring it up to date, merge it
// once the newest test passed on this head and the current target and it is up to date. The owner's change request only makes it wait.
func auditFor(c Candidate) (string, string) {
	if why := c.CannotLand(); why != "" {
		return ActionSkip, why
	}
	if c.ChangesRequested {
		return ActionSkip, ""
	}
	history := c.Statuses
	switch {
	case len(history) == 0:
		return ActionTest, ""
	case history[0].State == "pending":
		return ActionWait, ""
	case IsUpdateError(history[0]) && c.Behind:
		return ActionUpdate, ""
	case IsUpdateError(history[0]): // the branch is current again: the refused update is obsolete, the tests are what is owed
		return ActionTest, ""
	case history[0].State == "failure" || history[0].State == "error":
		return ActionTest, "" // CannotLand left a try
	case c.Behind:
		return ActionUpdate, ""
	}
	if base, ok := SuccessBase(history[0]); !ok || base != c.Base {
		return ActionTest, "" // a pass on an older target is no pass: the merge needs the tests on the current one
	}
	return ActionMerge, ""
}

// PassedOn says the newest status is a success on the target's current commit.
func PassedOn(c Candidate, target string) bool {
	if len(c.Statuses) == 0 {
		return false
	}
	base, ok := SuccessBase(c.Statuses[0])
	return ok && base == target
}

// RefusedKey names a merge attempt, so a refusal is said once until the head or the target changes.
func RefusedKey(number int, head, base string) string {
	return fmt.Sprintf("%d %s %s", number, head, base)
}

// MergeRefused is the reason said for a merge GitHub refused.
func MergeRefused(head, base, why string) string {
	return fmt.Sprintf("GitHub refused to merge %.7s into %.7s (%s)", head, base, why)
}

package queue

import (
	"fmt"
	"strings"
)

// CannotLand is why a recorded audit's pull request will not land, "" while it still may: a limit it breaks, a red or
// broken test that gets no new try, or a refused branch update. The audit's schedule is told, and closes and replaces it.
func (c Candidate) CannotLand() string {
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
	case (newest.State == "failure" || newest.State == "error") && !Retry(c):
		return fmt.Sprintf("its tests did not pass on this head (%s)", strings.TrimSpace(newest.Description))
	}
	return ""
}

// auditFor is the action for a recorded audit's pull request, with no owner in it: test it, bring it up to date, merge it
// once the newest test passed on this head and it is up to date. The owner's change request only makes it wait.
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
	case IsUpdateError(history[0]):
		return ActionUpdate, ""
	case history[0].State == "failure" || history[0].State == "error":
		return ActionTest, "" // CannotLand left a try
	case c.Behind:
		return ActionUpdate, ""
	}
	if _, ok := SuccessBase(history[0]); !ok {
		return ActionTest, ""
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

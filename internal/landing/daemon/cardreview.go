package daemon

import (
	"context"
	"fmt"
	"regexp"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
)

// cardTrailer is a line `Card-reviewed: <one word>` or `Card-invariants-judged: <one word>`: a line of prose that mentions
// the words is not one.
var cardTrailer = regexp.MustCompile(`(?m)^Card-(?:reviewed|invariants-judged):[ \t]*\S+[ \t]*$`)

// CardTurnedBack is what a pull request is told when it carries a card-review line.
const CardTurnedBack = "only the map caretaker records a full review; remove the line"

// CardReview is the loop's Prepare hook: a `Card-reviewed:` line says a card was reviewed in full against the code, a
// `Card-invariants-judged:` line that its invariants were judged, and only an audit may say either. The loop asks it of
// no recorded audit of the daemon's own schedule (its Audit hook): every other pull request whose commits carry one is
// turned back and lands nothing until the line is gone.
type CardReview struct {
	// Commits are the full messages of a pull request's commits.
	Commits func(ctx context.Context, number int) ([]string, error)

	// Audit says a pull request is a recorded audit of the daemon's own schedule, which may carry the lines; it is set only
	// where audits do not land by themselves (with `land` on, the loop's Audit hook has taken them out before Prepare).
	// Held says the pull request waits. Nil: no pull request is one.
	Audit func(ctx context.Context, pr githubapp.Pull) (recorded bool, held *Held)

	turnedBack map[string]bool // number and head: only after the commits were read; an error is never remembered
}

// Prepare turns a pull request back, defers it while its commits cannot be read, and gives nil when it carries no line.
// An error would fail the whole pass, so a read that fails defers that one pull request.
func (c *CardReview) Prepare(ctx context.Context, pr githubapp.Pull) (*Held, error) {
	key := fmt.Sprintf("%d %s", pr.Number, pr.Head.SHA)
	if c.turnedBack[key] {
		return &Held{Status: "turned_back", Message: CardTurnedBack}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, CallLimit)
	defer cancel()
	messages, err := c.Commits(ctx, pr.Number)
	if err != nil {
		return &Held{Status: "deferred", Message: fmt.Sprintf("whether PR %d carries a card review could not be read yet (%v)", pr.Number, err)}, nil
	}
	for _, m := range messages {
		if cardTrailer.MatchString(m) {
			if c.Audit != nil {
				recorded, held := c.Audit(ctx, pr)
				if held != nil {
					return held, nil
				}
				if recorded {
					return nil, nil
				}
			}
			if c.turnedBack == nil {
				c.turnedBack = map[string]bool{}
			}
			c.turnedBack[key] = true
			return &Held{Status: "turned_back", Message: CardTurnedBack}, nil
		}
	}
	return nil, nil
}

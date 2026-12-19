package daemon

import (
	"context"
	"fmt"

	"github.com/efi0ng/efiongs-fomo/internal/landing/queue"
)

// Preview says what the loop would do next, from reads only: nothing is posted, started, pushed or written.
func (l *Loop) Preview(ctx context.Context) (open []string, next string, err error) {
	prs, err := l.gh.OpenPRs(ctx)
	if err != nil {
		return nil, "", err
	}
	if len(prs) == 0 {
		return nil, "nothing: no open pull requests", nil
	}
	base, err := l.gh.BranchSHA(ctx, l.Facts.Target)
	if err != nil {
		return nil, "", err
	}
	candidates, waiting, err := l.candidates(ctx, prs, base)
	if err != nil {
		return nil, "", err
	}
	for _, pr := range prs {
		line := fmt.Sprintf("#%d %s", pr.Number, pr.Head.Ref)
		if reason, held := waiting.why[pr.Number]; held {
			line += ": waiting, " + reason
		}
		open = append(open, line)
	}
	if l.occupied() {
		return open, "collect the running test", nil
	}
	for _, c := range candidates {
		if len(c.Statuses) > 0 && c.Statuses[0].State == "pending" {
			return open, fmt.Sprintf("recover the test of #%d", c.PR.Number), nil
		}
	}
	choice := queue.Choose(candidates, l.Now())
	if choice.Candidate == nil || choice.Action == queue.ActionWait {
		return open, "nothing: no pull request is ready", nil
	}
	return open, fmt.Sprintf("%s #%d", choice.Action, choice.Candidate.PR.Number), nil
}

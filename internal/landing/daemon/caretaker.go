package daemon

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
)

// A repository with a map caretaker and no landing queue has a loop of its own: the schedule, then the caretaker's own
// pull requests (caretakerapprove.go). It starts no test, updates no branch, merges nothing, makes no release, and reads
// or comments on no other pull request.

// CaretakerGitHub is what the loop asks of GitHub: a *githubapp.Client of the landing App that may write contents.
type CaretakerGitHub interface {
	BotLogin(ctx context.Context) (string, error)
	BranchSHA(ctx context.Context, branch string) (string, error)
	OpenPulls(ctx context.Context) ([]githubapp.Pull, error)
	Pull(ctx context.Context, number int) (githubapp.Pull, error)
	PullReviews(ctx context.Context, number int) ([]githubapp.Review, error)
	PullEvents(ctx context.Context, number int) ([]githubapp.Event, error)
	EnableAutoMerge(ctx context.Context, nodeID, plan string) error
	Approve(ctx context.Context, number int, sha, body string) error
}

var _ CaretakerGitHub = (*githubapp.Client)(nil)

// CaretakerRules are what the loop takes from the repository's copy, read again when the copy moves.
type CaretakerRules struct {
	Target string
	Owner  string
	Prefix string // of the caretaker's branches
	// Limits are the audit's; nil where the daemon approves nothing (`land` off, or a schedule of no days).
	Limits *AuditLanding
	// CannotLand tells the schedule of a pull request that will not land, which closes it; an empty reason takes an
	// earlier one back.
	CannotLand func(number int, head, why string)
}

// CaretakerLoop is one [[caretaker]] entry's loop.
type CaretakerLoop struct {
	Repo     string
	Interval time.Duration
	GitHub   CaretakerGitHub
	Rules    CaretakerRules
	// Reload gives the rules of the copy as it is now; while it fails the loop approves nothing.
	Reload func() (CaretakerRules, error)
	// Sweeps is the entry's scheduler; a line it returns is said.
	Sweeps func(ctx context.Context) (string, error)
	// Update and Holding are the daemon's update of itself, as a project loop's hooks; either may be nil.
	Update   func(ctx context.Context, forced bool) (bool, error)
	Holding  func() bool
	Now      func() time.Time
	Sleep    func(ctx context.Context, d time.Duration)
	Say      func(string)
	Stopping func() bool

	target     string // the target's commit as last seen
	bot        string // the landing App's login
	reloadSaid string
	said       map[string]bool
	// refused and refusedBefore are when each head GitHub refuses was first seen refused, as of this pass and the last.
	refused, refusedBefore map[string]time.Time
}

// NewCaretakerLoop is a loop with the real clock and pause, saying nothing until it is told where.
func NewCaretakerLoop(repo string, github CaretakerGitHub, every time.Duration) *CaretakerLoop {
	return &CaretakerLoop{Repo: repo, GitHub: github, Interval: every, Now: time.Now, Sleep: sleep,
		Say: func(string) {}, Stopping: func() bool { return false }}
}

// Run passes until stopped; once is for one pass. A job that runs stays with the job service and is taken up by the next
// daemon from its record.
func (c *CaretakerLoop) Run(ctx context.Context, once bool) {
	for {
		if err := c.safePass(ctx); err != nil {
			c.Say(fmt.Sprintf("iteration failed:\n%v", err))
		}
		if once || c.Stopping() || ctx.Err() != nil {
			return
		}
		for i := 0; i < max(1, int(c.Interval.Seconds())) && !c.Stopping(); i++ {
			c.Sleep(ctx, time.Second)
		}
	}
}

func (c *CaretakerLoop) safePass(ctx context.Context) (err error) {
	defer func() {
		if crash := recover(); crash != nil {
			err = fmt.Errorf("the pass crashed: %v", crash)
		}
	}()
	return c.Pass(ctx)
}

// Pass is one pass: the copy follows the target, then the schedule, then the caretaker's pull requests. With rules that cannot
// be read again the pull requests are left alone, so that none is judged by old limits.
func (c *CaretakerLoop) Pass(ctx context.Context) error {
	if c.Stopping() || c.update(ctx) {
		return nil
	}
	c.refusedBefore, c.refused = c.refused, map[string]time.Time{}
	current := c.reload()
	if c.Sweeps != nil {
		if line, err := c.Sweeps(ctx); err != nil {
			c.Say(err.Error())
		} else if line != "" {
			c.Say(line)
		}
	}
	if !current {
		return nil
	}
	return c.pulls(ctx)
}

// update asks the daemon's update, at once when the target has moved: no merge is settled here to say so, and the limits
// are to be the target's. It says whether the daemon's program was replaced.
func (c *CaretakerLoop) update(ctx context.Context) bool {
	if c.Update == nil {
		return false
	}
	moved := false
	if sha, err := c.GitHub.BranchSHA(ctx, c.Rules.Target); err != nil {
		c.Say(fmt.Sprintf("%s could not be read, so its copy is looked at later: %v", c.Rules.Target, err))
	} else {
		moved = c.target != "" && sha != c.target
		c.target = sha
	}
	updated, err := c.Update(ctx, moved)
	if err != nil {
		c.Say(err.Error())
		return false
	}
	return updated
}

// reload says whether the loop's rules are the copy's as it is now.
func (c *CaretakerLoop) reload() bool {
	if c.Reload == nil {
		return true
	}
	rules, err := c.Reload()
	if err != nil {
		if text := err.Error(); text != c.reloadSaid {
			c.reloadSaid = text
			c.Say("the copy's settings could not be read again, so no pull request is judged until they are: " + text)
		}
		return false
	}
	c.reloadSaid = ""
	c.Rules = rules
	return true
}

// tell says a line once.
func (c *CaretakerLoop) tell(text string) {
	if c.said[text] {
		return
	}
	if c.said == nil {
		c.said = map[string]bool{}
	}
	c.said[text] = true
	c.Say(text)
}

// Open are the open pull requests into the target from this repository whose branch is the caretaker's.
func (c *CaretakerLoop) Open(ctx context.Context) ([]githubapp.Pull, error) {
	open, err := c.GitHub.OpenPulls(ctx)
	if err != nil {
		return nil, err
	}
	var own []githubapp.Pull
	for _, pr := range open {
		if strings.HasPrefix(pr.Head.Ref, c.Rules.Prefix) && pr.Head.Repo.FullName == c.Repo && pr.Base.Ref == c.Rules.Target {
			own = append(own, pr)
		}
	}
	return own, nil
}

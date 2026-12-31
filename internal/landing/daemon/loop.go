package daemon

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/landing/queue"
)

// Project is everything one loop knows of its project.
type Project struct {
	Repo     string        // owner/name
	Dir      string        // the job's folder: landing.json, the settling receipts
	Kind     string        // the job kind of this project's test: a kind fixes its command and folder
	Facts    queue.Facts   // the project's own facts, from its factory.toml
	Interval time.Duration // between passes
	// Box is the product box the project's test runs on, with its own job service.
	Box *ProductBox
	// Reload reads the project's facts again from its release copy, and wires what its settings say. The loop calls it at
	// the start of each pass, so a copy the daemon moved is used at once; a failure keeps what it has.
	Reload func() (queue.Facts, error)
}

// Held is a pull request a project holds back before its test. A "turned_back" one says why, once.
type Held struct{ Status, Message string }

// Hooks are the work a daemon plugs in; each does nothing when it is nil.
type Hooks struct {
	// StartUp runs once when the loop starts (the start-up sync).
	StartUp func(ctx context.Context) (string, error)
	// Sweeps is the scheduled jobs of a pass; Reviews its review desk. A line they return is said.
	Sweeps  func(ctx context.Context) (string, error)
	Reviews func(ctx context.Context, prs []githubapp.Pull, comments func(number int) ([]githubapp.Comment, error)) (string, error)
	// Prepare holds a pull request back before its test.
	Prepare func(ctx context.Context, pr githubapp.Pull) (*Held, error)
	// Audit says whether a pull request is a recorded audit of the daemon's own schedule and inside its limits. A recorded
	// one lands with no approval, and Prepare is not asked of it; with no Audit, no pull request lands unapproved.
	Audit func(ctx context.Context, pr githubapp.Pull) (AuditCheck, error)
	// CannotLand is told of a recorded audit's pull request that will not land, with the reason, every pass it stays open.
	// The head says which commit the reason is of: a pull request pushed since is not told of by it.
	CannotLand func(number int, head, why string)
	// Release makes the release a merge asks for (the commit it merged as), or gives the one already covering it.
	Release func(ctx context.Context, commit string) (*queue.ReleaseEntry, error)
	// ServeRequest answers a release the project asked for by hand: the line to say and whether a release was made.
	ServeRequest func(ctx context.Context) (line string, released bool, err error)
	// FullRun serves a full run asked for on a commit. free says this pass found no test to run, so one may start; a run
	// that is going is looked at either way. The line it returns is said.
	FullRun func(ctx context.Context, free bool) (string, error)
	// Update is the daemon's update of itself; forced when a release was just made.
	Update func(ctx context.Context, forced bool) (bool, error)
	// UpdateBox asks the project's box for its self-update, and LookForRelease makes the daemon's look for a newer
	// Factory release due at once. Both are for a test whose box runs another release than the daemon.
	UpdateBox      func(ctx context.Context) error
	LookForRelease func()
	// Holding says an update is due or running: the loop starts no new test or branch update, and ends the ones it has.
	Holding func() bool
	// Guard is Holding for a daemon that updates itself: it says the projects are held, or gives the release to call once
	// the loop has started its test or branch update, so a hold is never set between the check and the start. It wins over Holding.
	Guard func() (release func(), holding bool)
}

// Loop is one project's landing loop. Make it with New; set what a daemon or a test needs after.
type Loop struct {
	Project
	Hooks    Hooks
	Jobs     JobService
	Merger   Merger                                              // merges a recorded audit's pull request; nil where none lands unapproved
	Landed   func(ctx context.Context, pr githubapp.Pull) string // after a merge settles: a landed branch's deletion
	Now      func() time.Time
	Sleep    func(ctx context.Context, d time.Duration)
	Say      func(string)
	Stopping func() bool // true once the daemon was asked to stop

	gh          GitHub
	updater     Updater
	forceUpdate bool
	reloadSaid  string
	refused     map[string]string // a refused audit merge, by number, head and target: not tried again until one changes
	boxSilent   bool              // the product box's silence has been said
}

// New is the loop of the project, every call of it to GitHub limited to CallLimit; its test is a job of its product box.
func New(p Project, github GitHub, updater Updater) *Loop {
	return &Loop{Project: p, Jobs: p.Box.Jobs, gh: limited{github, CallLimit}, updater: limitedUpdater{updater, CallLimit},
		Now: time.Now, Sleep: sleep, Say: func(string) {}, Stopping: func() bool { return false }}
}

func sleep(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

// Run passes until stopped. A stop collects the running test first and starts nothing new; once is for one pass.
func (l *Loop) Run(ctx context.Context, once bool) {
	l.take(l.Hooks.StartUp, ctx)
	for {
		if err := l.safePass(ctx); err != nil {
			l.Say(fmt.Sprintf("iteration failed:\n%v", err))
		}
		if once || (l.Stopping() && !l.testing()) || ctx.Err() != nil {
			return
		}
		for i := 0; i < max(1, int(l.Interval.Seconds())); i++ {
			if l.Stopping() && !l.testing() {
				return
			}
			l.hear()
			l.Sleep(ctx, time.Second)
		}
	}
}

// testing says the slot holds a test a stop collects first.
func (l *Loop) testing() bool { return l.occupied() && !l.waiting() }

// take runs a hook that gives a line to say; its failure is said and goes no further.
func (l *Loop) take(step func(context.Context) (string, error), ctx context.Context) {
	if step == nil {
		return
	}
	line, err := step(ctx)
	if err != nil {
		l.Say(err.Error())
	} else if line != "" {
		l.Say(line)
	}
}

// reload takes the facts of the release copy as they are now; a failure is said once and the ones the loop has stay.
func (l *Loop) reload() {
	if l.Reload == nil {
		return
	}
	facts, err := l.Reload()
	if err != nil {
		if text := err.Error(); text != l.reloadSaid {
			l.reloadSaid = text
			l.Say("the release copy's settings could not be read again; the loop keeps the ones it has: " + text)
		}
		return
	}
	l.reloadSaid = ""
	l.Facts = facts
}

// selfUpdate asks the daemon's update hook; nothing is updated while stopping.
func (l *Loop) selfUpdate(ctx context.Context, forced bool) bool {
	if l.Stopping() || l.Hooks.Update == nil {
		return false
	}
	updated, err := l.Hooks.Update(ctx, forced)
	if err != nil {
		l.Say(err.Error())
		return false
	}
	return updated
}

// Pass is one pass: collect a finished test, settle merges, then update a branch or start one test.
func (l *Loop) Pass(ctx context.Context) (err error) {
	l.reload()
	occupied := l.occupied()
	if l.Stopping() {
		if occupied {
			_, err = l.collect(ctx)
		}
		return err
	}
	if !occupied || l.waiting() { // the update may be what a waiting box waits for
		forced := l.forceUpdate
		l.forceUpdate = false
		if l.selfUpdate(ctx, forced) {
			return nil
		}
	}
	defer func() {
		if occupied {
			_, collected := l.collect(ctx)
			err = errors.Join(err, collected)
		}
	}()
	prs, err := l.gh.OpenPRs(ctx)
	if err != nil {
		return err
	}
	base := ""
	if len(prs) > 0 {
		if base, err = l.gh.BranchSHA(ctx, l.Facts.Target); err != nil {
			return err
		}
	}
	candidates, waiting, err := l.candidates(ctx, prs, base)
	if err != nil {
		return err
	}
	released, err := l.settleAndSweep(ctx, prs, candidates)
	if err != nil {
		return err
	}
	if !occupied && !released && !l.Stopping() { // a release means master moved: read it again before the next test
		err = l.chooseNext(ctx, prs, candidates, waiting, base)
	}
	l.fullRun(ctx, err == nil && !released)
	return err
}

// fullRun serves a requested full run after the pass has had its turn: a test that runs or waits for the box holds the
// slot, so no run is started ahead of it.
func (l *Loop) fullRun(ctx context.Context, free bool) {
	if l.Hooks.FullRun == nil {
		return
	}
	free = free && !l.Stopping() && !l.occupied()
	l.take(func(ctx context.Context) (string, error) { return l.Hooks.FullRun(ctx, free) }, ctx)
}

// held is why pull requests wait, kept in the order the reasons were met: the loop says them in that order.
type held struct {
	order []int
	why   map[int]string
}

func (h *held) add(number int, reason string) {
	if _, ok := h.why[number]; !ok {
		h.order = append(h.order, number)
	}
	h.why[number] = reason
}

func (l *Loop) candidates(ctx context.Context, prs []githubapp.Pull, base string) ([]queue.Candidate, *held, error) {
	var candidates []queue.Candidate
	waiting := &held{why: map[int]string{}}
	for _, pr := range prs {
		eligible, reason := queue.Eligible(pr, l.Repo, l.Facts.Target, l.Facts.DraftMarker)
		var audit AuditCheck
		if eligible && l.Hooks.Audit != nil {
			var err error
			if audit, err = l.Hooks.Audit(ctx, pr); err != nil {
				return nil, nil, err
			}
			if audit.Held != nil {
				eligible, reason = false, ""
			}
		}
		if eligible && !audit.Recorded && l.Hooks.Prepare != nil {
			back, err := l.Hooks.Prepare(ctx, pr)
			if err != nil {
				return nil, nil, err
			}
			if back != nil {
				eligible, reason = false, ""
				if back.Status == "turned_back" {
					reason = back.Message
				}
			}
		}
		if !eligible {
			if reason != "" {
				waiting.add(pr.Number, reason)
			}
			continue
		}
		history, err := l.statuses(ctx, pr.Head.SHA)
		if err != nil {
			return nil, nil, err
		}
		label := queue.OwnerLabelTime(pr, l.Facts.AcceptLabel, l.Facts.Owner)
		if audit.Recorded {
			c, err := l.auditCandidate(ctx, pr, audit, history, base)
			if err != nil { // a read of this one audit failing must not stop the other pull requests
				l.Say(fmt.Sprintf("PR #%d (the map caretaker) could not be read, so it waits: %v", pr.Number, err))
				continue
			}
			c.LabelAt = label
			candidates = append(candidates, c)
			continue
		}
		approval, err := queue.ApprovalAt(ctx, pr, l.Facts.Owner, l.gh.ApprovalPreserved)
		if err != nil {
			return nil, nil, err
		}
		behind := false
		if !approval.IsZero() && pr.AutoMergeOn() {
			if behind, err = l.gh.Behind(ctx, pr.Head.SHA, base); err != nil {
				return nil, nil, err
			}
		}
		candidates = append(candidates, queue.Candidate{PR: pr, Statuses: history, Approval: approval, Behind: behind, LabelAt: label})
	}
	return candidates, waiting, nil
}

// auditCandidate is a recorded audit's pull request: the owner's approval counts for nothing, a change request makes it
// wait, and it is read for being behind the target whatever its auto-merge.
func (l *Loop) auditCandidate(ctx context.Context, pr githubapp.Pull, audit AuditCheck, history []githubapp.Status, base string) (queue.Candidate, error) {
	c := queue.Candidate{PR: pr, Statuses: history, Audit: true, Base: base, Broken: audit.Broken}
	if review := queue.LatestReview(pr, l.Facts.Owner); review != nil && review.State == "CHANGES_REQUESTED" {
		c.ChangesRequested = true
	}
	if why, ok := l.refused[queue.RefusedKey(pr.Number, pr.Head.SHA, base)]; ok && c.Broken == "" {
		c.Broken = why
	}
	if c.Broken != "" {
		return c, nil
	}
	var err error
	c.Behind, err = l.gh.Behind(ctx, pr.Head.SHA, base)
	return c, err
}

// settleAndSweep settles merges (unless one is about to merge by itself), then runs the other desks. It says whether a
// release was made, after which the loop starts no test this pass.
func (l *Loop) settleAndSweep(ctx context.Context, prs []githubapp.Pull, candidates []queue.Candidate) (bool, error) {
	released := false
	if !l.awaitingMerge(candidates) {
		merged, err := l.gh.RecentMerges(ctx, l.Facts.Target)
		if err != nil {
			return false, err
		}
		var settled bool
		released, settled = l.settle(ctx, merged)
		if settled { // the target moved: the project's copy is looked at now, so no poll is needed to find it
			if l.occupied() {
				l.forceUpdate = true
			} else if l.selfUpdate(ctx, true) {
				return true, nil
			}
		}
		if !released {
			released = l.serveRequest(ctx)
		}
	}
	l.take(l.Hooks.Sweeps, ctx)
	if l.Hooks.Reviews != nil {
		l.take(func(ctx context.Context) (string, error) { return l.Hooks.Reviews(ctx, prs, l.commentsOf(ctx)) }, ctx)
	}
	return released, nil
}

// awaitingMerge says an approved pull request has passed on the current target and GitHub is yet to merge it.
func (l *Loop) awaitingMerge(candidates []queue.Candidate) bool {
	for _, c := range candidates {
		if c.Approval.IsZero() || c.Behind || len(c.Statuses) == 0 {
			continue
		}
		if _, ok := queue.SuccessBase(c.Statuses[0]); !ok {
			continue
		}
		if action, _ := queue.ActionFor(c, l.Now()); action == queue.ActionWait {
			return true
		}
	}
	return false
}

func (l *Loop) serveRequest(ctx context.Context) bool {
	if l.Hooks.ServeRequest == nil {
		return false
	}
	line, released, err := l.Hooks.ServeRequest(ctx)
	if err != nil {
		l.Say(err.Error())
		return false
	}
	if line != "" {
		l.Say(line)
	}
	return released
}

// commentsOf reads a pull request's comments once for each number.
func (l *Loop) commentsOf(ctx context.Context) func(int) ([]githubapp.Comment, error) {
	cache := map[int][]githubapp.Comment{}
	return func(number int) ([]githubapp.Comment, error) {
		if c, ok := cache[number]; ok {
			return c, nil
		}
		c, err := l.gh.ListComments(ctx, number)
		if err == nil {
			cache[number] = c
		}
		return c, err
	}
}

func (l *Loop) chooseNext(ctx context.Context, prs []githubapp.Pull, candidates []queue.Candidate, waiting *held, base string) error {
	for _, c := range queue.Ordered(candidates) { // approved work first: a stale audit's test is not recovered ahead of it
		if len(c.Statuses) > 0 && c.Statuses[0].State == "pending" {
			if _, _, ok := l.pendingKey(c.Statuses[0]); !ok && c.Audit {
				waiting.add(c.PR.Number, "the pending PR test status does not name its base and try") // said once; it must not stop the others
				continue
			}
			return l.recover(ctx, c)
		}
	}
	choice := queue.Choose(candidates, l.Now())
	for _, number := range choice.Order {
		waiting.add(number, choice.Waiting[number])
	}
	if err := l.sayWhyWaiting(ctx, waiting, prs); err != nil {
		return err
	}
	l.reportStuck(candidates)
	if choice.Candidate == nil || choice.Action == queue.ActionWait || l.Stopping() {
		return nil
	}
	if choice.Action == queue.ActionMerge { // starts no job either
		if l.holding() {
			return nil
		}
		if _, err := l.running(ctx); l.unanswered(err) {
			return nil
		} else if err != nil {
			return err
		}
		return l.mergeAudit(ctx, *choice.Candidate)
	}
	if choice.Action == queue.ActionUpdate { // starts no job: it asks only whether the projects are held, and keeps no lock through its calls
		if l.holding() {
			return nil
		}
		if busy, err := l.busy(ctx); busy || err != nil {
			return err
		}
		return l.update(ctx, *choice.Candidate)
	}
	release, holding := l.hold()
	if holding {
		return nil
	}
	defer release()
	if busy, err := l.busy(ctx); busy || err != nil {
		return err
	}
	if choice.Action == queue.ActionTest {
		return l.start(ctx, *choice.Candidate, base)
	}
	return nil
}

// busy says a test of this project runs, so nothing is started. A product box that does not answer counts as busy and
// is no failure: nothing is posted, and it is said once until it answers.
func (l *Loop) busy(ctx context.Context) (bool, error) {
	busy, err := l.running(ctx)
	if l.unanswered(err) {
		return true, nil
	}
	return busy, err
}

// unanswered says err is a product box that does not answer, which is said once until it answers.
func (l *Loop) unanswered(err error) bool {
	var silent NoAnswer
	if !errors.As(err, &silent) {
		l.boxSilent = false
		return false
	}
	if !l.boxSilent {
		l.boxSilent = true
		l.Say(fmt.Sprintf("The product box does not answer, so nothing is started until it does: %v", err))
	}
	return true
}

// Hold is hold for a hook that starts a job of its own: release must be called once the job is started, and no call to
// anything slow is made before it.
func (l *Loop) Hold() (release func(), holding bool) { return l.hold() }

// holding says whether an update holds the projects, without keeping anything.
func (l *Loop) holding() bool {
	if l.Hooks.Holding != nil {
		return l.Hooks.Holding()
	}
	release, holding := l.hold()
	if !holding {
		release()
	}
	return holding
}

// hold says whether an update holds the projects; when it does not, release must be called after the start.
func (l *Loop) hold() (release func(), holding bool) {
	if l.Hooks.Guard != nil {
		release, holding = l.Hooks.Guard()
		return release, holding
	}
	if l.Hooks.Holding != nil && l.Hooks.Holding() {
		return nil, true
	}
	return func() {}, false
}

// sayWhyWaiting posts the reason a pull request is held back once for each owner decision.
func (l *Loop) sayWhyWaiting(ctx context.Context, waiting *held, prs []githubapp.Pull) error {
	byNumber := map[int]githubapp.Pull{}
	for _, pr := range prs {
		byNumber[pr.Number] = pr
	}
	for _, number := range waiting.order {
		reason := waiting.why[number]
		var since time.Time
		if review := queue.LatestReview(byNumber[number], l.Facts.Owner); review != nil {
			since = review.SubmittedAt
		}
		comments, err := l.gh.ListComments(ctx, number)
		if err != nil {
			return err
		}
		if !queue.AlreadySaid(reason, comments, l.Facts.Markers.LandingBot, since) {
			if err := l.gh.PostComment(ctx, number, queue.WaitingComment(reason)); err != nil {
				return err
			}
		}
	}
	return nil
}

// safePass is Pass where a crash is an error of that pass: it is said, and the loop goes on at its next pass.
func (l *Loop) safePass(ctx context.Context) (err error) {
	defer func() {
		if crash := recover(); crash != nil {
			err = fmt.Errorf("the pass crashed: %v", crash)
		}
	}()
	return l.Pass(ctx)
}

// Package reviewdesk is the daemon's side of the reviews sessions ask for on their pull requests: one loop for each
// daemon, beside the projects' loops, that refuses, starts and settles requests on the repositories of the daemon file's
// [reviews] table, one review at a time, oldest request first. The session's side is `review ask`; the format is
// internal/review/prmarker.
//
// Everything the desk decides on is read from the pull requests each pass: its only memory is a cache of settings and the
// lines it already told, so a restart or a remade box loses nothing. Per open wip/ pull request, each request a session made
// and the service has not answered is:
//
//   - started and unanswered: its job's state is read; one that ended with no answer, or that the service does not know, is
//     answered "not run" and never started again;
//   - refused with a "not run" note: it does not read, it is for a head that is not the branch's present head, the head was
//     already started or has a result, or it was not started within 30 minutes;
//   - otherwise ready. The oldest ready request of all the repositories starts when no job but a pull request test runs:
//     the started note is posted and read back first (the lasting record that the head's one run is used), then the job
//     service is asked for the review kind, which takes no argument and finds its request itself.
//
// The desk is one goroutine: its state is touched by it alone, and what it shares (the update's guard, the stop flag, the
// GitHub clients, the job runner) is guarded or has no state of its own, so the race detector has nothing to find. The
// update's guard is taken only around the job's start; no call to GitHub is made under it.
package reviewdesk

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/landing/queue"
	"github.com/efi0ng/efiongs-fomo/internal/review/prmarker"
)

// startWithin is how long a request may wait for its start before it is answered "not run".
const startWithin = 30 * time.Minute

// GitHub is what the desk asks of one repository: a *githubapp.Client signed in as the answering App, which may comment
// and read.
type GitHub interface {
	OpenPulls(ctx context.Context) ([]githubapp.Pull, error)
	ListComments(ctx context.Context, number int) ([]githubapp.Comment, error)
	PostComment(ctx context.Context, number int, body string) error
	DefaultBranchFile(ctx context.Context, path string) (string, error)
	BotLogin(ctx context.Context) (string, error)
}

var _ GitHub = (*githubapp.Client)(nil)

// Repo is one repository the desk answers, with its own App client.
type Repo struct {
	Name         string
	Config       string // its review settings: a path read from its default branch
	Template     string // the file with its prompt templates (the review job reads it)
	TemplateFrom string // the repository that holds the template, when not this one
	GitHub       GitHub
	// DeployKeyFile and SSHCommand are the repository's own deploy key, for the review job; "" for a daemon with one key
	// for all, and for a public repository.
	DeployKeyFile, SSHCommand string
	ModelKeySecret            string // the secret that holds this repository's model key; "" for no paid key
}

// Desk is the review desk. Make it with New and set what a daemon or a test needs after.
type Desk struct {
	Repos []Repo
	Jobs  daemon.JobService
	Kind  string // the job service's kind of a review
	// TestKinds are the job kinds of the daemon's projects' pull request tests: they do not hold a review back; any other
	// running job does.
	TestKinds []string
	// Hold is the update's guard: it says the projects are held, or gives the release to call once a job is started. Nil:
	// nothing holds.
	Hold     func() (release func(), holding bool)
	Now      func() time.Time
	Say      func(string)
	Stopping func() bool // true once the daemon was asked to stop
	Sleep    func(ctx context.Context, d time.Duration)
	Interval time.Duration

	// Marks fill the `@NAME@` marks of a repository's review settings (see prmarker.FillMarks).
	Marks map[string]string

	known map[string]cached // a repository's settings
	told  map[string]string // what was last said of a repository or the job service, so a failing one is said once
}

// New is a desk over repos and the job service.
func New(repos []Repo, jobs daemon.JobService, kind string, testKinds []string, interval time.Duration) *Desk {
	return &Desk{Repos: repos, Jobs: jobs, Kind: kind, TestKinds: testKinds, Interval: interval, Now: time.Now, Say: func(string) {},
		Stopping: func() bool { return false }, Sleep: sleep, known: map[string]cached{}, told: map[string]string{}}
}

func sleep(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

// within is a call under the daemon's 30-second limit.
func within[T any](ctx context.Context, call func(context.Context) (T, error)) (T, error) {
	ctx, cancel := context.WithTimeout(ctx, daemon.CallLimit)
	defer cancel()
	return call(ctx)
}

// jobID is the job service's id for the head's one job: a known id starts nothing, so even a repeated start is not a
// second run.
func jobID(head string) string { return "review-" + head }

// Run passes until the daemon is asked to stop (or once). A stop never cuts a pass: the request it is starting is started.
func (d *Desk) Run(ctx context.Context, once bool) {
	for {
		if line := d.safePass(ctx); line != "" {
			d.Say(line)
		}
		if once || d.Stopping() || ctx.Err() != nil {
			return
		}
		for i := 0; i < max(1, int(d.Interval.Seconds())); i++ {
			if d.Stopping() {
				return
			}
			d.Sleep(ctx, time.Second)
		}
	}
}

// safePass is Pass where a crash is said and the desk goes on at its next pass.
func (d *Desk) safePass(ctx context.Context) (line string) {
	defer func() {
		if crash := recover(); crash != nil {
			d.Say(fmt.Sprintf("the review desk's pass crashed: %v", crash))
			line = ""
		}
	}()
	return d.Pass(ctx)
}

// Verify reads each repository's review settings, as the daemon does at its start: a repository that cannot be answered is
// said and passed over. False when none can, so the desk has nothing to do.
func (d *Desk) Verify(ctx context.Context) bool {
	lines, ok := d.Describe(ctx)
	for _, line := range lines {
		d.Say(line)
	}
	return ok || len(d.known) > 0
}

// Describe is one line for each repository: who answers and whose requests count, or why it is passed over. ok is true when
// every repository can be answered. It reads, and writes nothing.
func (d *Desk) Describe(ctx context.Context) (lines []string, ok bool) {
	ok = true
	for i := range d.Repos {
		r := &d.Repos[i]
		s, err := d.settings(ctx, r)
		if err != nil {
			lines, ok = append(lines, fmt.Sprintf("%s: not answered: %v", r.Name, err)), false
			continue
		}
		lines = append(lines, fmt.Sprintf("%s: marker %s, answers as %s, requests from %s", r.Name, s.Name, s.Service, strings.Join(s.Sessions, ", ")))
	}
	return lines, ok
}

// item is a request with the pull request it is on.
type item struct {
	repo     *Repo
	set      prmarker.Answering
	pr       githubapp.Pull
	comments []githubapp.Comment
	req      prmarker.Request
}

func (it item) where() string { return fmt.Sprintf("%s PR #%d", it.repo.Name, it.pr.Number) }

// Pass is one pass over every repository's open pull requests: the line it says, "" when nothing happened.
func (d *Desk) Pass(ctx context.Context) string {
	now := d.Now()
	var lines []string
	var ready, running []item
	for i := range d.Repos {
		for _, it := range d.pulls(ctx, &d.Repos[i]) {
			for _, req := range it.set.Requests(it.comments) {
				it.req = req
				switch {
				case req.Answered:
				case req.Started:
					running = append(running, it)
				default:
					if why, refused := d.refusal(it, now); refused {
						line, _ := d.answer(ctx, it, why)
						lines = append(lines, line)
					} else {
						ready = append(ready, it)
					}
				}
			}
		}
	}
	waiting := false
	for _, it := range running { // each one, not the first to wait
		if d.settle(ctx, it, &lines) {
			waiting = true
		}
	}
	if len(ready) > 0 && !waiting && !d.jobsRun(ctx) {
		oldest := ready[0]
		for _, it := range ready[1:] {
			if it.req.At.Before(oldest.req.At) {
				oldest = it
			}
		}
		lines = append(lines, d.start(ctx, oldest))
	}
	return strings.Join(slices.DeleteFunc(lines, func(l string) bool { return l == "" }), "; ")
}

// tell says text once while it stays the same for key; ok clears it.
func (d *Desk) tell(key, text string) {
	if d.told[key] != text {
		d.told[key] = text
		d.Say(text)
	}
}

// pulls are the open wip/ pull requests of the repository with their comments; none when it cannot be read this pass.
func (d *Desk) pulls(ctx context.Context, r *Repo) []item {
	set, err := d.settings(ctx, r)
	if err != nil {
		d.tell(r.Name, fmt.Sprintf("%s: not answered this pass: %v", r.Name, err))
		return nil
	}
	prs, err := within(ctx, r.GitHub.OpenPulls)
	if err != nil {
		d.tell(r.Name, fmt.Sprintf("%s: its pull requests could not be read this pass: %v", r.Name, err))
		return nil
	}
	var found []item
	for _, pr := range prs {
		if _, ok := queue.PlanSlug(pr.Head.Ref); !ok {
			continue
		}
		comments, err := within(ctx, func(ctx context.Context) ([]githubapp.Comment, error) { return r.GitHub.ListComments(ctx, pr.Number) })
		if err != nil {
			d.tell(r.Name, fmt.Sprintf("%s: its pull requests could not be read this pass: %v", r.Name, err))
			return nil
		}
		found = append(found, item{repo: r, set: set, pr: pr, comments: comments})
	}
	delete(d.told, r.Name)
	return found
}

// Problem is why a request cannot be run on the pull request, as the public words of a "not run" answer, or "": its plan must
// be a plan slug and the pull request's branch, of the repository itself and never a fork's, and its head the branch's present
// head. The desk checks it before a start and the review job again just before the run.
func Problem(req prmarker.Request, pr githubapp.Pull, repo string) string {
	return problem(req, pr, repo).public
}

func problem(req prmarker.Request, pr githubapp.Pull, repo string) reason {
	if slug, ok := queue.PlanSlug("wip/" + req.Plan); !ok || slug != req.Plan {
		return say(planNotSlug)
	}
	if slug, ok := queue.PlanSlug(pr.Head.Ref); !ok || slug != req.Plan {
		return say(notBranch, req.Plan)
	}
	if !strings.EqualFold(pr.Head.Repo.FullName, repo) { // a fork's branch, or one whose fork is gone
		return say(notInRepo, repo)
	}
	if pr.Head.SHA != req.Head {
		return say(moved, pr.Head.SHA[:min(7, len(pr.Head.SHA))])
	}
	return reason{}
}

// refusal is why an unstarted request is answered "not run" and not started.
func (d *Desk) refusal(it item, now time.Time) (reason, bool) {
	req := it.req
	if r := problem(req, it.pr, it.repo.Name); r.public != "" {
		return r, true
	}
	a := it.set
	switch {
	case a.Started(it.comments, req.Head):
		return say(alreadyStarted), true
	case a.HasResult(it.comments, req.Head):
		return say(alreadyResult), true
	case !req.At.IsZero() && now.Sub(req.At) > startWithin:
		return say(tooLate), true
	}
	return reason{}, false
}

// Answer posts the "not run" answer to the request, unless the pull request already answers it (read fresh just before: a
// result may have arrived since) or the request was deleted. posted says it was; an error says the answer could not be read
// or posted, so the request is still unanswered. The review job answers through it too.
func Answer(ctx context.Context, gh GitHub, a prmarker.Answering, number int, req prmarker.Request, public string) (posted bool, err error) {
	fresh, err := within(ctx, func(ctx context.Context) ([]githubapp.Comment, error) { return gh.ListComments(ctx, number) })
	if err != nil {
		return false, err
	}
	present := false
	for _, q := range a.Requests(fresh) {
		if q.ID == req.ID {
			if q.Answered {
				return false, nil
			}
			present = true
		}
	}
	if !present { // the request was deleted: nothing is left to answer
		return false, nil
	}
	body := a.Marker().NotRunFor(req.Head, public, req.ID)
	if err := within1(ctx, func(ctx context.Context) error { return gh.PostComment(ctx, number, body) }); err != nil {
		return false, err
	}
	return true, nil
}

// answer is Answer for a request of the desk: line says what was posted; settled is false when the answer could not be
// posted, so the request is still unanswered.
func (d *Desk) answer(ctx context.Context, it item, r reason) (line string, settled bool) {
	posted, err := Answer(ctx, it.repo.GitHub, it.set, it.pr.Number, it.req, r.public)
	if err != nil {
		d.Say(fmt.Sprintf("%s: the answer to review request %d could not be posted: %v", it.where(), it.req.ID, err))
		return "", false
	}
	if !posted {
		return "", true
	}
	if r.log != "" {
		d.Say(fmt.Sprintf("%s: review request %d: the job service said: %s", it.where(), it.req.ID, r.log))
	}
	return fmt.Sprintf("%s: review request %d answered not run (%s)", it.where(), it.req.ID, r.public), true
}

func within1(ctx context.Context, call func(context.Context) error) error {
	_, err := within(ctx, func(ctx context.Context) (struct{}, error) { return struct{}{}, call(ctx) })
	return err
}

// jobsRun says whether any job but a pull request test of the daemon's projects may be running (the service says so or
// cannot be asked): a review waits for it.
func (d *Desk) jobsRun(ctx context.Context) bool {
	running, err := within(ctx, d.Jobs.Running)
	if err != nil {
		d.tell("jobs", fmt.Sprintf("the job service could not be asked what runs, so no review starts this pass: %v", err))
		return true
	}
	delete(d.told, "jobs")
	for _, j := range running {
		if !slices.Contains(d.TestKinds, j.Kind) {
			return true
		}
	}
	return false
}

// settle reads the job of a started, unanswered request. True while it may still answer, or when its "not run" answer could
// not be posted (then nothing else starts until a later pass posts it); else it is answered, and the line added to lines.
func (d *Desk) settle(ctx context.Context, it item, lines *[]string) (waiting bool) {
	id := jobID(it.req.Head)
	job, err := within(ctx, func(ctx context.Context) (daemon.Job, error) { return d.Jobs.Get(ctx, id) })
	var r reason
	switch e := err.(type) {
	case nil:
		switch job.State {
		case "running":
			return true
		case "ended":
			r = say(endedNoAnswer)
		default:
			r = ended(job.State, job.Error)
		}
	case daemon.Unknown:
		r = say(noRecord).because(e.Reason)
	default: // nothing is known: nothing is answered and nothing starts
		d.tell("job "+id, fmt.Sprintf("the job service did not answer for %s: %v", id, err))
		return true
	}
	delete(d.told, "job "+id)
	line, settled := d.answer(ctx, it, r)
	*lines = append(*lines, line)
	return !settled
}

// start marks the request started (and reads the mark back), then starts the job. Nothing starts when the mark is not on
// the pull request, when the daemon was asked to stop, or while an update holds the projects.
func (d *Desk) start(ctx context.Context, it item) string {
	if d.Stopping() || d.holding() {
		return ""
	}
	req, a := it.req, it.set
	note := a.Marker().StartedText(req.Head)
	if err := within1(ctx, func(ctx context.Context) error { return it.repo.GitHub.PostComment(ctx, it.pr.Number, note) }); err != nil {
		d.Say(fmt.Sprintf("%s: review request %d not started: the mark could not be posted (%v)", it.where(), req.ID, err))
		return ""
	}
	fresh, err := within(ctx, func(ctx context.Context) ([]githubapp.Comment, error) {
		return it.repo.GitHub.ListComments(ctx, it.pr.Number)
	})
	if err != nil {
		d.Say(fmt.Sprintf("%s: review request %d not started: the mark could not be read back (%v)", it.where(), req.ID, err))
		return ""
	}
	marked := false
	for _, q := range a.Requests(fresh) {
		marked = marked || (q.ID == req.ID && q.Started && !q.Answered) // an answer that came in meanwhile settles the request: nothing is run for it
	}
	if !marked {
		d.Say(fmt.Sprintf("%s: review request %d not started: the mark is not on the PR", it.where(), req.ID))
		return ""
	}
	held, err := d.begin(ctx, jobID(req.Head))
	switch {
	case held: // an update took the hold since the note: this request's run is the cost
		line, _ := d.answer(ctx, it, say(updating))
		return line
	case err != nil:
		if refused, ok := err.(daemon.Refused); ok {
			line, _ := d.answer(ctx, it, say(notStarted).because(refused.Reason))
			return line
		}
		d.Say(fmt.Sprintf("the job service did not answer the start of %s: %v", jobID(req.Head), err)) // whether it started is not known: the next pass reads its state
	}
	return fmt.Sprintf("%s: review request %d started on %s", it.where(), req.ID, req.Head[:7])
}

// holding says whether an update holds the projects, without keeping anything.
func (d *Desk) holding() bool {
	if d.Hold == nil {
		return false
	}
	release, holding := d.Hold()
	if !holding && release != nil {
		release()
	}
	return holding
}

// begin asks the job service to start the job with the update's guard held, released on every way out: held is true when
// an update holds the projects and nothing was asked.
func (d *Desk) begin(ctx context.Context, id string) (held bool, err error) {
	if d.Hold != nil {
		release, holding := d.Hold()
		if holding {
			return true, nil
		}
		if release != nil {
			defer release()
		}
	}
	_, err = within(ctx, func(ctx context.Context) (daemon.Job, error) { return d.Jobs.Start(ctx, id, d.Kind) })
	return false, err
}

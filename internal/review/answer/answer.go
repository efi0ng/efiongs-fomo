// Package answer is the review job the daemon starts for a request a session made on a pull request: it finds the oldest
// request that was started and has no answer, checks it again, builds the review's prompts from the repository's own files,
// the plan's Linear issue and the progress log, runs `review run` once for the head, and answers on the pull request with the
// cost comment, or "Review: not run" with a fixed reason. The record goes to the log store.
//
// The request carries nothing but a plan and a head. Everything else (the settings, so the caps and commands, and the two
// prompt templates) is read from the repository's default branch, never from the pull request's head, so a request or a
// branch cannot set a cap or a command. Every secret and the progress link are removed from what is said, posted and kept.
//
// The head's one run is the pull request's started note: the job allows that one note and no other, and no result. A run that
// may have leased a pod and left no result leaves its claim file, so the head is never run again.
package answer

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/queue"
	"github.com/efi0ng/efiongs-fomo/internal/landing/reviewdesk"
	"github.com/efi0ng/efiongs-fomo/internal/review/prmarker"
)

// Store is where the record goes: the log store, a folder under a prefix.
type Store interface {
	PutDir(ctx context.Context, prefix, folder string) error
}

// DefaultRecordPrefix is where a run's record is kept in the log store when the repository's config names no [store] prefix:
// below it, one folder for each run id, which is where `review ask --fetch` reads it.
const DefaultRecordPrefix = "catching"

// Job is one answering of a request. Make it with the daemon file's [reviews] table and set what a test fakes.
type Job struct {
	Repos    []reviewdesk.Repo
	Marks    map[string]string
	Dir      string   // the job's own folder: the prompts, the result, the log and the claim of each head
	Progress []string // the command that gives the plan's progress link
	Plans    func() (Plans, error)
	Store    Store // nil: the record stays in the folder
	// Keys are the secrets the desk sends to a repository's review besides its own deploy key file: the model key under the
	// secret the daemon file grants it ("" for none) and the deploy key given for all.
	Keys func(modelKeySecret string) []string
	// Review runs `review run` with args in dir and gives what it said to log; its status is the review's: 0 ran, 1 not run, 2
	// usage and 3 refused (these two: nothing leased), anything else may have leased a pod.
	Review func(ctx context.Context, dir string, args []string, log io.Writer) int
	Run    landing.Runner // the progress command
	Git    landing.Git    // the checkout's git
	Pass   []string       // options handed on to `review run` for every repository: --pool-login, --settings-from, --deploy-key-file
	Say    func(string)
}

// item is a started request without an answer, with its pull request.
type item struct {
	repo *reviewdesk.Repo
	set  prmarker.Answering
	pr   githubapp.Pull
	req  prmarker.Request
}

func (it item) where() string { return fmt.Sprintf("%s PR #%d", it.repo.Name, it.pr.Number) }

// Exit statuses of the job: 0 the oldest started request was answered (or settled by someone), 1 there was none.
const (
	Answered = 0
	NoneLeft = 1
)

// Do finds the oldest started request without an answer and answers it. It takes no request from outside.
func (j *Job) Do(ctx context.Context) int {
	it, ok := j.oldest(ctx)
	if !ok {
		j.Say("review answer: no started request without an answer")
		return NoneLeft
	}
	secrets := new(secretSet)
	said := j.Say
	j.Say = func(text string) { said(secrets.clean(text)) } // every line the job says, errors of GitHub or the tool included, is cleaned
	defer func() { j.Say = said }()
	j.run(ctx, it, secrets)
	return Answered
}

// oldest is the oldest started request without an answer on the open wip/ pull requests of every repository. A repository
// that cannot be read is said and left out, so it does not stop a request elsewhere.
func (j *Job) oldest(ctx context.Context) (item, bool) {
	var found []item
	for i := range j.Repos {
		r := &j.Repos[i]
		set, err := reviewdesk.Answering(ctx, r, j.Marks)
		if err != nil {
			j.Say(fmt.Sprintf("review answer: %s: not read: %v", r.Name, err))
			continue
		}
		pulls, err := r.GitHub.OpenPulls(ctx)
		if err != nil {
			j.Say(fmt.Sprintf("review answer: %s: its pull requests could not be read: %v", r.Name, err))
			continue
		}
		for _, pr := range pulls {
			if _, ok := queue.PlanSlug(pr.Head.Ref); !ok {
				continue
			}
			comments, err := r.GitHub.ListComments(ctx, pr.Number)
			if err != nil {
				j.Say(fmt.Sprintf("review answer: %s PR #%d: its comments could not be read: %v", r.Name, pr.Number, err))
				continue
			}
			for _, req := range set.Requests(comments) {
				if req.Started && !req.Answered {
					found = append(found, item{r, set, pr, req})
				}
			}
		}
	}
	if len(found) == 0 {
		return item{}, false
	}
	return slices.MinFunc(found, func(a, b item) int {
		if c := a.req.At.Compare(b.req.At); c != 0 {
			return c
		}
		return int(a.req.ID - b.req.ID)
	}), true
}

// notRun answers the request "not run" with a fixed reason and says what was done.
func (j *Job) notRun(ctx context.Context, it item, why notRun) {
	posted, err := reviewdesk.Answer(ctx, it.repo.GitHub, it.set, it.pr.Number, it.req, why.public)
	switch {
	case err != nil:
		j.Say(fmt.Sprintf("review answer: %s request %d: the \"not run\" answer could not be posted: %v", it.where(), it.req.ID, err))
	case posted:
		j.Say(fmt.Sprintf("review answer: %s request %d answered not run (%s)", it.where(), it.req.ID, why.public))
	}
	if why.log != "" {
		j.Say(fmt.Sprintf("review answer: %s request %d: %s", it.where(), it.req.ID, why.log))
	}
}

// run is the request's whole answer: checks, prompts, the review, the comment.
func (j *Job) run(ctx context.Context, it item, secrets *secretSet) {
	say := func(text string) { j.Say(secrets.clean(text)) }
	defer os.RemoveAll(j.promptFolder(it.req.Head)) // the prompts hold the progress link: not kept once the review is done or not run
	if p := reviewdesk.Problem(it.req, it.pr, it.repo.Name); p != "" {
		j.notRun(ctx, it, notRun{public: p})
		return
	}
	prep, err := j.prepare(ctx, it, secrets, say)
	if err != nil {
		j.notRunFor(ctx, it, err, secrets)
		return
	}
	if again := j.recheck(ctx, it); again != nil {
		if *again != (notRun{}) {
			j.notRun(ctx, it, *again)
		}
		return
	}
	j.review(ctx, it, prep, secrets, say)
}

func (j *Job) notRunFor(ctx context.Context, it item, err error, secrets *secretSet) {
	if n, ok := err.(notRun); ok {
		n.log = secrets.clean(n.log)
		j.notRun(ctx, it, n)
		return
	}
	j.notRun(ctx, it, notRun{public: reasonCheckout, log: secrets.clean(err.Error())})
}

// recheck reads the pull request and its comments again, just before the run: the request must still be unanswered, its
// plan, branch and head must still match, and its own started note must be the only one, with no result. nil: go on; the
// zero notRun: nothing is left to answer.
func (j *Job) recheck(ctx context.Context, it item) *notRun {
	pulls, err := it.repo.GitHub.OpenPulls(ctx)
	if err != nil {
		return &notRun{public: reasonCheckout, log: fmt.Sprintf("the pull request could not be read again: %v", err)}
	}
	comments, err := it.repo.GitHub.ListComments(ctx, it.pr.Number)
	if err != nil {
		return &notRun{public: reasonCheckout, log: fmt.Sprintf("the pull request could not be read again: %v", err)}
	}
	i := slices.IndexFunc(pulls, func(p githubapp.Pull) bool { return p.Number == it.pr.Number })
	if i < 0 {
		j.Say(fmt.Sprintf("review answer: %s is no longer open; nothing is run", it.where()))
		return &notRun{}
	}
	requests := it.set.Requests(comments)
	k := slices.IndexFunc(requests, func(q prmarker.Request) bool { return q.ID == it.req.ID })
	switch {
	case k < 0 || requests[k].Answered || !requests[k].Started:
		j.Say(fmt.Sprintf("review answer: %s request %d is no longer waiting for a review; nothing is run", it.where(), it.req.ID))
		return &notRun{}
	case requests[k].Plan != it.req.Plan || requests[k].Head != it.req.Head: // the prompts were built from the request as it was
		j.Say(fmt.Sprintf("review answer: %s request %d was edited since it was read; nothing is run, the next job reads it again", it.where(), it.req.ID))
		return &notRun{}
	case reviewdesk.Problem(requests[k], pulls[i], it.repo.Name) != "":
		return &notRun{public: reviewdesk.Problem(requests[k], pulls[i], it.repo.Name)}
	case it.set.StartedNotes(comments, it.req.Head) > 1: // the request's own note is the one it was started by
		return &notRun{public: reviewdesk.ReasonStarted}
	case it.set.HasResult(comments, it.req.Head):
		return &notRun{public: reviewdesk.ReasonResult}
	}
	return nil
}

// folder is where the head's files are: the result, the log, the heartbeat and the claim, named after the head.
func (j *Job) folder() string { return filepath.Join(j.Dir, "tmp", "review") }

func mkdir(path string) error { return os.MkdirAll(path, 0o700) }

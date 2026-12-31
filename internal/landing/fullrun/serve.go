package fullrun

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/jobs"
	"github.com/efi0ng/efiongs-fomo/internal/jobtoken"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/boxjob"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/landing/passes"
	"github.com/efi0ng/efiongs-fomo/internal/landing/release"
)

// StateName is the file, in the project's job folder, that holds the request being served. It is written before the job
// is started, so a restarted daemon asks for the same job and never starts a second.
const StateName = "full-run.json"

// retryAfter is how long a run the product box could not make waits before it is asked for again.
const retryAfter = 4 * time.Minute

// state is the request being served: its commit and its job's id. Seen says the box has had the job; RetryAt is when a
// job that ran nothing is asked for again.
type state struct {
	Commit  string    `json:"commit"`
	Job     string    `json:"job"`
	Seen    bool      `json:"seen"`
	RetryAt time.Time `json:"retry_at,omitzero"`
}

// Server serves one project's requests, one at a time. The request's tag stays on GitHub until the run has ended.
type Server struct {
	Passes    passes.Log // the daemon's clone, the target and the log store
	Push      release.Pusher
	Dir       string // the project's job folder
	Box       daemon.Heard
	Kind      string // the job kind of the box's suite
	Release   func() string
	Records   daemon.Records
	LogPrefix string
	Now       func() time.Time
	// Hold is the daemon's update guard, taken around the start of a job alone.
	Hold func() (release func(), holding bool)
}

// Serve looks at the run that is going, or takes up a waiting request when free says the project has no test to run. It
// gives the line to say, "" for none.
func (s Server) Serve(ctx context.Context, free bool) (string, error) {
	st, going, err := s.read()
	if err != nil {
		return "", err
	}
	if !going {
		if !free {
			return "", nil
		}
		line, begun, err := s.take(ctx)
		if err != nil || begun == nil {
			return line, err
		}
		st = *begun
	}
	return s.follow(ctx, st, free)
}

// take reads the request and writes its state, nil when there is nothing to run: no request, or one answered at once.
func (s Server) take(ctx context.Context) (line string, begun *state, err error) {
	if err := s.Passes.Ensure(ctx, s.Passes.Work); err != nil {
		return "", nil, err
	}
	commit, err := release.TagCommit(ctx, s.Passes.Git, s.Passes.Work, RequestTag)
	if err != nil || commit == "" {
		return "", nil, err
	}
	target := s.Passes.Target
	if code, text := s.Passes.Git(ctx, s.Passes.Work, "fetch", "-q", "origin", "+refs/heads/"+target+":refs/remotes/origin/"+target); code != 0 {
		return "", nil, fmt.Errorf("full run request: %s could not be fetched: %s", target, text)
	}
	if !s.Passes.OnTarget(ctx, commit) {
		line, err = s.finish(ctx, commit, fmt.Sprintf("the commit %s is not on %s, so nothing was run", commit, target))
		return line, nil, err
	}
	found, err := s.Passes.Find(ctx, commit)
	if err != nil {
		return "", nil, fmt.Errorf("full run request: the log store could not be searched for a full pass, so the request stays: %v", err)
	}
	if found {
		line, err = s.finish(ctx, commit, fmt.Sprintf("a full pass is already on record for %s, so nothing was run", commit))
		return line, nil, err
	}
	st := state{Commit: commit, Job: s.jobID(commit)}
	return "", &st, s.write(st)
}

func (s Server) jobID(commit string) string {
	return fmt.Sprintf("full-run-%s-%s", commit[:12], s.Now().UTC().Format("20060102-150405"))
}

// follow asks the box for the run's job and acts on what it says.
func (s Server) follow(ctx context.Context, st state, free bool) (string, error) {
	if s.Now().Before(st.RetryAt) {
		return "", nil
	}
	job, err := s.Box.Get(ctx, st.Job)
	var unknown daemon.Unknown
	var silent daemon.NoAnswer
	switch {
	case errors.As(err, &silent): // nothing is known: asked again on the next pass
		return "", nil
	case errors.As(err, &unknown) && st.Seen:
		return s.finish(ctx, st.Commit, fmt.Sprintf("the product box has no record of the run of %s: it is lost, so ask again", st.Commit))
	case errors.As(err, &unknown):
		if !free {
			return "", nil
		}
		return s.start(ctx, st)
	case err != nil:
		return "", err
	case job.State == jobs.StateRunning:
		if st.Seen {
			return "", nil
		}
		st.Seen = true
		return "", s.write(st)
	}
	_, end := s.Box.Heard(st.Job) // after the answer: what the job said before it ended has arrived with it
	if end != nil && end.Wait != "" || job.ExitCode != nil && *job.ExitCode == boxjob.ExitWait {
		again := state{Commit: st.Commit, Job: s.jobID(st.Commit), RetryAt: s.Now().Add(retryAfter)}
		return fmt.Sprintf("full run of %s: the product box could not run it yet; it is asked again in %s", st.Commit, retryAfter), s.write(again)
	}
	return s.collect(ctx, st, end)
}

func (s Server) start(ctx context.Context, st state) (string, error) {
	if s.Hold != nil {
		release, holding := s.Hold()
		if holding {
			return "", nil
		}
		defer release()
	}
	_, err := s.Box.Start(ctx, st.Job, s.Kind, boxjob.Scheduled{Job: st.Job, Release: s.Release(), Head: st.Commit}.Args()...)
	var silent daemon.NoAnswer
	var refused daemon.Refused
	switch {
	case errors.As(err, &silent): // it may have started: the next pass asks for this id first
		return "", nil
	case errors.As(err, &refused):
		why := refused.Reason
		if strings.Contains(why, jobs.ArgumentNotAllowed) {
			why = "it runs an older Factory release"
		}
		st.RetryAt = s.Now().Add(retryAfter)
		return fmt.Sprintf("full run of %s: the product box did not start it (%s); it is asked again in %s", st.Commit, why, retryAfter), s.write(st)
	case err != nil:
		return "", err
	}
	st.Seen = true
	return fmt.Sprintf("full run of %s started: job %s", st.Commit, st.Job), s.write(st)
}

// answer is the job.json a suite job leaves.
type answer struct {
	NotStarted string            `json:"not_started"`
	Result     *landing.Document `json:"result"`
}

// collect keeps the ended run's record where a release finds it. A log store that fails is tried again on the next pass.
func (s Server) collect(ctx context.Context, st state, end *boxjob.End) (string, error) {
	var data []byte
	if end != nil {
		data = end.Result
	}
	if data == nil {
		text, found, err := s.Records.Get(ctx, boxjob.AnswerKey(st.Job))
		if err != nil {
			return "", fmt.Errorf("the answer of %s cannot be read: %w", st.Job, err)
		}
		if found {
			data = []byte(text)
		}
	}
	var a answer
	switch {
	case boxjob.CheckResult(data) != nil || json.Unmarshal(data, &a) != nil:
		return s.finish(ctx, st.Commit, fmt.Sprintf("the run of %s ended without an answer that can be read", st.Commit))
	case a.Result == nil:
		return s.finish(ctx, st.Commit, fmt.Sprintf("the run of %s did not start: %s", st.Commit, a.NotStarted))
	case a.Result.RunID == nil || !jobtoken.ValidID(*a.Result.RunID) || a.Result.BranchHead == nil || *a.Result.BranchHead != st.Commit:
		return s.finish(ctx, st.Commit, fmt.Sprintf("the answer of the run of %s is of another run", st.Commit))
	}
	record := a.Result.Indented()
	if err := s.Records.Put(ctx, landing.RecordKey(s.LogPrefix, *a.Result.RunID, true), string(record)); err != nil {
		return "", fmt.Errorf("the record of %s cannot be kept: %w", st.Job, err)
	}
	if err := s.Passes.Suite(ctx, record); err != nil {
		return "", fmt.Errorf("the pass of %s cannot be noted: %w", st.Job, err)
	}
	found, err := s.Passes.Find(ctx, st.Commit)
	if err != nil {
		return "", err
	}
	words := fmt.Sprintf("the run of %s made no full pass (%s): %s", st.Commit, a.Result.Outcome, a.Result.Message)
	if found {
		words = fmt.Sprintf("a full pass is on record for %s", st.Commit)
	}
	return s.finish(ctx, st.Commit, words)
}

// finish deletes the request's tag, then the state: a failure between them finds the run ended and finishes it again. A
// tag that was moved meanwhile is another request and stays.
func (s Server) finish(ctx context.Context, commit, words string) (string, error) {
	asked, err := release.TagCommit(ctx, s.Passes.Git, s.Passes.Work, RequestTag)
	if err != nil {
		return "", err
	}
	if asked == commit {
		s.Passes.Git(ctx, s.Passes.Work, "tag", "-d", RequestTag)
		if out, err := s.Push.PushRefs(ctx, s.Passes.Work, false, githubapp.RefPush{Dst: "refs/tags/" + RequestTag}); err != nil {
			return "", fmt.Errorf("the full run request could not be deleted from GitHub: %s %w", out, err)
		}
	}
	if err := os.Remove(filepath.Join(s.Dir, StateName)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	return "full run request: " + words + ".", nil
}

func (s Server) read() (state, bool, error) {
	var st state
	data, err := os.ReadFile(filepath.Join(s.Dir, StateName))
	if errors.Is(err, fs.ErrNotExist) {
		return st, false, nil
	}
	if err == nil {
		err = json.Unmarshal(data, &st)
	}
	if err == nil && (len(st.Commit) != 40 || st.Job == "") {
		err = errors.New("it names no commit or no job")
	}
	if err != nil {
		return st, false, fmt.Errorf("%s cannot be read, so no full run is served until it is removed: %w", StateName, err)
	}
	return st, true, nil
}

func (s Server) write(st state) error {
	data, err := json.Marshal(st)
	if err != nil {
		return err
	}
	path := filepath.Join(s.Dir, StateName)
	if err := os.WriteFile(path+".tmp", data, 0o644); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}
